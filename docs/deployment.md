# Deployment

How to run `emgp-gateway` as a binary, a container, or a Kubernetes sketch. The Compose quickstart is [../deploy/compose.yaml](../deploy/compose.yaml). Schema fields are in [config.md](config.md). This is not a certification.

## Binary

Needs Go 1.22+ to build from source.

```sh
make build
./bin/emgp-gateway validate -c examples/gateway.json
./bin/emgp-gateway doctor -c examples/gateway.json
./bin/emgp-gateway serve -c examples/gateway.json
```

`CGO_ENABLED=0`. The binary is static.

`validate` prints every config problem with its JSON path and a hint, then exits 1. It does not need the named environment variables to be set. It does reject an inline `"value"`.

`doctor` exits 1 if any check fails. Upstream reachability is a TCP dial, the same class of check as `/readyz`. It never POSTs to `/mcp`. `doctor -c examples/gateway.json` fails when nothing is listening on that file's upstream URL.

`serve` loads the file, then listens. SIGTERM and SIGINT turn readiness off, drain in-flight requests, and exit within `limits.shutdown_grace`. SIGHUP loads, validates, then swaps the snapshot. A bad file keeps the last known good config. `POST /admin/v1/reload` does the same reload.

## Health

Both listeners serve these paths:

- `GET /healthz` returns `ok` if the process is up.
- `GET /readyz` returns `ready` when config is loaded and each `servers[].upstream.url` accepts a TCP dial. It never POSTs to `/mcp`.

## Secrets by reference

Secrets are `*_env` or `*_file` only. An inline `"value"` fails validation.

Typical references:

| Field | Example |
|---|---|
| `servers[].upstream.credential.value_env` | `EMGP_UPSTREAM_TOKEN` |
| `servers[].upstream.credential.value_file` | `/run/secrets/upstream-token` |
| `servers[].upstream.credential.client_secret_env` | OAuth client credentials |
| `EMGP_CURSOR_KEYS` | Cursor HMAC ring (`kid:base64`, comma-separated). `wire.go` calls `ParseKeyRing("")`, which reads this name. |
| `admin.token_env` | required when `admin.addr` is not loopback |

`emgp-gateway keys gen` prints one ring entry (`k1:` plus standard base64 of 32 random bytes).

Do not log or commit tokens, `Authorization` headers, bodies, arguments or cursors.

## TLS termination

`listen` has no certificate fields. Terminate TLS for `/mcp` in a reverse proxy in front of the gateway. Set `servers[].resource` to the public URL clients put in `aud` (for example `https://gateway.example/mcp`). That URI is not the listen address.

The admin listener is separate. Loopback admin (`127.0.0.1` or `::1`) needs no token and no TLS. A non-loopback admin address needs all of:

- `admin.token_env`
- `admin.tls_cert_file`
- `admin.tls_key_file`

The process then serves admin with TLS 1.2 or newer. Callers send `Authorization: Bearer` with the value of that environment variable. Loopback peers skip the token check even when TLS is configured. The check uses the TCP peer address, not the `Host` header.

`http` resource and issuer URLs are allowed only for loopback hosts.

## Docker

```sh
docker build -t emgp-gateway .
docker run --rm emgp-gateway version
```

The image is `gcr.io/distroless/static-debian12:nonroot`. It runs as `nonroot`. It has no shell. Mount a config file and pass `serve -c`.

```sh
docker run --rm \
  --read-only \
  -v "$PWD/gateway.json:/config/gateway.json:ro" \
  -e EMGP_UPSTREAM_TOKEN \
  -e EMGP_CURSOR_KEYS \
  -p 127.0.0.1:8080:8080 \
  emgp-gateway serve -c /config/gateway.json
```

The process inside the image listens on whatever `listen.addr` says. `127.0.0.1:8080` inside the container is not the host's loopback unless you share the network namespace.

## Compose

```sh
docker compose -f deploy/compose.yaml up
```

Compose is the one-command local path. Fixture, authority and `print-client-config` join the gateway network namespace so `127.0.0.1` is the gateway loopback. Secrets are generated at start. See [../deploy/README.md](../deploy/README.md).

The compose authority is a loopback test fixture. Local testing only. This command does not run the conformance suite.

## Kubernetes

[`../deploy/k8s/`](../deploy/k8s/) is a non-root Deployment and Service. It does not contain secret values. Create the secret out of band, then apply:

```sh
kubectl create secret generic emgp-gateway-secrets \
  --from-literal=upstream-token="$(openssl rand -hex 32)" \
  --from-literal=cursor-keys="k1:$(openssl rand -base64 32)"
kubectl apply -k deploy/k8s
```

The image name in the manifest is `emgp-gateway:local`. Build and tag the repository `Dockerfile` before applying. Replace `gateway.example`, `upstream.example` and `idp.example` in [`../deploy/k8s/gateway.json`](../deploy/k8s/gateway.json).

The Service exposes MCP on 8080 only. Admin stays on `127.0.0.1:9090` inside the pod. The pod listens on `0.0.0.0:8080` because Service traffic is not loopback. That is why this manifest does not reuse `examples/gateway.json`.

The sketch probes `/healthz` for both liveness and readiness. `/readyz` is the TCP-upstream check. Point the readiness probe at `/readyz` if you want that.

Task ownership is an in-memory store (`state.tasks.store` is `memory`). Two replicas do not share task owners. Event cursors are HMAC-sealed and are stateless across replicas if they share `EMGP_CURSOR_KEYS`.

## Release

`make release-snapshot` builds linux and darwin binaries, checksums, SPDX SBOMs and local images. It does not sign and does not publish.

`.github/workflows/release.yml` runs only on a `v*.*.*` tag. It publishes `ghcr.io/swiftugandan/emgp-gateway` (linux amd64 and arm64) and signs the checksum file and image with keyless cosign. Pull requests never push that tag.
