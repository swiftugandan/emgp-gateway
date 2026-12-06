# Deployment

F0 ships a static binary and a distroless image. Compose and Kubernetes examples land in workstream D.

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

## Release

`make release-snapshot` builds linux and darwin binaries, checksums, SPDX SBOMs and local images. It does not sign and does not publish.

`.github/workflows/release.yml` runs only on a `v*.*.*` tag. It publishes `ghcr.io/swiftugandan/emgp-gateway` (linux amd64 and arm64) and signs the checksum file and image with keyless cosign. Pull requests never push that tag.

## Loopback constraint

The conformance authority refuses non-loopback binds without TLS and an admin token. `make dev` and `make conformance` run fixture, authority and gateway as native processes on loopback. Docker Compose must share one network namespace (workstream D).
