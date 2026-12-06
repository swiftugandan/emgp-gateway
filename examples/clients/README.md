# MCP client examples

Configs that point at the Compose quickstart: `http://127.0.0.1:8080/mcp` with a bearer token.

The token comes from the suite's loopback test authority. Use this stack for local testing only. Do not point it at production data. The project is not "EMGP certified".

## Start the stack

From the repository root:

```sh
docker compose -f deploy/compose.yaml up
```

`print-client-config` prints a generic `mcpServers` snippet, then how to mint a token. The authority admin hook is loopback-only and is not published on the host. Mint inside the shared network namespace:

```sh
docker compose -f deploy/compose.yaml exec --entrypoint /bin/sh authority -c \
  'wget -qO- --header="Content-Type: application/json" --post-data="{\"subject\":\"user:dev\",\"expires_in\":900}" http://127.0.0.1:8092/__admin/access-token'
```

Use the `access_token` field as the bearer token. Do not commit it. Tokens expire after 900 seconds.

Replace `<access_token>` in the examples, or put the token in `EMGP_TEST_TOKEN` where the example reads an environment variable.

## Clients

| Directory | File | Official docs used |
|---|---|---|
| [claude-desktop/](claude-desktop/) | `claude_desktop_config.json` | [Connect to local MCP servers](https://modelcontextprotocol.io/docs/develop/connect-local-servers), [mcp-remote](https://www.npmjs.com/package/mcp-remote) |
| [cursor/](cursor/) | `mcp.json` | [Cursor MCP](https://cursor.com/docs/mcp) |
| [vscode/](vscode/) | `mcp.json` | [VS Code MCP configuration](https://code.visualstudio.com/docs/agents/reference/mcp-configuration) |
| [codex-cli/](codex-cli/) | `config.toml` | [Codex MCP](https://developers.openai.com/codex/mcp) |
| [mcp-inspector/](mcp-inspector/) | `mcp.json` | [MCP Inspector](https://modelcontextprotocol.io/docs/draft/tools/inspector), [configuration](https://modelcontextprotocol.io/docs/draft/tools/inspector/configuration) |

Each directory has a README that says what was copied from those pages, where to put the file, and what was not tried against the real client.

See [deploy/README.md](../../deploy/README.md) for the shared network namespace.
