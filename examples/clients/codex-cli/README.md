# Codex CLI

Merge [config.toml](config.toml) into `~/.codex/config.toml`, or into `.codex/config.toml` in a trusted project. The ChatGPT desktop app, Codex CLI and the IDE extension share that file.

The table name is `mcp_servers.emgp_gateway`. `url` is the Streamable HTTP endpoint. `bearer_token_env_var` is the environment variable Codex reads for `Authorization: Bearer`.

Set `EMGP_TEST_TOKEN`, then restart Codex (or the desktop app / IDE extension).

You can also add the server with the CLI once Codex is installed:

```sh
codex mcp add emgp_gateway --url http://127.0.0.1:8080/mcp
```

That command does not set `bearer_token_env_var`. Prefer the TOML fragment for a bearer token.

Mint the token from the Compose stack. See [../README.md](../README.md).

The compose authority is a loopback test fixture. Local testing only.

## Docs used

- https://developers.openai.com/codex/mcp
- https://learn.chatgpt.com/docs/config-file/config-sample.md

## Verification

TOML parsed with Python `tomllib`. Not tried against Codex CLI, ChatGPT desktop, or the IDE extension.
