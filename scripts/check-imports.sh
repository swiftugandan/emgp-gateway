#!/usr/bin/env bash
# Fail if internal packages form a cycle or if feature packages import each other.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

if go list -f '{{if .Error}}{{.ImportPath}}: {{.Error.Err}}{{end}}' ./... | grep .; then
  echo "check-imports: go list reported package errors" >&2
  exit 1
fi

# Cycles: go list -f '{{.ImportPath}} {{join .Deps " "}}' is not enough.
# Use go list with ImportMap / compile import graph of this module only.
python3 - "$ROOT" <<'PY'
import json, subprocess, sys
root = sys.argv[1]
raw = subprocess.check_output(
    ["go", "list", "-json", "./..."],
    cwd=root,
)
decs = []
buf = b""
depth = 0
for line in raw.splitlines(True):
    buf += line
    depth += line.count(b"{") - line.count(b"}")
    if depth == 0 and buf.strip():
        decs.append(json.loads(buf))
        buf = b""

mod = "github.com/swiftugandan/emgp-gateway"
pkgs = {d["ImportPath"]: d for d in decs if d.get("ImportPath", "").startswith(mod)}

def local_imports(d):
    out = []
    for imp in d.get("Imports", []):
        if imp.startswith(mod):
            out.append(imp)
    return out

# Feature packages must not import each other, except jwt -> jwks
# and jwt -> introspection (RFC 7662 after JWT validation).
features = [
    mod + "/internal/protocol",
    mod + "/internal/identity/jwt",
    mod + "/internal/identity/jwks",
    mod + "/internal/identity/introspection",
    mod + "/internal/identity/resourcemeta",
    mod + "/internal/authz",
    mod + "/internal/upstreamcred",
    mod + "/internal/ext/tasks",
    mod + "/internal/ext/events",
    mod + "/internal/ext/skills",
    mod + "/internal/ext/apps",
]
feat_set = set(features)
allowed_feature_imports = {
    mod + "/internal/identity/jwt": {
        mod + "/internal/identity/jwks",
        mod + "/internal/identity/introspection",
    },
}
failed = False
for p in features:
    d = pkgs.get(p)
    if not d:
        continue
    for imp in local_imports(d):
        if imp in feat_set and imp != p and imp not in allowed_feature_imports.get(p, ()):
            print(f"check-imports: feature {p} imports {imp}", file=sys.stderr)
            failed = True

# Simple cycle detection on local imports.
graph = {p: local_imports(d) for p, d in pkgs.items()}
WHITE, GRAY, BLACK = 0, 1, 2
color = {p: WHITE for p in graph}
stack = []

def dfs(u):
    global failed
    color[u] = GRAY
    stack.append(u)
    for v in graph.get(u, []):
        if v not in color:
            continue
        if color[v] == GRAY:
            i = stack.index(v)
            cyc = " -> ".join(stack[i:] + [v])
            print(f"check-imports: cycle {cyc}", file=sys.stderr)
            failed = True
        elif color[v] == WHITE:
            dfs(v)
    stack.pop()
    color[u] = BLACK

for p in graph:
    if color[p] == WHITE:
        dfs(p)

# cmd may import app/server; feature packages must not import app or server.
for p, imps in graph.items():
    if "/internal/" not in p:
        continue
    if p.endswith("/internal/app"):
        continue
    for imp in imps:
        if imp.endswith("/internal/app"):
            print(f"check-imports: {p} must not import app", file=sys.stderr)
            failed = True
        if p.endswith("/internal/mcp") or p.endswith("/internal/gwerr") or p.endswith("/internal/config"):
            if "/internal/" in imp and not (
                imp.endswith("/internal/gwerr")
                or imp.endswith("/internal/config")
                or imp.endswith("/internal/version")
            ):
                # config may not import pipeline; mcp may import gwerr only
                if p.endswith("/internal/mcp") and not imp.endswith("/internal/gwerr"):
                    print(f"check-imports: {p} imports {imp}", file=sys.stderr)
                    failed = True
                if p.endswith("/internal/gwerr") and "/internal/" in imp:
                    print(f"check-imports: {p} imports {imp}", file=sys.stderr)
                    failed = True
                if p.endswith("/internal/config") and "/internal/" in imp and not imp.endswith("/internal/config"):
                    print(f"check-imports: {p} imports {imp}", file=sys.stderr)
                    failed = True

if failed:
    sys.exit(1)
print("check-imports: ok")
PY
