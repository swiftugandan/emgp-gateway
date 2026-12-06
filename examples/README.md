# Examples

[`gateway.json`](gateway.json) is the config mounted by the Docker Compose quickstart. From the repository root:

```sh
docker compose -f deploy/compose.yaml up
```

`print-client-config` prints a client config for `http://127.0.0.1:8080/mcp` and how to mint a token, then exits.

Per-client files for Claude Desktop, Cursor, VS Code, Codex CLI and MCP Inspector are in [`clients/`](clients/).

The compose authority is a non-production test fixture. This project is not EMGP certified.

See [deploy/README.md](../deploy/README.md).
