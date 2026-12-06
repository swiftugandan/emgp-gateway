# Deployment

F0 ships a static binary and a distroless image. The Compose quickstart is [../deploy/compose.yaml](../deploy/compose.yaml). A non-root Kubernetes sketch is [../deploy/k8s/](../deploy/k8s/). Neither is a certification.

## Binary

```sh
make build
./bin/emgp-gateway validate -c gateway.json
./bin/emgp-gateway serve -c gateway.json
```

`CGO_ENABLED=0`. SIGTERM drains in-flight requests within `limits.shutdown_grace`. SIGHUP reloads config.

## Health

- `GET /healthz` — process is up.
- `GET /readyz` — config is loaded and upstream TCP dials succeed. It never POSTs to `/mcp`.

## Docker

```sh
docker build -t emgp-gateway .
docker run --rm emgp-gateway version
```

The image runs as non-root. Mount a config file and pass `-c`.

```sh
docker compose -f deploy/compose.yaml up
```

Compose is the one-command path. It mounts [examples/gateway.json](../examples/gateway.json), which listens on `127.0.0.1`, sets `resource` to `http://127.0.0.1:8080/mcp`, and references secrets by environment variable.

## Release

`make release-snapshot` builds linux and darwin binaries, checksums, SPDX SBOMs and local images. It does not sign and does not publish.

`.github/workflows/release.yml` runs only on a `v*.*.*` tag. It publishes `ghcr.io/swiftugandan/emgp-gateway` (linux amd64 and arm64) and signs the checksum file and image with keyless cosign. Pull requests never push that tag.

## Loopback constraint

The conformance authority refuses non-loopback binds without TLS and an admin token. The runner refuses non-loopback HTTP. `make dev` and `make conformance` run fixture, authority and gateway as native processes on loopback.

Compose does the same thing in one network namespace: `fixture`, `authority` and `print-client-config` set `network_mode: service:gateway`, so `127.0.0.1` is the gateway's loopback. Host ports 8080 and 9090 are published on that service. See [../deploy/README.md](../deploy/README.md).
