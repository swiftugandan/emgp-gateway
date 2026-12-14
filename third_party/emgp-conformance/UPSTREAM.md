# Upstream record: EMGP conformance suite

This directory is a vendored copy of the EMGP conformance suite. It is a separate Go module (see `go.mod`) and is not part of the gateway build.

| Item | Value |
|---|---|
| Suite | EMGP conformance suite |
| Version | 0.3.0 (EMGP profile 0.3.0, MCP baseline `2026-07-28`) |
| Source repository | https://github.com/swiftugandan/emgp-conformance |
| Source tag | untagged |
| Source commit | `13042310e77f26e0a40248994ac032de072f86cb` |
| Copyright | Copyright (c) 2026 EMGP project contributors |
| Licence | MIT (see `LICENSE` in this directory) |
| Local modifications | None. Files are byte-identical to source commit `13042310e77f26e0a40248994ac032de072f86cb`, except that this gateway-specific record is added |
| Added by this repository | This file only |

## Tree digest

```
7fffd62e0b3d5799d2c6fb2de10e2ce628eb62ed760e98b811efbda30935a94d
```

Computed over every file in this directory except `UPSTREAM.md`, with this command (GNU coreutils), run from this directory:

```sh
find . -type f ! -name UPSTREAM.md -print0 | LC_ALL=C sort -z | xargs -0 sha256sum | sha256sum
```

The suite is pinned by this tree digest because commit `13042310e77f26e0a40248994ac032de072f86cb` is not yet an immutable release tag. CI recomputes the digest; any accidental edit fails the build.
