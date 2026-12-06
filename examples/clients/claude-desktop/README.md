# Claude Desktop

Copy [claude_desktop_config.json](claude_desktop_config.json) into Claude Desktop's user config. Merge the `emgp-gateway` entry if that file already has other servers. Then quit Claude Desktop fully and restart it.

Config path, from the official local-servers guide:

- macOS: `~/Library/Application Support/Claude/claude_desktop_config.json`
- Windows: `%APPDATA%\Claude\claude_desktop_config.json`
- Linux: `~/.config/Claude/claude_desktop_config.json`

Replace `<access_token>` with a token minted from the Compose stack. See [../README.md](../README.md).

## Why stdio, not `url`

The official remote-servers guide for Claude is Custom Connectors: Settings, Connectors, Add custom connector, then a URL. That dialog has no bearer-header field. Desktop's user JSON (`claude_desktop_config.json`) is the stdio shape (`command`, `args`, `env`) from the local-servers guide.

This example keeps that stdio shape and runs [`mcp-remote`](https://www.npmjs.com/package/mcp-remote) against `http://127.0.0.1:8080/mcp`. `--header` plus `Authorization:${AUTH_HEADER}` (no space around the colon) is the Windows-safe form from the mcp-remote README.

Needs Node.js so `npx` can run.

The compose authority is a loopback test fixture. Local testing only.

## Docs used

- https://modelcontextprotocol.io/docs/develop/connect-local-servers
- https://modelcontextprotocol.io/docs/develop/connect-remote-servers
- https://www.npmjs.com/package/mcp-remote

## Verification

JSON parsed with `json.loads`. Not tried against Claude Desktop.
