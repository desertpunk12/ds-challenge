.PHONY: be test fmt vet build tidy sqlc integration-test test-api-sh test-api-ps curl-tests-sh curl-tests-ps \
	docker-build docker-run k8s-deploy kind-up kind-load k8s-up k8s-forward k8s-down

be:
	go run ./cmd/todo-api/main.go

test:
	go test ./...

integration-test:
	go test ./internal/todo-api/integration -count=1 -v

fmt:
	go fmt ./...

vet:
	go vet ./...

build:
	go build ./...

tidy:
	go mod tidy

sqlc:
	go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.32.0 generate

# PowerShell launcher for the *-ps targets: pwsh (PowerShell 7+) when installed, else Windows PowerShell.
PWSH := $(if $(shell command -v pwsh 2>/dev/null),pwsh,powershell) -NoProfile -ExecutionPolicy Bypass -File

test-api-sh:
	./scripts/test-api.sh

test-api-ps:
	$(PWSH) scripts/test-api.ps1

curl-tests-sh:
	./scripts/curl-tests.sh

curl-tests-ps:
	$(PWSH) scripts/curl-tests.ps1

# kind / Kubernetes: cluster name, image tag, localhost port for the port-forward.
KIND_CLUSTER    ?= todo-api
IMAGE           ?= todo-api:latest
LOCAL_PORT      ?= 8080
ROLLOUT_TIMEOUT ?= 180s
# Every kubectl call below targets the kind cluster explicitly, whatever the current context is.
KUBECTL_KIND    := kubectl --context kind-$(KIND_CLUSTER)

docker-build:
	docker build -t $(IMAGE) .

docker-run:
	docker run --rm -p 8080:8080 -v todo-api-data:/data $(IMAGE)

k8s-deploy:
	kubectl apply -k k8s/

# Create the kind cluster only if it does not exist yet, then point kubectl at it.
kind-up:
	kind get clusters | grep -qx "$(KIND_CLUSTER)" || kind create cluster --name "$(KIND_CLUSTER)"
	kubectl config use-context "kind-$(KIND_CLUSTER)"

# Build the image and load it into the kind node; no registry needed.
kind-load: kind-up docker-build
	kind load docker-image $(IMAGE) --name $(KIND_CLUSTER)

# The whole local flow in one command: cluster -> image -> deploy -> wait -> forward to localhost.
# The rollout restart is needed because the tag never changes (:latest + IfNotPresent), so a plain
# re-apply would leave the pods on the previously loaded image.
# Ctrl-C only stops the port-forward; the cluster keeps running (`make k8s-forward` re-establishes it).
k8s-up: kind-load
	$(KUBECTL_KIND) apply -k k8s/
	$(KUBECTL_KIND) rollout restart deployment/todo-api
	$(KUBECTL_KIND) rollout status deployment/todo-api --timeout=$(ROLLOUT_TIMEOUT)
	@echo "todo-api (kind: $(KIND_CLUSTER)) -> http://localhost:$(LOCAL_PORT)  (Ctrl-C to stop forwarding)"
	$(KUBECTL_KIND) port-forward svc/todo-api $(LOCAL_PORT):8080 --address 127.0.0.1

k8s-forward:
	$(KUBECTL_KIND) port-forward svc/todo-api $(LOCAL_PORT):8080 --address 127.0.0.1

k8s-down:
	$(KUBECTL_KIND) delete -k k8s/
	kind delete cluster --name $(KIND_CLUSTER)
