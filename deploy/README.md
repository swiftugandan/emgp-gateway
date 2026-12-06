# Deploy

## Compose

From a clean clone, at the repository root:

```sh
docker compose -f deploy/compose.yaml up
```

Needs Docker with Compose v2. The command builds the distroless gateway image from the repository `Dockerfile` and the suite binary from `third_party/emgp-conformance` (that tree is not modified). `print-client-config` prints a client config for `http://127.0.0.1:8080/mcp` and how to mint a token, then exits 0. The other services keep running. Read the config again with:

```sh
docker compose -f deploy/compose.yaml logs print-client-config
```

Stop and delete the generated secrets with `docker compose -f deploy/compose.yaml down -v`.

This stack does not run the conformance suite. It is not a certification, and the project is not "EMGP certified".

### Shared network namespace

The suite authority refuses a non-loopback bind unless it has TLS and an admin token. The runner refuses non-loopback HTTP. `fixture`, `authority`, `print-client-config` and `host-forward` set `network_mode: service:gateway`, so they join the gateway network namespace and `127.0.0.1` is the gateway's loopback:

| Port | Process |
|---|---|
| 127.0.0.1:8080 | gateway MCP |
| 127.0.0.1:9090 | gateway admin (loopback, no admin token) |
| 127.0.0.1:8091 | suite fixture |
| 127.0.0.1:8092 | suite test authority, issuer `http://127.0.0.1:8092/as`, audience `http://127.0.0.1:8080/mcp` |

The gateway config is [`examples/gateway.json`](../examples/gateway.json). It listens on loopback, sets `resource` to `http://127.0.0.1:8080/mcp`, points the upstream at the fixture, and validates JWTs from that authority. Secrets are environment references (`EMGP_UPSTREAM_TOKEN`, `EMGP_CURSOR_KEYS`). No secret value is committed.

`runtime-init` (BusyBox) writes those values, plus the authority client secrets, into a volume at start. The gateway image is distroless and has no shell, so the init container also copies its static BusyBox into that volume. The gateway entrypoint loads the env file and execs `emgp-gateway serve -c /config/gateway.json`.

Host ports `127.0.0.1:8080` and `127.0.0.1:9090` are published on the gateway service. A process bound only to `127.0.0.1` inside the namespace does not accept connections that arrive on the container's other interface, so `host-forward` DNATs those two ports back to loopback (`route_localnet` is set on the gateway service). If that helper cannot change iptables, clients inside the namespace still use `127.0.0.1`. The authority admin port is not published.

The authority is the suite's non-production test authority. Do not point it at production data.

## Kubernetes

[`k8s/`](k8s/) is a non-root Deployment and Service. It does not contain secret values. Create the secret out of band, then apply:

```sh
kubectl create secret generic emgp-gateway-secrets \
  --from-literal=upstream-token="$(openssl rand -hex 32)" \
  --from-literal=cursor-keys="k1:$(openssl rand -base64 32)"
kubectl apply -k deploy/k8s
```

The image name in the manifest is `emgp-gateway:local`. Build and tag the repository `Dockerfile` before applying. Replace `gateway.example`, `upstream.example` and `idp.example` in [`k8s/gateway.json`](k8s/gateway.json). The Service exposes MCP on 8080 only. Admin stays on `127.0.0.1:9090` inside the pod. The pod listens on `0.0.0.0:8080` because Service traffic is not loopback; that is why this manifest does not reuse the compose config.
