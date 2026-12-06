# Cursor

Copy [mcp.json](mcp.json) to one of:

- `~/.cursor/mcp.json` (every project)
- `.cursor/mcp.json` in a project

Merge the `emgp-gateway` entry if the file already has other servers.

Set `EMGP_TEST_TOKEN` in the environment Cursor is started from, then restart Cursor so it sees the variable. The file uses `${env:NAME}` interpolation from the Cursor MCP page. Remote entries do not support `envFile`.

Mint the token from the Compose stack. See [../README.md](../README.md).

The compose authority is a loopback test fixture. Local testing only.

## Docs used

- https://cursor.com/docs/mcp

## Verification

JSON parsed with `json.loads`. Not tried against Cursor.
