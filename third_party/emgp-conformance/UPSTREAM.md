# Upstream record: EMGP conformance suite

This directory is a vendored copy of the EMGP conformance suite. It is a separate Go module (see `go.mod`) and is not part of the gateway build.

| Item | Value |
|---|---|
| Suite | EMGP conformance suite |
| Version | 0.3.0 (EMGP profile 0.3.0, MCP baseline `2026-07-28`) |
| Source | Supplied by Swift Ugandan as a zip archive, 6 Dec 2026. No public upstream repository was found at that date |
| Zip SHA-256 | `53064c4cdade509cbc1ec2300287bbb92dbfdefaf2726561cd30eab3fedb6fed` |
| Copyright | Copyright (c) 2026 EMGP project contributors |
| Licence | MIT (see `LICENSE` in this directory) |
| Local modifications | None. Files are byte-identical to the zip, except that the compiled binary `bin/emgp-conformance` is left out |
| Added by this repository | This file only |

## Tree digest

```
54f797de5189dda8447775261db77c285d7c6140af9ed97d98f588800a628a02
```

Computed over every file in this directory except `UPSTREAM.md`, with this command (GNU coreutils), run from this directory:

```sh
find . -type f ! -name UPSTREAM.md -print0 | LC_ALL=C sort -z | xargs -0 sha256sum | sha256sum
```

The foundation work adds a script that recomputes this digest in CI, so any accidental edit fails the build.
