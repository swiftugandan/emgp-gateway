#!/bin/sh
set -eu
export HOME="${HOME:-/tmp}"
# shellcheck disable=SC1091
. /usr/local/lib/load-runtime-env.sh
load_runtime_env
case "${1:-}" in
  authority)
    if [ -z "${EMGP_AUTH_CLIENT_SECRET:-}" ] || [ -z "${EMGP_AUTH_IDP_CLIENT_SECRET:-}" ]; then
      echo "emgp-conformance: auth client secrets were not loaded" >&2
      exit 1
    fi
    ;;
  print-client-config)
    exec /usr/local/bin/print-client-config
    ;;
esac
exec /usr/local/bin/emgp-conformance "$@"
