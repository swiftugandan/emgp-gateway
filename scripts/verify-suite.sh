#!/usr/bin/env bash
# Recompute the vendored suite tree digest using the command recorded in
# third_party/emgp-conformance/UPSTREAM.md. Any accidental edit fails.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
DIR="$ROOT/third_party/emgp-conformance"
cd "$DIR"
want="$(awk '/^```$/{n++; next} n==1 && NF{print; exit}' UPSTREAM.md | awk 'NR==1{print $1}')"
if [[ -z "$want" ]]; then
  echo "verify-suite: could not read tree digest from UPSTREAM.md" >&2
  exit 1
fi
got="$(find . -type f ! -name UPSTREAM.md -print0 | LC_ALL=C sort -z | xargs -0 sha256sum | sha256sum | awk '{print $1}')"
if [[ "$got" != "$want" ]]; then
  echo "verify-suite: tree digest mismatch" >&2
  echo "  want $want" >&2
  echo "  got  $got" >&2
  echo "third_party/emgp-conformance/ is a pristine copy. Do not edit it." >&2
  exit 1
fi
echo "verify-suite: ok $got"
