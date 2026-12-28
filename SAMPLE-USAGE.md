# Sample usage

Each command was run against a live instance at `http://localhost:8080`; the output shown is the
real response (`Date`, `X-Request-Id` and the generated `id` will differ on yours).

## Health check

```bash
curl -i http://localhost:8080/health
```

```text
HTTP/1.1 200 OK
Date: Mon, 28 Dec 2026 19:04:16 GMT
Content-Type: application/json; charset=utf-8
Content-Length: 18
Cache-Control: no-store
X-Request-Id: dHpZ-I_PDq4TyqI0pvCX8KdyR1icFiBXIvZD7jiXN4M
X-Xss-Protection: 0
X-Content-Type-Options: nosniff
X-Frame-Options: SAMEORIGIN
Cross-Origin-Embedder-Policy: require-corp
Cross-Origin-Opener-Policy: same-origin
Cross-Origin-Resource-Policy: same-origin
Origin-Agent-Cluster: ?1
Referrer-Policy: no-referrer
X-Dns-Prefetch-Control: off
X-Download-Options: noopen
X-Permitted-Cross-Domain-Policies: none
Vary: Accept-Encoding

{"status":"ready"}
```

## Create a todo

```bash
curl -i -X POST http://localhost:8080/todos \
  -H 'Content-Type: application/json' \
  -d '{"title":"Buy milk"}'
```

```text
HTTP/1.1 201 Created
Date: Mon, 28 Dec 2026 19:04:17 GMT
Content-Type: application/json; charset=utf-8
Content-Length: 82
Cache-Control: no-store
X-Request-Id: vnUu1ms4I2giaubdz01Q8K8403iJEPWkaMALWOFQ1c4
X-Xss-Protection: 0
X-Content-Type-Options: nosniff
X-Frame-Options: SAMEORIGIN
Cross-Origin-Embedder-Policy: require-corp
Cross-Origin-Opener-Policy: same-origin
Cross-Origin-Resource-Policy: same-origin
Origin-Agent-Cluster: ?1
Referrer-Policy: no-referrer
X-Dns-Prefetch-Control: off
X-Download-Options: noopen
X-Permitted-Cross-Domain-Policies: none
Vary: Accept-Encoding

{"id":"8ce12fc9-1992-4c09-b632-f9355b8dcca6","title":"Buy milk","completed":false}
```

## List todos

```bash
curl -i http://localhost:8080/todos
```

```text
HTTP/1.1 200 OK
Date: Mon, 28 Dec 2026 19:04:17 GMT
Content-Type: application/json; charset=utf-8
Content-Length: 84
Cache-Control: no-store
X-Request-Id: bbGNczYXCwEoMAszeJyXH27H8CsEBDzerYzoMKC3dD0
X-Xss-Protection: 0
X-Content-Type-Options: nosniff
X-Frame-Options: SAMEORIGIN
Cross-Origin-Embedder-Policy: require-corp
Cross-Origin-Opener-Policy: same-origin
Cross-Origin-Resource-Policy: same-origin
Origin-Agent-Cluster: ?1
Referrer-Policy: no-referrer
X-Dns-Prefetch-Control: off
X-Download-Options: noopen
X-Permitted-Cross-Domain-Policies: none
Vary: Accept-Encoding

[{"id":"8ce12fc9-1992-4c09-b632-f9355b8dcca6","title":"Buy milk","completed":false}]
```

## Update a todo

```bash
curl -i -X PUT http://localhost:8080/todos/8ce12fc9-1992-4c09-b632-f9355b8dcca6 \
  -H 'Content-Type: application/json' \
  -d '{"completed":true}'
```

```text
HTTP/1.1 200 OK
Date: Mon, 28 Dec 2026 19:04:17 GMT
Content-Type: application/json; charset=utf-8
Content-Length: 81
Cache-Control: no-store
X-Request-Id: CyUbVBxktdbGrq-KkpPKVH0HMKfuGQcE2gbOTNnxCFw
X-Xss-Protection: 0
X-Content-Type-Options: nosniff
X-Frame-Options: SAMEORIGIN
Cross-Origin-Embedder-Policy: require-corp
Cross-Origin-Opener-Policy: same-origin
Cross-Origin-Resource-Policy: same-origin
Origin-Agent-Cluster: ?1
Referrer-Policy: no-referrer
X-Dns-Prefetch-Control: off
X-Download-Options: noopen
X-Permitted-Cross-Domain-Policies: none
Vary: Accept-Encoding

{"id":"8ce12fc9-1992-4c09-b632-f9355b8dcca6","title":"Buy milk","completed":true}
```

## Delete a todo

```bash
curl -i -X DELETE http://localhost:8080/todos/8ce12fc9-1992-4c09-b632-f9355b8dcca6
```

```text
HTTP/1.1 204 No Content
Date: Mon, 28 Dec 2026 19:04:18 GMT
Cache-Control: no-store
X-Request-Id: bdvmT6nFZrszx6Dn9fBFGw03_3cv1dG5sPKteGPABRo
X-Xss-Protection: 0
X-Content-Type-Options: nosniff
X-Frame-Options: SAMEORIGIN
Cross-Origin-Embedder-Policy: require-corp
Cross-Origin-Opener-Policy: same-origin
Cross-Origin-Resource-Policy: same-origin
Origin-Agent-Cluster: ?1
Referrer-Policy: no-referrer
X-Dns-Prefetch-Control: off
X-Download-Options: noopen
X-Permitted-Cross-Domain-Policies: none
Vary: Accept-Encoding

```
