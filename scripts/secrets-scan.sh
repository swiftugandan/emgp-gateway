#!/usr/bin/env bash
# Fail if the tree looks like it contains secrets. Testdata is excluded.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
fail=0
scan() {
  local pattern="$1" label="$2"
  if grep -RInE --exclude-dir=.git --exclude-dir=testdata --exclude-dir=third_party \
      --exclude='*.md' --exclude='*.json' "$pattern" . >/tmp/secrets-scan.out 2>/dev/null; then
    echo "secrets-scan: possible $label:"
    cat /tmp/secrets-scan.out
    fail=1
  fi
}
if grep -RIl --exclude-dir=.git --exclude-dir=third_party --exclude-dir=testdata \
    --exclude='secrets-scan.sh' \
    -e '-----BEGIN .*PRIVATE KEY-----' . >/tmp/secrets-scan.out 2>/dev/null; then
  echo "secrets-scan: PEM private key:"
  cat /tmp/secrets-scan.out
  fail=1
fi
scan 'eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}' 'JWT-shaped string'
# Inline JSON secrets such as "client_secret":"..."
if grep -RInE --exclude-dir=.git --exclude-dir=testdata --exclude-dir=third_party \
    --include='*.go' --include='*.json' --include='*.yml' --include='*.yaml' \
    '"[^"]*_secret"[[:space:]]*:[[:space:]]*"[^"]+"' . >/tmp/secrets-scan.out 2>/dev/null; then
  echo "secrets-scan: inline *_secret value:"
  cat /tmp/secrets-scan.out
  fail=1
fi
if [[ "$fail" -ne 0 ]]; then
  exit 1
fi
echo "secrets-scan: ok"
