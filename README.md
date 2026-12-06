# emgp-gateway

> **Status: pre-alpha, under construction.** There is no working gateway in this repository yet. Nothing here is ready to run or to depend on.

`emgp-gateway` is an open source [MCP](https://modelcontextprotocol.io) gateway written in Go. It sits between MCP clients and an upstream MCP server and enforces authentication, authorization and transport rules on the way through.

## Goal

The target is a gateway that passes the **37 runnable tests** of the EMGP conformance suite v0.3.0 (MCP baseline `2026-07-28`). The suite also lists 14 tests it has not automated yet. It is not a certification authority, and this project makes no claim of "EMGP certified" or "fully conformant". Today it passes none of them, because the gateway has not been written.

The conformance suite is vendored unmodified in [`third_party/emgp-conformance/`](third_party/emgp-conformance/). It is the project's acceptance test: the gateway is done when that suite passes against it.

## Design intent

These are plans, not features:

- **Go standard library only in the core.** Optional integrations such as OpenTelemetry export live in separate modules.
- **A polished command-line interface first.** An admin web page comes after the first milestone.
- **Machine-readable errors, honest docs and clear configuration errors**, for both people and agents.

## Roadmap and tracking

Work is tracked in GitHub issues, grouped into three milestones: *Foundation*, *M1 conformance* and *Pro-grade polish*.

- [Open issues](https://github.com/swiftugandan/emgp-gateway/issues)
- [Milestones](https://github.com/swiftugandan/emgp-gateway/milestones)

## Contributing

Contributions are welcome once the foundation lands. Please read [CONTRIBUTING.md](CONTRIBUTING.md) first. Commits need a DCO sign-off (`git commit -s`), and every change goes through a pull request. Please follow the [Code of Conduct](CODE_OF_CONDUCT.md). To report a security problem, see [SECURITY.md](SECURITY.md).

## Licence

Copyright 2026 Swift Ugandan. Licensed under the [Apache License, Version 2.0](LICENSE).

The vendored conformance suite in `third_party/emgp-conformance/` is Copyright (c) 2026 EMGP project contributors and is licensed under the MIT License. See [NOTICE](NOTICE).
