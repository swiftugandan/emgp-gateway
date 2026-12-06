# MCP Inspector

Replace `<access_token>` in [mcp.json](mcp.json), or pass the header on the command line so the file never holds the token.

The gateway speaks MCP `2026-07-28`, so `protocolEra` is `modern`. `"type": "http"` is the Inspector's alias for Streamable HTTP.

Needs Node.js 22.23.4+, 24.22.1+, or 26.12.1+.

CLI (no token in the file):

```sh
npx @modelcontextprotocol/inspector --cli \
  --config examples/clients/mcp-inspector/mcp.json \
  --server emgp-gateway \
  --header "Authorization: Bearer ${EMGP_TEST_TOKEN}" \
  --method initialize
```

`--header` overrides headers from the file for that run.

Web UI:

```sh
npx @modelcontextprotocol/inspector --server-url http://127.0.0.1:8080/mcp --transport http
```

Put the bearer token in the Inspector authentication section. Do not type `localhost:6274` from memory. Open the URL the launcher prints (it carries a per-launch API token).

Mint the token from the Compose stack. See [../README.md](../README.md).

The compose authority is a loopback test fixture. Local testing only.

## Docs used

- https://modelcontextprotocol.io/docs/draft/tools/inspector
- https://modelcontextprotocol.io/docs/draft/tools/inspector/cli
- https://modelcontextprotocol.io/docs/draft/tools/inspector/configuration

## Verification

JSON parsed with `json.loads`. Inspector CLI flags checked against the published CLI page.

`npx @modelcontextprotocol/inspector --cli --config … --server emgp-gateway --header "Authorization: Bearer …" --method initialize` was run against `make dev` on loopback. The result had `protocolVersion` `2026-07-28` and `serverInfo.name` `emgp-fixture`. `tools/list` returned tool names from the fixture. The Inspector web UI was not tried.
