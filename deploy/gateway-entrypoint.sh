#!/bin/sh
# Distroless has no shell. runtime-init copies a static busybox onto the
# shared volume and this script loads generated secrets, then execs the
# gateway. Arguments are the image command, normally: serve -c /config/gateway.json
set -eu
# shellcheck disable=SC1091
. /load-runtime-env.sh
load_runtime_env
if [ -z "${EMGP_UPSTREAM_TOKEN:-}" ] || [ -z "${EMGP_CURSOR_KEYS:-}" ]; then
  echo "emgp-gateway: runtime secrets were not loaded" >&2
  exit 1
fi
exec /emgp-gateway "$@"
