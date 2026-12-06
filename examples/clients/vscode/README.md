# VS Code

Copy [mcp.json](mcp.json) to one of the native Copilot destinations from the current VS Code MCP reference:

- `~/.copilot/mcp-config.json` (or `$COPILOT_HOME/mcp-config.json`) for a personal server
- `.mcp.json` at the workspace root to share the definition

The file uses the portable `mcpServers` object. HTTP servers take `type`, `url` and optional `headers`. Header values may use `${NAME}`. Do not put a literal token in a shared file.

Set `EMGP_TEST_TOKEN` in the environment of the host that runs Copilot, then reload the window.

The older editor-managed file (`.vscode/mcp.json` with a top-level `servers` object) is the deprecated Local harness. This example follows the portable format instead.

Mint the token from the Compose stack. See [../README.md](../README.md).

The compose authority is a loopback test fixture. Local testing only.

## Docs used

- https://code.visualstudio.com/docs/agents/reference/mcp-configuration

## Verification

JSON parsed with `json.loads`. Not tried against VS Code.
