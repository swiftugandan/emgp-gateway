#!/bin/sh
# Print a ready-to-paste MCP client config, then exit 0.
# Do not print EMGP_* secrets or minted bearer tokens.
set -eu

ready=0
i=0
while [ "$i" -lt 100 ]; do
  if wget -q -T 1 -O /dev/null "http://127.0.0.1:8080/readyz" \
    && wget -q -T 1 -O /dev/null "http://127.0.0.1:8092/.well-known/oauth-authorization-server/as"; then
    ready=1
    break
  fi
  i=$((i + 1))
  sleep 0.3
done

cat <<'EOF'
emgp-gateway compose quickstart

MCP endpoint (canonical resource and client URL):
  http://127.0.0.1:8080/mcp

Paste into an MCP client:

{
  "mcpServers": {
    "emgp-gateway": {
      "url": "http://127.0.0.1:8080/mcp",
      "headers": {
        "Authorization": "Bearer <access_token>"
      }
    }
  }
}

Mint <access_token> inside the shared network namespace. The test authority
admin hook is loopback-only and is not published on the host:

  docker compose -f deploy/compose.yaml exec --entrypoint /bin/sh authority -c \
    'wget -qO- --header="Content-Type: application/json" --post-data="{\"subject\":\"user:dev\",\"expires_in\":900}" http://127.0.0.1:8092/__admin/access-token'

Use the access_token field as the bearer token. Do not commit it.
OAuth client id: emgp-resource-server-client
OAuth client secret: EMGP_AUTH_CLIENT_SECRET (generated at start, not printed)

Fixture, authority and this printer share the gateway network namespace,
so 127.0.0.1:8080, :8091, :8092 and :9090 are the gateway loopback.
The authority is a non-production test fixture. This is not a certification.
EOF

if [ "$ready" -eq 1 ]; then
  echo "Stack was ready."
else
  echo "Stack was not ready yet; the config above is still the one to paste."
fi
exit 0
