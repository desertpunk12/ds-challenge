# Todo API

A compact, production-oriented REST API for managing todo items, written in Go. It ships as a single
static binary — or a ~38 MB Docker image — with an embedded SQLite database, type-safe generated
data access, versioned schema
migrations, structured logging, health probes and graceful shutdown, and it is designed to be safe
to run as **several independent processes sharing one database file** — including the two
Kubernetes replicas on one volume that the DarkSense Challenge requires
([the challenge](#the-challenge), [running on Kubernetes](#running-on-kubernetes)). 

- [Project overview](#project-overview)
- [API specification](#api-specification)
- [Design decisions and rationale](#design-decisions-and-rationale)

## Project overview

### The challenge

The DarkSense Challenge asks for an HTTP API for todo items that is deployed on **Kubernetes with two
replicas**, while storage is restricted to **in-memory storage or a lightweight embedded database** —
no external database service.

Those two constraints together are the heart of the problem. A request that creates a record may be
served by one pod and the next request for that record by the other; if each replica kept its own
in-memory state, the second request would not find the record. The replicas therefore have to
observe the same state without a database server to coordinate them.

This submission answers that with SQLite in WAL mode on a volume that both replicas mount, so that
consistency comes from the database's own locking rather than from replication or leader election.
The options that were considered, and the reasoning, are in
[Why this architecture](#why-this-architecture-two-replicas-one-embedded-database); the deployment
itself is in [Running on Kubernetes](#running-on-kubernetes).

### What it does

- Full CRUD over todo items (`title`, `completed`) over JSON/HTTP.
- Input validation, strict content negotiation and a hard storage cap (10 000 items).
- Zero runtime dependencies besides the binary: SQLite is compiled in (pure Go, no CGO) and the
  schema migrations are embedded.
- Ships as a small multi-stage Docker image (Alpine runtime, non-root, static binary) that keeps
  the database on a `/data` volume — see [Running with Docker](#running-with-docker).
- Deploys to Kubernetes from a small Kustomize manifest — two replicas sharing one
  `PersistentVolumeClaim`, with liveness/readiness probes, resource requests and limits, and a
  generated ConfigMap — see [Running on Kubernetes](#running-on-kubernetes).
- Operationally friendly: liveness/readiness probes, request-correlated JSON logs, graceful
  shutdown, retryable responses under database contention.

### Technology stack

| Concern            | Choice                                                       |
| ------------------ | ------------------------------------------------------------ |
| Language / runtime | Go 1.27                                                      |
| HTTP               | [Fiber v3](https://github.com/gofiber/fiber) (fasthttp)      |
| Database           | SQLite via `modernc.org/sqlite` (pure Go, CGO-free)          |
| SQL code generation| [sqlc](https://sqlc.dev) v1.32                               |
| Migrations         | [golang-migrate](https://github.com/golang-migrate/migrate) v4, embedded SQL |
| Logging            | zerolog + `gofiber/contrib` zerolog middleware               |
| IDs                | `google/uuid` (UUID v4)                                      |
| Configuration      | environment variables via `joho/godotenv`                    |
| Testing            | `stretchr/testify`, `net/http/httptest`, real child processes |
| Container image     | multi-stage `Dockerfile` → `alpine:3.24`, non-root, ~38 MB            |
| Kubernetes          | Kustomize manifest: Deployment (2 replicas), Service, PVC, generated ConfigMap |

### Request flow

```
client ──HTTP──▶ Fiber app
                  │  (non-prod only)  Cache-Control: no-store
                  │  recover          panic → 500 + stack trace in the log
                  │  request ID       X-Request-ID (echoed or generated)
                  │  zerolog          one structured line per request
                  │  helmet           security headers
                  │  compress         br / zstd / gzip / deflate
                  │  CORS             installed only when ALLOWED_ORIGINS is set
                  ▼
                routes ─▶ handlers ─▶ repositories.Querier (sqlc) ─▶ *sql.DB pool ─▶ SQLite (WAL)
                             │
                             └─▶ *sql.DB for readiness: ping, SELECT 1, schema_migrations
```

### Project layout

```
cmd/todo-api/
  main.go                 entrypoint: config → migrations → pool → middleware → routes → serve/shutdown
  .env.example            documented sample configuration
internal/todo-api/
  config/                 env loading, defaults, production guards, DB option mapping
  db/                     SQLite DSN builder, pool setup, per-connection pragma verification, busy detection
  repositories/
    migrations/           versioned SQL migrations (embedded with go:embed)
    queries/todos.sql     sqlc query definitions (source of truth for SQL)
    *.sql.go, models.go, querier.go   generated by sqlc — do not edit
    migrate.go            migration runner + cross-process migration lock
    limits.go             MaxTodos storage cap
  handlers/               HTTP handlers, validation, error mapping, health probes
  middlewares/            recover, request logging, helmet, compression, CORS
  routes/                 route table
  integration/            multi-process integration test
scripts/
  test-api.sh            curl smoke test (walkthrough + multi-replica consistency check)
  test-api.ps1           the same smoke test for PowerShell
  curl-tests.sh          curl test suite: health, validation and CRUD checks; non-zero exit on failure
  curl-tests.ps1         the same test suite for PowerShell
Makefile                  developer tasks (run, test, curl tests, sqlc, docker-build, docker-run, k8s-deploy, k8s-up)
Dockerfile                multi-stage image: golang (compile) → alpine (runtime), non-root, /data volume
.dockerignore             keeps secrets, local databases and docs out of the build context
k8s/
  kustomization.yaml      resource list + generated ConfigMap (HTTP_ADDR, DATABASE_URL, RUN_MIGRATIONS, LOG_LEVEL)
  deployment.yaml         2 replicas, resources, probes, volume mounted at /data
  pvc.yaml                1Gi ReadWriteOnce claim for the SQLite file
  service.yaml            ClusterIP Service on port 8080
sqlc.yaml                 sqlc configuration
```

### Getting started

**Prerequisites.** Go 1.27+ (the toolchain `go1.27.5` is pinned in `go.mod` and downloaded
automatically) and `curl` for the smoke test and the curl tests. Docker is optional and only needed
for the container image ([Running with Docker](#running-with-docker)); `kind` and `kubectl` are only
needed for Kubernetes ([Running on Kubernetes](#running-on-kubernetes)). No C compiler is required.

**Configure.**

```bash
cp cmd/todo-api/.env.example .env     # or edit cmd/todo-api/.env directly
```

At startup the app loads the first of `./.env` or `cmd/todo-api/.env` that exists, so the file is
found whether the app is started from the repository root (`make be`, which must run from there)
or from `cmd/todo-api` (`go run .`). Values already present in the real environment always win
over `.env`.

**Run.**

```bash
make be          # go run ./cmd/todo-api/main.go  → listens on :8080 by default
```

**Smoke test.**

```bash
make test-api-sh   # curl walkthrough: health → list → create → update → list → delete → list
make test-api-ps   # the same walkthrough in PowerShell (scripts/test-api.ps1)
BASE_URL=http://localhost:9000 make test-api-sh   # against a different address
```

**Curl tests.**

```bash
make curl-tests-sh   # scripts/curl-tests.sh against a running server
make curl-tests-ps   # the same suite in PowerShell (scripts/curl-tests.ps1)
```

Each request prints its `curl` command and the response body — no headers, and nothing else while
the checks pass. A failed check prints a `FAIL` line with the expected value and the target exits
non-zero, so it works as a CI step. The suite covers the health endpoints, list, create, the
validation errors (`400`, `415`), update, delete and the `404`s for an unknown id; the todo it
creates is deleted at the end.

### Running with Docker

A multi-stage `Dockerfile` builds the image: the first stage compiles a static, CGO-free binary in
`golang:1.27.5-bookworm`; the second copies only that binary into `alpine:3.24`, creates a non-root
user (`10001:10001`), prepares `/data` for the database, sets `DATABASE_URL=/data/todos.db`, exposes
port `8080` and starts the binary with an exec-form `ENTRYPOINT` so `SIGTERM` reaches Go directly.
The result is a ~38 MB image. (`# syntax=docker/dockerfile:1` at the top selects BuildKit's current
Dockerfile frontend.)

**Build.**

```bash
make docker-build          # docker build -t todo-api:latest .
```

`go.mod`/`go.sum` are copied and `go mod download` runs *before* the source is copied, so dependency
downloads stay cached across source-only changes. `.dockerignore` keeps `.env` files, local `*.db`
files, `scripts/`, `k8s/` and this README out of the build context — secrets and local data never
reach the image, and editing documentation does not invalidate the build cache.

**Run.**

```bash
make docker-run            # docker run --rm -p 8080:8080 -v todo-api-data:/data todo-api:latest
```

`--rm` removes the container on stop; the data stays in the `todo-api-data` volume. `make test-api-sh`
works unchanged against the container because it publishes port 8080.

The explicit form, with a health check and a long enough stop window:

```bash
docker run -d --name todo-api \
  -p 8080:8080 \
  -v todo-api-data:/data \
  --health-cmd='wget -qO- http://127.0.0.1:8080/health/ready || exit 1' \
  --health-interval=30s --health-timeout=3s --health-retries=3 --health-start-period=5s \
  --stop-timeout=25 \
  todo-api:latest

docker logs -f todo-api               # JSON lines on stdout
docker exec todo-api ls -la /data     # todos.db, todos.db-wal, todos.db-shm, todos.migrate.lock.db
```

**Things to know.**

| Topic | Notes |
| ----- | ----- |
| State lives in `/data` | Mount a volume at `/data` (a directory), never a single file at `/data/todos.db`: SQLite creates `todos.db-wal`, `todos.db-shm` and `todos.migrate.lock.db` next to the database. Named volumes inherit the image's ownership and work out of the box. |
| Configuration | The image contains no `.env` file; every setting comes from the environment (`-e LOG_LEVEL=debug`, `--env-file prod.env`). The only value baked in is `DATABASE_URL=/data/todos.db`. For production set `IS_PROD=true` and an explicit `ALLOWED_ORIGINS`. |
| Health | The `Dockerfile` declares no `HEALTHCHECK`; add one with `--health-cmd` as above. Alpine ships BusyBox `wget` (no `curl`), and `/health/ready` verifies the database and migrations, not just the process. |
| Stopping | `docker stop` sends `SIGTERM` and waits 10 s by default — less than `SHUTDOWN_TIMEOUT` (20 s). Pass `--stop-timeout=25` or `docker stop -t 25` so in-flight requests can drain (decision 15). |
| Bind mounts | The process runs as uid/gid `10001`. On a native Linux host a bind-mounted directory must be writable by that user (`sudo chown 10001:10001 ./data`); Docker Desktop on macOS/Windows maps permissions transparently. |
| Several replicas | Two containers sharing one volume on the same host is the Docker form of the multi-process design: `docker run -d --name todo-api-b -p 8081:8080 -v todo-api-data:/data todo-api:latest`. Startup migrations, the storage cap and concurrent writes are coordinated through SQLite locks and the migration lock file in `/data`. Use local volumes only — SQLite locking is unreliable on network file systems. The same pattern on Kubernetes: [Running on Kubernetes](#running-on-kubernetes). |

### Running on Kubernetes

The `k8s/` directory contains a deliberately small [Kustomize](https://kustomize.io) manifest:

```text
k8s/
├── kustomization.yaml   # resource list + generated ConfigMap (HTTP_ADDR, DATABASE_URL, RUN_MIGRATIONS, LOG_LEVEL)
├── pvc.yaml             # 1Gi ReadWriteOnce claim for the SQLite file
├── deployment.yaml      # 2 replicas, resources, probes, volume mounted at /data
└── service.yaml         # ClusterIP Service on port 8080
```

| Resource | Key settings |
| --- | --- |
| `PersistentVolumeClaim` `todo-api-sqlite` | `1Gi`, `ReadWriteOnce`, default StorageClass (`standard` on kind). Mounted at `/data` by both replicas. |
| `Deployment` `todo-api` | `replicas: 2`; `todo-api:latest` with `imagePullPolicy: IfNotPresent`; environment from the generated ConfigMap; requests `25m` CPU / `32Mi` memory, limits `250m` / `128Mi`; liveness `/health/live` every 10 s, readiness `/health/ready` every 5 s; `fsGroup: 10001`, `seccompProfile: RuntimeDefault`. |
| `Service` `todo-api` | `ClusterIP`, port `8080` → `targetPort` `8080`, selector `app: todo-api`. |
| `ConfigMap` `todo-api-config-<hash>` | Generated by Kustomize from literals; the hash suffix makes a changed value start a new rollout. |

**Read this first: it is built for a single-node local cluster.** Both replicas mount one SQLite
claim. SQLite's file locking — and WAL in particular — is only dependable when every process using
the file is on the **same node with a local filesystem**, and a single-node kind/minikube cluster
provides that placement by construction (see
[decision 20](#20-kubernetes-two-replicas-one-readwriteonce-volume-one-node) for how the access mode
and the provisioner pin the pods). Do not carry this layout into a multi-node production cluster;
use a client-server database there (see [Trade-offs](#trade-offs-and-limitations)).

#### Deploy with kind

Create the cluster, build the image, and load it into kind. The manifest uses `todo-api:latest`
with `IfNotPresent`, so no registry is needed; `kind create cluster` also switches `kubectl` to
the new cluster's context, which `make k8s-deploy` then uses.

```bash
kind create cluster --name todo-api
make docker-build                                            # docker build -t todo-api:latest .
kind load docker-image todo-api:latest --name todo-api
```

Apply the manifests and wait for the rollout:

```bash
make k8s-deploy                                            # kubectl apply -k k8s/
kubectl rollout status deployment/todo-api
```

```text
Waiting for deployment "todo-api" rollout to finish: 0 of 2 updated replicas are available...
deployment "todo-api" successfully rolled out
```

Both pods start with `RUN_MIGRATIONS=true`; the cross-process migration lock
([decision 10](#10-migrations-are-embedded-applied-at-startup-and-serialized-across-processes))
serializes them, so a simultaneous first boot is safe.

**One command for all of the above: `make k8s-up`.** It creates the cluster if it does not exist
yet, builds and loads the image, applies `k8s/`, waits for the rollout and then forwards the
Service to `http://localhost:8080` until you press Ctrl-C. It always runs `kubectl rollout restart`
after loading the image, so a rebuilt `todo-api:latest` replaces the running pods (see
[Redeploying a rebuilt image](#redeploying-a-rebuilt-image)). Ctrl-C only stops the forward — the
cluster keeps running and `make k8s-forward` re-establishes just the forward. `KIND_CLUSTER`,
`LOCAL_PORT`, `IMAGE` and `ROLLOUT_TIMEOUT` can be overridden on the command line, e.g.
`make k8s-up LOCAL_PORT=9090`.

Confirm the resources and where the pods landed (output abridged):

```bash
kubectl get deployments,pods,pvc,svc -o wide
```

```text
NAME                       READY   UP-TO-DATE   AVAILABLE   AGE
deployment.apps/todo-api   2/2     2            2           30s

NAME                            READY   STATUS    RESTARTS   AGE   IP           NODE
pod/todo-api-55d97bdb77-24gjm   1/1     Running   0          30s   10.244.0.6   todo-api-control-plane
pod/todo-api-55d97bdb77-k9dck   1/1     Running   0          30s   10.244.0.7   todo-api-control-plane

NAME                                   STATUS   VOLUME              CAPACITY   ACCESS MODES   STORAGECLASS
persistentvolumeclaim/todo-api-sqlite   Bound    pvc-6be8…            1Gi        RWO            standard

NAME                 TYPE        CLUSTER-IP     PORT(S)
service/todo-api     ClusterIP   10.96.147.22    8080/TCP
```

Both pods report the same `NODE`, and the claim is `Bound` with access mode `RWO` — the two
replicas are sharing one volume on one node. Pod names and IPs will differ on your cluster.

#### Access the service

The Service is `ClusterIP`, so use port forwarding for local access:

```bash
kubectl port-forward svc/todo-api 8080:8080
```

In another terminal:

```bash
curl http://localhost:8080/health/ready
curl http://localhost:8080/todos
curl -X POST http://localhost:8080/todos \
  -H 'Content-Type: application/json' \
  -d '{"title":"Test Kubernetes","completed":false}'

make test-api-sh     # the same flow, scripted (creates, updates and deletes its own record)
```

#### Inspect the resources

```bash
kubectl get deployment todo-api
kubectl get service todo-api
kubectl get configmap                                   # todo-api-config-<hash>
kubectl get pvc todo-api-sqlite
kubectl describe deployment todo-api
kubectl logs deployment/todo-api --tail=100 --prefix    # one JSON line per request, per pod
```

#### Cross-replica consistency

Requests through the Service are spread across both pods (no session affinity), so any two calls may
hit different replicas. To see both replicas agree on the same state, forward each pod to its own
local port:

```bash
POD_A=$(kubectl get pods -l app=todo-api -o jsonpath='{.items[0].metadata.name}')
POD_B=$(kubectl get pods -l app=todo-api -o jsonpath='{.items[1].metadata.name}')

kubectl port-forward "pod/$POD_A" 8081:8080 --address 127.0.0.1 &
kubectl port-forward "pod/$POD_B" 8082:8080 --address 127.0.0.1 &
```

Create through replica A, read it through replica B, update it through B, and read it again
through A:

```bash
A=http://localhost:8081; B=http://localhost:8082

# 1. create on A
curl -s -X POST $A/todos -H 'Content-Type: application/json' \
  -d '{"title":"cross-replica demo","completed":false}'
# → {"id":"2869b526-…","title":"cross-replica demo","completed":false}

# 2. read on B — the record created on A is there
curl -s $B/todos
# → [{"id":"2869b526-…","title":"cross-replica demo","completed":false}]

# 3. update on B
ID=$(curl -s $B/todos | sed -E 's/.*"id":"([^"]+)".*/\1/')
curl -s -X PUT $B/todos/$ID -H 'Content-Type: application/json' -d '{"completed":true}'

# 4. read on A — the change made on B is visible
curl -s $A/todos
# → [{"id":"2869b526-…","title":"cross-replica demo","completed":true}]
```

Both replicas read and write the same file; nothing is replicated, because nothing needs to be.

#### Restart behavior and pod replacement

Kubernetes restarts a failed container automatically (liveness probe). On termination — a rollout,
`kubectl delete pod`, or a node drain — the app receives `SIGTERM`, stops accepting new requests,
drains in-flight requests for up to `SHUTDOWN_TIMEOUT` (20 s), closes the database and exits. The
pod's default `terminationGracePeriodSeconds` is 30 s, so, unlike `docker stop`'s 10 s, the drain
window is never cut short.

Replace one pod and read the record again:

```bash
kubectl delete pod "$POD_A"
kubectl rollout status deployment/todo-api          # waits for the replacement
kubectl get pods -o wide                            # a new pod name, same NODE, 1/1 Running
kubectl port-forward svc/todo-api 8080:8080 &       # fresh forward: the old target pod is gone
curl -s http://localhost:8080/todos                 # the cross-replica demo record is still there
```

The replacement pod mounts the same claim, so existing items remain available: the data lives on
the volume, not in the container. The events tell the same story
(`kubectl get events --sort-by=.lastTimestamp | grep todo-api`):

```text
Normal  SuccessfulCreate  replicaset/todo-api-55d97bdb77  Created pod: todo-api-55d97bdb77-w28th
Normal  Killing           pod/todo-api-55d97bdb77-24gjm   Stopping container todo-api
Normal  Scheduled         pod/todo-api-55d97bdb77-w28th   Successfully assigned default/todo-api-55d97bdb77-w28th to todo-api-control-plane
Normal  Started           pod/todo-api-55d97bdb77-w28th   Container started
```

#### Redeploying a rebuilt image

After a code change, rebuild, reload the image and restart the pods so they pick up the new
`todo-api:latest` — the tag does not change, so a plain re-apply would not roll them:

```bash
make docker-build
kind load docker-image todo-api:latest --name todo-api
kubectl rollout restart deployment/todo-api
kubectl rollout status deployment/todo-api
```

#### Cleanup

Stop any background port-forwards (`kill %1 %2 …`), then run `make k8s-down` — i.e.:

```bash
kubectl delete -k k8s/
kind delete cluster --name todo-api
```

Deleting the PVC also deletes the stored data: the volume's reclaim policy is `Delete`.

### Make targets

| Target                 | Purpose                                                                    |
| ---------------------- | -------------------------------------------------------------------------- |
| `make be`              | Run the API locally                                                        |
| `make build`           | Compile all packages                                                       |
| `make test`            | Run the whole test suite (`go test ./...`, includes the integration test)  |
| `make integration-test`| Run only the multi-process integration test (`-count=1 -v`)                |
| `make test-api-sh`     | Run the curl smoke test (`scripts/test-api.sh`) against a running server: a walkthrough that prints each raw response |
| `make test-api-ps`     | The same smoke test in PowerShell (`scripts/test-api.ps1`)                  |
| `make curl-tests-sh`   | Run the curl test suite (`scripts/curl-tests.sh`) against a running server; prints each command and response body, exits non-zero on a failed check |
| `make curl-tests-ps`   | The same test suite in PowerShell (`scripts/curl-tests.ps1`)                |
| `make fmt` / `make vet`/ `make tidy` | Formatting, static checks, module cleanup                     |
| `make sqlc`            | Regenerate `repositories/*.sql.go`, `models.go`, `querier.go` after editing `queries/*.sql` or `migrations/*.sql` |
| `make docker-build`    | Build the container image as `todo-api:latest`                                      |
| `make docker-run`      | Run the container on port 8080 with the `todo-api-data` volume; the container is removed on stop, the volume is kept |
| `make k8s-deploy`      | Apply `k8s/` to the current kubectl context (`kubectl apply -k k8s/`)                |
| `make kind-up`         | Create the kind cluster `todo-api` if it is missing and point `kubectl` at it |
| `make kind-load`       | `make docker-build` + `kind load docker-image` into the cluster (runs `kind-up` first) |
| `make k8s-up`          | The whole local flow in one command: `kind-load` → apply `k8s/` → rollout → port-forward the Service to `localhost:8080` until Ctrl-C |
| `make k8s-forward`     | Port-forward the Service to `localhost:8080` only (the cluster must already run the API) |
| `make k8s-down`        | Delete the `k8s/` resources and the kind cluster, which also deletes the stored data |

### Configuration

All settings are environment variables (see `cmd/todo-api/.env.example`).

| Variable              | Default    | Description                                                                                      |
| --------------------- | ---------- | ------------------------------------------------------------------------------------------------ |
| `HTTP_ADDR`           | `:8080`    | Address the HTTP server listens on (`host:port`).                                                |
| `LOG_LEVEL`           | `info`     | zerolog verbosity: `trace`, `debug`, `info`, `warn`, `error`, `fatal`, `panic`. Unparseable values fall back to `info`. |
| `IS_PROD`             | `false`    | Production guard; only the exact string `true` enables it. Rejects wildcard `ALLOWED_ORIGINS` at startup and disables the dev-only `Cache-Control: no-store` header. |
| `ALLOWED_ORIGINS`     | *(empty)*  | Comma-separated browser origins allowed by CORS. Empty disables CORS entirely. Wildcards (`*`, `https://*.example.com`) are rejected when `IS_PROD=true`. |
| `DATABASE_URL`        | `todos.db` | SQLite location: plain path or `file:` URI; the Docker image sets `/data/todos.db`. `:memory:` is rejected by the application (WAL is required; only the tests use in-memory databases). Extra query parameters pass through to the driver, except those the application manages itself (see [design decision 3](#3-pragmas-are-set-on-the-dsn-sanitized-and-verified-on-every-pooled-connection)). |
| `DB_JOURNAL_MODE`     | `WAL`      | SQLite journal mode. Must be `WAL` — any other value fails startup. (`db.DefaultOptions`, used by the tests, switches in-memory databases to `MEMORY` automatically.) |
| `DB_BUSY_TIMEOUT_MS`  | `5000`     | How long SQLite waits for a lock before returning `SQLITE_BUSY` (surfaced as `503`).              |
| `DB_SYNCHRONOUS`      | `FULL`     | Durability vs. write throughput: `OFF`, `NORMAL`, `FULL`, `EXTRA`.                              |
| `DB_MAX_OPEN_CONNS`   | `4`        | Maximum pooled connections per process.                                                           |
| `DB_MAX_IDLE_CONNS`   | `4`        | Idle connections kept for reuse (capped at `DB_MAX_OPEN_CONNS`).                                  |
| `RUN_MIGRATIONS`      | `true`     | Apply pending migrations at startup. Accepts `strconv.ParseBool` spellings (`1`, `t`, `true`, `0`, `f`, `false`, …). |
| `SHUTDOWN_TIMEOUT`    | `20s`      | Grace period for in-flight requests on shutdown. Go duration (`20s`, `1m`) or plain seconds (`20`). |

Invalid values (non-integer, bad boolean, bad duration, wildcard origin in production) abort startup
with a descriptive error instead of being ignored.

### Startup sequence

1. Load and validate configuration (fail fast).
2. Configure zerolog from `LOG_LEVEL`; arm `SIGINT`/`SIGTERM` handling.
3. If `RUN_MIGRATIONS=true`, apply migrations under a cross-process lock (fatal on failure).
4. Abort quietly if a shutdown signal already arrived; otherwise open the SQLite pool and log the
   effective runtime configuration (`sqlite runtime configuration`).
5. Build the Fiber app: middleware pipeline and routes.
6. Serve until a listen error or a shutdown signal; drain in-flight requests for up to
   `SHUTDOWN_TIMEOUT`, then close the pool.

### Testing

| Layer        | What it covers                                                                                                   | Command                  |
| ------------ | ---------------------------------------------------------------------------------------------------------------- | ------------------------ |
| Handlers     | CRUD, validation, `400`/`404`/`415`/`503` mapping — on an in-memory database via Fiber's in-process `app.Test`   | `make test`              |
| Middleware / config | CORS disabled/enabled behaviour, origin canonicalization, wildcard-origin rejection in production      | `make test`              |
| Database     | DSN construction, alias stripping, pragmas effective on *every* pooled connection, busy detection, hook verification | `make test`           |
| Migrations   | Two child processes serialize on one database file; the lock is released when the holder is killed               | `make test`              |
| Integration  | Two independent API processes share one SQLite file under 70 concurrent operations; identical results, `integrity_check = ok`, WAL retained | `make integration-test` |
| Smoke        | End-to-end curl walkthrough against a running server                                                             | `make test-api-sh`       |
| Curl tests   | End-to-end checks against a running server: health, validation (`400`/`415`), CRUD incl. `404` on an unknown id; silent on success, `FAIL` lines and a non-zero exit otherwise | `make curl-tests-sh`     |
| On Kubernetes | Service path via `kubectl port-forward` + `make test-api-sh`; per-pod forwards for cross-replica consistency; pod replacement | [Running on Kubernetes](#running-on-kubernetes) |

## API specification

### Base URL and conventions

- Default base URL: `http://localhost:8080` (`HTTP_ADDR`).
- Responses are JSON (`Content-Type: application/json; charset=utf-8`), except `204 No Content`; request
  bodies must be sent as `application/json` (see the rules below).
- Server timeouts: read 10 s, write 10 s, idle 30 s.
- Unknown routes return Fiber's default `404`.

### Request body rules (`POST`, `PUT`)

Checked in this order before anything is parsed or stored:

| Rule                                                                                                   | Status | `error`                              |
| ------------------------------------------------------------------------------------------------------ | ------ | ------------------------------------ |
| `Content-Encoding` must be absent or `identity` (checked across repeated headers)                      | `415`  | `content-encoding must be identity`  |
| `Content-Type` must be `application/json` or any `+json` type such as `application/vnd.api+json` (parameters such as `; charset=utf-8` are fine) | `415` | `content-type must be application/json` |
| Body must be valid UTF-8                                                                               | `400`  | `request body must be valid UTF-8`   |
| Body must be valid JSON matching the request shape (unknown fields are ignored)                        | `400`  | `invalid request body`               |

### Todo resource

```json
{
  "id": "6f1c2b0e-3d5a-4c7e-9f2b-1a2b3c4d5e6f",
  "title": "Buy milk",
  "completed": false
}
```

| Field       | Type     | Notes                                                                     |
| ----------- | -------- | ------------------------------------------------------------------------- |
| `id`        | string   | UUID v4 generated by the server; immutable.                               |
| `title`     | string   | Required. Leading/trailing whitespace is trimmed. 1–500 **bytes** long.   |
| `completed` | boolean  | Defaults to `false` on create.                                            |

Records carry no timestamps.

### Endpoints

| Method   | Path            | Purpose                                  | Success        |
| -------- | --------------- | ---------------------------------------- | -------------- |
| `GET`    | `/health/live`  | Liveness probe                           | `200`          |
| `GET`    | `/health/ready` | Readiness probe                          | `200`          |
| `GET`    | `/health`       | Alias of `/health/ready`                 | `200`          |
| `GET`    | `/todos`        | List all todos in creation order         | `200`          |
| `POST`   | `/todos`        | Create a todo                            | `201`          |
| `PUT`    | `/todos/:id`    | Partially update a todo                  | `200`          |
| `DELETE` | `/todos/:id`    | Delete a todo                            | `204`          |

There is no single-item `GET /todos/:id`; use the list endpoint. `:id` is not format-validated — any
string that does not match a stored id yields `404`.

#### `GET /health/live`

Always `200` when the process is up; never touches the database.

```json
{ "status": "live" }
```

#### `GET /health/ready` (and `/health`)

Checks, in order: pool ping → `SELECT 1` → `schema_migrations` is readable → migration version ≥ 1 and not dirty.

```json
{ "status": "ready" }
```

```json
{ "status": "not_ready", "error": "migrations incomplete" }
```

`error` is one of `database unreachable`, `database query failed`, `migration status unavailable`,
`migrations incomplete`. Returns `503` when not ready.

#### `GET /todos`

`200` with an array of todos ordered by insertion (SQLite `rowid`). An empty collection is `[]`, never `null`.

```json
[
  { "id": "6f1c…", "title": "Buy milk",  "completed": false },
  { "id": "9a21…", "title": "Buy bread", "completed": true }
]
```

#### `POST /todos`

Request body — `completed` is optional and defaults to `false`:

```json
{ "title": "Buy milk", "completed": false }
```

| Condition                                        | Status | `error`                            |
| ------------------------------------------------ | ------ | ---------------------------------- |
| `title` missing, empty or whitespace-only        | `400`  | `title is required`                |
| `title` longer than 500 bytes                    | `400`  | `title cannot exceed 500 bytes`    |
| 10 000 todos already stored                      | `507`  | `todo storage is full`             |

Success: `201 Created` with the stored todo.

#### `PUT /todos/:id`

Request body — any non-empty subset; fields that are omitted or `null` are left unchanged:

```json
{ "title": "Buy oat milk" }
{ "completed": true }
{ "title": "Buy oat milk", "completed": true }
```

| Condition                                        | Status | `error`                            |
| ------------------------------------------------ | ------ | ---------------------------------- |
| Neither `title` nor `completed` present          | `400`  | `title or completed is required`   |
| `title` empty or whitespace-only                 | `400`  | `title cannot be empty`            |
| `title` longer than 500 bytes                    | `400`  | `title cannot exceed 500 bytes`    |
| No todo with that `id`                           | `404`  | `todo not found`                   |

Success: `200 OK` with the updated todo.

#### `DELETE /todos/:id`

No body or `Content-Type` required.

| Condition              | Status | `error`            |
| ---------------------- | ------ | ------------------ |
| No todo with that `id` | `404`  | `todo not found`   |

Success: `204 No Content`.

### Status codes

| Code  | When                                                                                      |
| ----- | ----------------------------------------------------------------------------------------- |
| `200` | Successful read or update; healthy probe.                                                 |
| `201` | Todo created.                                                                              |
| `204` | Todo deleted.                                                                              |
| `400` | Malformed body or validation failure.                                                      |
| `404` | Unknown `id`, or unknown route.                                                            |
| `415` | Unsupported `Content-Type` or `Content-Encoding`.                                         |
| `500` | Unexpected error (database failure other than a lock; recovered panic). Logged server-side. |
| `503` | Database locked (`Retry-After: 1`), or a failing readiness probe.                          |
| `507` | Storage cap reached (10 000 todos).                                                        |

### Error responses

Todo endpoints return a fixed-shape body; internal details go to the log, never to the client.

```json
{ "error": "title is required" }
```

Unexpected `500` messages are `failed to list todos`, `failed to create todo`, `failed to update
todo`, `failed to delete todo`. The readiness probe uses `{"status": "not_ready", "error": "…"}`.

### Response headers

| Header                                                        | When                                                 | Notes                                                        |
| ------------------------------------------------------------- | ---------------------------------------------------- | ------------------------------------------------------------ |
| `X-Request-ID`                                                | always                                               | Echoes the client's value when it is valid (non-empty, printable ASCII), otherwise a fresh secure token; also present on the request log line. |
| `Cache-Control: no-store`                                     | when `IS_PROD` is not `true`                         | Convenience for browser development; omitted in production.  |
| `X-Content-Type-Options: nosniff`, `X-Frame-Options: SAMEORIGIN`, … | always                                          | Helmet's default security headers.                            |
| `Content-Encoding`, `Vary: Accept-Encoding`                   | when the client sends `Accept-Encoding`               | `br`, `zstd`, `gzip` or `deflate`, negotiated by quality; bodies under ~200 bytes are sent uncompressed. |
| `Retry-After: 1`                                              | with `503` caused by database contention             | Tells clients and proxies the request is safe to retry.      |
| `Access-Control-Allow-Origin`, …                              | when CORS is configured and the `Origin` is allowed  | See below.                                                   |

**CORS.** Disabled entirely when `ALLOWED_ORIGINS` is empty (no headers are emitted). When enabled:
allowed request headers are `Origin`, `Content-Type`, `Accept`, `Accept-Language`, `Content-Length`;
allowed methods are Fiber's default set (`GET`, `POST`, `HEAD`, `PUT`, `DELETE`, `PATCH`, `QUERY`); credentials
are not allowed. Configured origins are canonicalized before matching so that hand-written entries
such as `http://example.com:80` or `https://münchen.de` match what browsers actually send (see
[design decision 12](#12-cors-is-off-by-default-wildcard-free-in-production-and-normalizes-origins)).

### Examples

```bash
# readiness
curl -i http://localhost:8080/health

# list
curl -i http://localhost:8080/todos

# create
curl -i -X POST http://localhost:8080/todos \
  -H 'Content-Type: application/json' \
  -d '{"title":"Bash smoke test","completed":false}'

# partial update — toggle only
curl -i -X PUT http://localhost:8080/todos/<id> \
  -H 'Content-Type: application/json' \
  -d '{"completed":true}'

# delete
curl -i -X DELETE http://localhost:8080/todos/<id>
```

Create response:

```
HTTP/1.1 201 Created
Content-Type: application/json; charset=utf-8
X-Request-ID: 7KxQ……

{"id":"6f1c2b0e-3d5a-4c7e-9f2b-1a2b3c4d5e6f","title":"Bash smoke test","completed":false}
```

`make test-api-sh` performs the same flow. `make curl-tests-sh` runs the same endpoints as checks —
each command followed by its response body only — and exits non-zero if any of them fails.

## Design decisions and rationale

### Why this architecture: two replicas, one embedded database

The [challenge](#the-challenge) fixes two things at once — two replicas, and no database server —
so the first design question was not "which database" but "how do two independent processes see
the same state?" Three shapes were evaluated:

| Approach | How it would work | Why it was not chosen |
| --- | --- | --- |
| Replicate state between replicas | Both replicas accept writes and synchronize their data with each other. | Needs conflict resolution, write ordering, replication-failure handling and consistency checks — a distributed system in its own right. |
| Single writer with leader election | One replica becomes the leader (e.g. through a Kubernetes `Lease`) and owns writes; the other discovers it through the API and follows its state. | Workable, but adds leader election, replication, failover and recovery — complexity the scope of the challenge does not justify. |
| Shared persistent storage with an embedded database | Both pods open the same database file on a volume; the database's own concurrency control keeps it consistent. | **Chosen.** Simplest, and it turns consistency into a storage-engine property instead of an application protocol. |

With the third shape, the storage engine had to support **multiple processes on one file**:

- **BoltDB** is built around a single process owning the database file read-write, so it does not
  fit the multi-process access pattern.
- **SQLite** supports multiple processes accessing the same database under supported filesystem and
  deployment conditions, with transactions, persistence and database-level concurrency control — and
  no separate server. Its constraints are real, though: many concurrent readers but **one writer at
  a time**; WAL lets readers and the writer proceed together, but writes still serialize, so heavy
  write contention turns into waiting, lock errors and retries; and **WAL requires every process to
  be on the same host with a local filesystem** — it is not designed for ordinary network-filesystem
  access across nodes.

SQLite was therefore chosen as the lightweight store for this challenge, *subject to those
deployment constraints* — which is why the Kubernetes manifest co-locates both replicas on one
node ([decision 20](#20-kubernetes-two-replicas-one-readwriteonce-volume-one-node)). For a larger
system that needs higher write throughput, deployment across nodes and infrastructure-level
availability, the replicas should become stateless and a dedicated transactional database such as
**PostgreSQL** should own transactions and concurrency control.

The goal throughout was to balance correctness, simplicity, maintainability and the specific
constraints of the challenge without introducing unnecessary distributed-system complexity. The
numbered decisions below record how that is implemented.

### 1. Pure-Go SQLite instead of a CGO driver or a database server

**Decision.** SQLite through `modernc.org/sqlite` (a machine-translated, CGO-free build of SQLite)
behind `database/sql`.

**Why.** The binary is a single static artifact that cross-compiles with plain `go build` — no C
toolchain, no external service to operate, trivial to containerize. For a todo workload SQLite's
throughput is more than enough, and the project treats "several replicas share one database file" as
a first-class deployment model rather than pretending it away.

**Trade-off.** Slightly slower than the CGO binding, and a single-writer model — addressed next.

### 2. WAL journal mode, a busy timeout and a small pool — making SQLite safe to share

**Decision.** `DB_JOURNAL_MODE=WAL` is mandatory for file databases (`RequireWAL`),
`busy_timeout=5000 ms`, `synchronous=FULL`, `temp_store=MEMORY`, `foreign_keys=ON`, and a pool of
4 connections per process.

**Why.** SQLite allows one writer at a time, and in the default rollback-journal mode readers block
the writer. WAL lets readers proceed while a writer commits, and would-be writers queue on the busy
timeout instead of failing immediately — so concurrent requests inside one process, and concurrent
processes on one file, degrade to *waiting* rather than *erroring*. `synchronous=FULL` favours
durability over throughput, the right default for a system of record. The pool is deliberately small:
extra connections cannot increase write throughput (there is still a single writer) and only add lock
contention. In-memory test databases cannot use WAL, so they are switched to `MEMORY` automatically
instead of failing validation.

**Trade-off.** Under heavy write contention requests may wait up to `DB_BUSY_TIMEOUT_MS`; if that
expires they receive a retryable `503` (decision 8).

### 3. Pragmas are set on the DSN, sanitized, and verified on every pooled connection

**Decision.** All managed pragmas (`journal_mode`, `busy_timeout`, `synchronous`, `foreign_keys`,
`temp_store`) are encoded in the connection string so the driver applies them to *each* new
connection. Legacy aliases (`_journal`, `_sync`, `_fk`, `_timeout`) and any `_pragma=` entries for
those same settings are stripped from `DATABASE_URL`; `sqlite.StrictPragmas(true)` makes the driver
reject invalid pragma input instead of ignoring it; and a driver connection hook reads every pragma
back and refuses the connection if it did not take effect. The effective values are logged at startup.

**Why.** PRAGMAs are per-connection settings. Applying them with one-off `Exec` calls after opening
the pool is a classic bug: `database/sql` opens connections lazily, so later connections silently run
with defaults, and a stray `?_journal=DELETE` in `DATABASE_URL` would quietly undo the durability
model. Encoding them in the DSN, removing conflicting overrides and verifying the result turns a
class of silent misconfigurations into loud startup or pool errors (for example
`:memory:?_journal_mode=WAL` fails the ping). `TestFileDatabasePragmasAreEffectiveOnEveryPooledConnection`
pins this behaviour.

### 4. The storage cap is enforced inside the `INSERT` statement

**Decision.** `CreateTodo` runs
`INSERT … SELECT … WHERE (SELECT COUNT(*) FROM todos) < ? RETURNING …` with `MaxTodos = 10 000`;
zero returned rows maps to `507 Insufficient Storage`.

**Why.** The count check and the insert execute atomically under SQLite's write lock. Counting in Go
and then inserting would be a check-then-act race across concurrent requests *and* across processes,
allowing the cap to be exceeded. Passing the limit as a bind parameter (`sqlc.arg(max_todos)`) keeps
the SQL reusable and testable — `TestCreateTodo_EnforcesStorageLimit` simply uses a limit of 0.

### 5. `RETURNING` + `:one` turns writes into existence checks

**Decision.** `UPDATE` and `DELETE` use `RETURNING` and sqlc's `:one`; `sql.ErrNoRows` becomes `404`.

**Why.** The affected row is the proof of existence: no separate `SELECT`, and no window between
"check it exists" and "modify it" during which another process could delete the row. The deleted row
is discarded — it is read only to detect the not-found case.

### 6. `PUT` performs a partial update via `COALESCE`

**Decision.** `UpdateTodoRequest` uses pointer fields (`*string`, `*bool`); the query is
`SET title = COALESCE(sqlc.narg(title), title), completed = COALESCE(sqlc.narg(completed), completed)`;
at least one field must be supplied.

**Why.** Omitted or `null` fields are left untouched, so "rename" and "toggle" are each a single,
atomic statement. A read-modify-write implementation would let two clients that change *different*
fields overwrite each other. Pointer fields let the handler distinguish "absent" from "present", and
sqlc's nullable arguments carry that distinction into SQL as `NULL`.

**Trade-off.** Strict HTTP semantics would make `PUT` a full replacement and use `PATCH` for partial
updates; one partial-update endpoint was chosen to keep the API minimal. Validation messages differ
by context on purpose (`title is required` on create vs. `title cannot be empty` on update).

### 7. IDs are UUID v4 strings generated by the application

**Decision.** `uuid.NewString()` in the handler, stored as `id TEXT PRIMARY KEY`.

**Why.** No database round trip or sequence to coordinate, no leakage of record counts, and safe to
expose in URLs. Listing orders by SQLite's `rowid` (insertion order) because UUIDs carry no ordering.

**Trade-off.** Wider than a 64-bit integer key; acceptable at a 10 000-row cap.

### 8. Lock contention is a retryable `503`, not a `500`

**Decision.** Errors whose SQLite primary result code is `SQLITE_BUSY` or `SQLITE_LOCKED`
(`db.IsBusy`) return `503 Service Unavailable` with `Retry-After: 1`, and are not logged as errors.

**Why.** A busy database is transient and expected under the shared-file model; `500` would be
logged as a fault and tells clients *not* to retry. `503` plus `Retry-After` is the signal that
load balancers and HTTP clients already understand as "try again shortly".

### 9. Strict content negotiation and UTF-8 validation before parsing

**Decision.** `POST`/`PUT` require `Content-Type: application/json` (or `…+json`) with an identity
`Content-Encoding`; the body must be valid UTF-8; violations return `415` or `400` with a precise
message.

**Why.** Accepting exactly one representation removes any guesswork about the body and prevents
compressed or otherwise encoded payloads from being parsed as garbage, which would surface as a
confusing `invalid request body` or, worse, stored as-is. Checking UTF-8 before decoding protects
the database from invalid byte sequences. Title length is measured in bytes, matching both what
SQLite stores and what the error message promises.

### 10. Migrations are embedded, applied at startup, and serialized across processes

**Decision.** Versioned SQL files in `repositories/migrations` are compiled into the binary with
`go:embed` and applied by golang-migrate (iofs source, `database/sql` driver) at startup when
`RUN_MIGRATIONS=true`. For file databases a dedicated lock database `<name>.migrate.lock.db` guards
the run: the holder opens a `BEGIN IMMEDIATE` transaction on a single-row table and keeps it open
until the migrations finish; contenders block for up to `DB_BUSY_TIMEOUT_MS` and then fail with a
busy error. The migration itself runs under `context.WithoutCancel`. In-memory databases skip the
lock — they are private to one process (a path only the tests exercise: the application requires WAL,
and therefore a file).

**Why.**

- Embedding makes the artifact self-contained and guarantees the schema travels with the code;
  `RUN_MIGRATIONS` lets a deployment hand that responsibility to an init job instead.
- golang-migrate's own locking is not designed for several OS processes on one SQLite file, and
  taking a write transaction on the *main* database would collide with the DDL it is about to run.
  A separate, tiny lock database is a portable cross-process mutex built from SQLite's own file
  locking.
- Because the lock is an OS-level lock held by a live connection, a crashed or killed migrator
  releases it automatically — there is no stale-lock cleanup step.
  `TestMigrationLockReleasedWhenProcessIsKilled` and `TestMigrateConcurrentProcessesSerializeMigrations`
  verify both properties with real child processes.
- golang-migrate does not accept a `context`, so a `SIGTERM` arriving mid-migration must not roll
  the migration back half-way; `WithoutCancel` keeps the run (and the lock release) intact while the
  caller's cancellation is still honoured before the run starts.

### 11. Separate liveness and readiness probes, with `/health` meaning "ready"

**Decision.** `/health/live` only proves the process is up. `/health/ready` pings the pool, runs
`SELECT 1`, and reads `schema_migrations` — ready only when `version ≥ 1` and not `dirty`. `/health`
is an alias of `/health/ready`.

**Why.** Orchestrators need to restart a hung process *and* to route traffic only once the schema is
in place; conflating the two either delays restarts or sends traffic to an unmigrated database.
Generic tooling that probes `/health` gets the stricter answer.

### 12. CORS is off by default, wildcard-free in production, and normalizes origins

**Decision.** The CORS middleware is installed only when `ALLOWED_ORIGINS` is non-empty.
`IS_PROD=true` combined with any `*` in the list fails startup. Each configured origin is
canonicalized: default ports dropped (`:80`/`:443`), zero-padded ports normalized (`:08080` →
`:8080`), IDN hostnames converted to punycode, IPv6 addresses compressed. Credentials are disabled
and request headers are allow-listed.

**Why.** With no configuration the API emits no CORS headers at all rather than a permissive `*`.
Browsers serialize the `Origin` header in canonical form, so a hand-written entry like
`http://example.com:80` or `https://münchen.de` would never match without normalization — a common,
hard-to-debug cause of "works in curl, fails in the browser". Rejecting wildcards in production turns
a dangerous typo into a startup error.

### 13. The middleware pipeline order is deliberate

```
[dev: Cache-Control: no-store] → recover → requestid → zerolog logger → helmet → compress → CORS → routes
```

- `recover` first: a panic anywhere downstream becomes a `500` with the stack trace in the log
  instead of a crashed connection handler.
- `requestid` before the logger: the log line carries `requestId`, so every line can be correlated
  with a client-reported ID.
- The logger before `helmet`/`compress`/`CORS`: it records the final status of the whole downstream
  chain, including `OPTIONS` preflights answered by the CORS middleware that never reach the routes.
- `CORS` last: preflight responses carry the security headers and compression negotiated above.

### 14. Structured logging with request correlation

**Decision.** One zerolog logger writes JSON to stdout with timestamps; `LOG_LEVEL` sets the global
level. Each request logs `method`, `url`, `status`, `latency`, `requestId`, `error` (only when a
handler returned one) and an `ips` array (`c.IPs()`, `c.IP()`, `CF-Connecting-IP`). Mutations log the record `id` at `info`; unexpected
database failures log at `error`; busy-lock `503`s are not logged as errors; panics log the stack.

**Why.** JSON on stdout is what container log collectors expect; request IDs tie client reports to
server lines; proxy-aware IP capture avoids attributing every request to the load balancer. Reserving
`error` for genuine faults keeps alerting meaningful.

### 15. Fail-fast configuration, robust startup and graceful shutdown

**Decision.** Configuration is loaded and validated once at startup; invalid values abort the
process. `SIGINT`/`SIGTERM` are armed *before* migrations run and re-checked before the server
starts. The server listens in a goroutine; on a signal it calls `ShutdownWithContext(SHUTDOWN_TIMEOUT)`
so in-flight requests finish, then the pool is closed. Server timeouts (read 10 s, write 10 s,
idle 30 s) bound slow clients.

**Why.** Misconfiguration (a wildcard origin in production, a non-WAL journal mode, a bad duration)
should surface at deploy time, not at the first request. Because migrations can outlast a rolling
deploy's grace period, honouring an early termination signal avoids starting a server that is
already being shut down — while the migration itself still completes consistently (decision 10).

### 16. Type-safe data access with sqlc and a narrow repository interface

**Decision.** SQL lives in `repositories/queries/todos.sql`; `sqlc generate` emits `models.go`,
`querier.go` and `todos.sql.go` (`emit_json_tags`, `emit_interface`). Handlers depend on
`repositories.Querier`, not on `*Queries` or `*sql.DB`.

**Why.** SQL is checked against the real schema at generation time, so a renamed column becomes a
compile error rather than a runtime one. `emit_json_tags` makes the generated `Todo` directly
serializable, so there is no hand-written DTO to drift. Depending on the interface keeps handlers
testable with a fake and documents exactly which queries the HTTP layer uses. (`*sql.DB` is injected
separately only for the readiness probe, which needs pool-level checks a `Querier` cannot express.)

### 17. Small handler details that matter

- Path parameters are `strings.Clone`d: Fiber/fasthttp strings are zero-copy views into buffers that
  are recycled after the response, so retaining one would read garbage later.
- `ListTodos` returns `[]`, never `null`, when there are no records — friendlier to typed clients.
- Error messages returned to clients are fixed strings; driver details go to the log only.

### 18. Test strategy: unit by default, real processes where it counts

**Decision.** Handler tests run against an in-memory database with the schema applied directly
(`db.Options.Schema`) through Fiber's in-process `app.Test`. Database tests use temporary files and
a second connection holding a real lock. Migration and integration tests re-execute the test binary
as helper child processes (`TODO_API_MIGRATION_HELPER`, `TODO_API_APPLICATION_HELPER`).

**Why.** The in-memory setup keeps the unit suite fast and deterministic, but claims like
"migrations serialize across processes", "the lock dies with the process" and "two instances can
share a WAL file under load" cannot be proven with mocks. The integration test runs two independent
servers against one file with 70 concurrent operations and asserts identical results,
`PRAGMA integrity_check = ok` and WAL retained — it is the executable form of the project's central
design claim.

### 19. The container image is multi-stage, static and non-root, with all state on a volume

**Decision.** The `Dockerfile` builds in two stages: `golang:1.27.5-bookworm` runs
`CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"`, and `alpine:3.24` receives only the resulting
binary. The runtime stage creates a system user and group (`10001`), prepares `/data` owned by that
user, sets `DATABASE_URL=/data/todos.db`, documents `EXPOSE 8080` and uses an exec-form
`ENTRYPOINT`. `.dockerignore` excludes `.env` and `.env.*` (`.env.example` is re-included but never copied
into the runtime image), `*.db*`, `scripts/`, `k8s/`, `README.md`, the `Dockerfile` itself and `.git`.

**Why.**

- CGO is what would tie the binary to a specific C library; the pure-Go SQLite driver (decision 1)
  makes a fully static binary possible, so the runtime image needs nothing but Alpine — about 38 MB,
  with no compiler, module cache or source code. `-trimpath` and `-ldflags="-s -w"` remove
  build-host paths and debug symbols.
- Running as `10001:10001` instead of root limits what a compromised process can reach, and
  `chown`ing `/data` keeps the database writable without loosening permissions anywhere else.
- The exec-array `ENTRYPOINT` (no shell wrapper) means the Go process is PID 1 and receives the
  `SIGTERM` from `docker stop` directly, which triggers the graceful shutdown of decision 15; a
  shell wrapper would swallow it. Docker's default 10 s stop timeout is shorter than
  `SHUTDOWN_TIMEOUT`, so the run examples pass `--stop-timeout=25`.
- Keeping all state under `/data` lets one volume carry the database, its WAL/SHM files and the
  migration lock together — the lock database is derived from the database path, so replicas that
  share the volume also share the lock (decisions 2 and 10).
- `.dockerignore` is both a security and a cache measure: `.env` files and local databases can never
  be baked into an image, and excluding `README.md`, `scripts/` and the `Dockerfile` means editing
  documentation does not invalidate the `COPY . .` layer. Copying `go.mod`/`go.sum` and running
  `go mod download` before `COPY . .` keeps the dependency layer cached across source-only changes.
- No `HEALTHCHECK` is baked in; the probe command, interval and start period are left to the runtime
  (`docker run --health-cmd`, Compose, Kubernetes), and the endpoints it should call already exist
  (decision 11).

### 20. Kubernetes: two replicas, one ReadWriteOnce volume, one node

**Decision.** `k8s/` holds a Kustomization, a `Deployment` with `replicas: 2`, a `ClusterIP`
`Service` and a `1Gi` `ReadWriteOnce` `PersistentVolumeClaim` mounted at `/data`; a
`configMapGenerator` supplies `HTTP_ADDR`, `DATABASE_URL=/data/todos.db`, `RUN_MIGRATIONS=true` and
`LOG_LEVEL`. Probes (`/health/live` every 10 s, `/health/ready` every 5 s), resource requests and
limits, `fsGroup: 10001` and `seccompProfile: RuntimeDefault` are set on the pod. No affinity rules,
namespace or overlays are included.

**Why.**

- **Access mode and node placement.** `ReadWriteOnce` lets many pods mount a volume, but only on
  one node — exactly SQLite's requirement that all processes share a host and a local filesystem.
  On kind the default `standard` StorageClass (`rancher.io/local-path`, `WaitForFirstConsumer`)
  provisions the volume on the node of the first pod and writes `nodeAffinity` for that node into
  the `PersistentVolume`, which constrains the second replica to the same node; the manifest
  therefore needs no affinity rules. `ReadWriteOncePod` would have been wrong (one pod only), and a
  network-backed shared class would break WAL's locking assumptions.
- **The probes map onto the two health endpoints** (decision 11): liveness asks only whether the
  process is up; readiness asks whether the database answers and migrations are complete, so a pod
  that is still migrating — or whose volume has not mounted — receives no traffic. Because both
  replicas start with `RUN_MIGRATIONS=true`, the migration lock (decision 10) is what makes their
  simultaneous first boot safe.
- **Resources are initial boundaries, not measurements.** `25m`/`32Mi` requests and `250m`/`128Mi`
  limits are enough for this workload and show the required configuration; in production they would
  be tuned against observed usage.
- **Pod security repeats the image's choices.** The container already runs as `10001`; `fsGroup:
  10001` asks the kubelet to make the volume group-writable for that user on volume types that
  support ownership management, and `seccompProfile: RuntimeDefault` keeps the syscall filter at the
  runtime's default. (On kind's local-path volumes the provisioner already creates the directory
  world-writable, so `fsGroup` is belt-and-braces there.)
- **Kustomize keeps configuration out of the source tree and rolls pods when it changes.** The
  generated ConfigMap carries a content hash (`todo-api-config-gbc72c5m45` at the time of writing)
  and the Deployment references the hashed name, so editing a literal and re-running
  `kubectl apply -k k8s/` starts a new rollout instead of leaving pods on stale environment values.
- **The Service is a plain `ClusterIP`** with no session affinity: requests are spread over both
  replicas, and consistency still holds because the replicas share the file, not a session.
  `kubectl port-forward` is enough for local access; no cloud load balancer is needed.
- **Termination is graceful by default.** The pod's `terminationGracePeriodSeconds` (30 s) exceeds
  `SHUTDOWN_TIMEOUT` (20 s), so `SIGTERM` → drain → exit always completes — unlike `docker stop`'s
  10 s default (decision 19). Rolling updates use the default strategy (`maxSurge` 1,
  `maxUnavailable` 0 for two replicas), so a new pod becomes ready before an old one is terminated.
- **No registry is assumed.** `image: todo-api:latest` with `imagePullPolicy: IfNotPresent` works
  with `kind load docker-image`; `kubectl rollout restart` picks up a rebuilt image with the same
  tag.

### Trade-offs and limitations

- `PUT` has partial-update semantics (decision 6).
- `GET /todos` returns the whole collection with no pagination or filtering; acceptable at a
  10 000-item cap.
- Records carry no timestamps (`created_at`/`updated_at`).
- Readiness requires `version ≥ 1`; adding a second migration does not raise that bar, so a database
  parked at version 1 would still be reported ready.
- `IS_PROD` recognizes only the literal `true`, whereas other booleans accept any `strconv.ParseBool` spelling.
- SQLite's single-writer model means write throughput does not scale with replicas; WAL and the busy
  timeout make it *safe*, not *fast*, to run many writers.
- `docker stop` waits 10 s by default, less than `SHUTDOWN_TIMEOUT` (20 s); pass `--stop-timeout`
  or `-t` so in-flight requests can drain.
- The image declares no `HEALTHCHECK` and the repository ships no Compose manifest; health settings
  are supplied at run time.
- The build stage pins `golang:1.27.5-bookworm` with no build argument, so a toolchain bump means
  editing both `go.mod` and the `Dockerfile`.
- Sharing an embedded database imposes deployment constraints: a filesystem WAL can lock on, the
  `ReadWriteOnce` access mode, and node placement — both replicas must run on the node that holds
  the volume.
- Co-location couples the replicas' availability to that one node: losing it takes both replicas
  down at once, and rolling updates happen on the same node as the live traffic.
- On a multi-node cluster with block storage, two replicas on one `ReadWriteOnce` volume need
  explicit pod affinity (or a node-pinned volume) to avoid multi-attach errors; this manifest relies
  on a single-node cluster and a node-affine volume.
- Scaling across nodes or raising write concurrency means a client-server database (PostgreSQL,
  MySQL) with stateless replicas; backup, point-in-time recovery, replication and multi-node
  failover are out of scope here.
