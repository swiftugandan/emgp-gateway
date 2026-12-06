# Contributing to emgp-gateway

Thanks for your interest. The project is **pre-1.0**. Please read this page before opening a pull request.

By taking part you agree to follow the [Code of Conduct](CODE_OF_CONDUCT.md). To report a security problem, use [SECURITY.md](SECURITY.md), not a public issue.

## Where the work is tracked

Everything is tracked in [GitHub issues](https://github.com/swiftugandan/emgp-gateway/issues), grouped into three milestones: *Foundation*, *M1 conformance* and *Pro-grade polish*. Issues labelled `good first issue` or `help wanted` are good places to start. Comment on an issue before you start so two people don't do the same work.

## Making a change

1. Fork the repository, or create a branch if you have write access. Branch from the latest `main`.
2. Keep the change small: **one issue, one pull request**.
3. Sign off every commit (see *Developer Certificate of Origin* below).
4. Open a pull request into `main`. The description must contain a closing keyword for its issue, for example `Closes #123`. The pull request template has a checklist.
5. A maintainer reviews and merges. Every pull request into `main` needs the owner's approval before it merges, and nobody pushes directly to `main`.

## Ground rules

- **Go standard library only in the core packages.** Third-party dependencies are not accepted in the core module. Optional integrations, such as OpenTelemetry, live in separate Go modules under `contrib/`.
- **No secrets in the repository.** Test keys and tokens are generated at runtime. Never log or commit tokens, `Authorization` headers, request bodies or cursors.
- **The vendored conformance suite is read-only.** Do not edit anything under `third_party/emgp-conformance/`. Suite upgrades are their own pull request.
- **Tests and docs go with the code.** Behaviour changes need tests, and user-visible changes need docs in the same pull request.
- **Changing a shared contract** (the Go interfaces in `docs/contract.md`, once it exists, or the config structs) needs its own small pull request labelled `contract-change`.
- Conformance claims must stay honest. Do not describe the project as "EMGP certified" or "fully conformant".

## Local loop

```sh
make build
make test
make lint
make fuzz-smoke
make conformance
make conformance ONLY=CORE-02
make dev
```

`go test ./...` at the repository root does not include `third_party/emgp-conformance/` (it is a separate module). Do not edit that directory.

Every pull request into `main` needs the owner's approval. Do not merge, and do not push to `main`.

## Developer Certificate of Origin (DCO)

This project uses the [Developer Certificate of Origin](https://developercertificate.org/) instead of a CLA. Every commit must carry a `Signed-off-by` line that matches the commit author:

```
Signed-off-by: Your Name <you@example.com>
```

Add it automatically with `git commit -s`. To fix a commit you already made, run `git commit --amend -s --no-edit` for the last one, or `git rebase --signoff main` for a branch. The sign-off means you agree to the following:

```
Developer Certificate of Origin
Version 1.1

Copyright (C) 2004, 2006 The Linux Foundation and its contributors.

Everyone is permitted to copy and distribute verbatim copies of this
license document, but changing it is not allowed.


Developer's Certificate of Origin 1.1

By making a contribution to this project, I certify that:

(a) The contribution was created in whole or in part by me and I
    have the right to submit it under the open source license
    indicated in the file; or

(b) The contribution is based upon previous work that, to the best
    of my knowledge, is covered under an appropriate open source
    license and I have the right under that license to submit that
    work with modifications, whether created in whole or in part
    by me, under the same license (unless I am permitted to submit
    under a different license), as indicated in the file; or

(c) The contribution was provided directly to me by some other
    person who certified (a), (b) or (c) and I have not modified
    it.

(d) I understand and agree that this project and the contribution
    are public and that a record of the contribution (including all
    personal information I submit with it, including my sign-off) is
    maintained indefinitely and may be redistributed consistent with
    this project or the open source license(s) involved.
```

## Licence of contributions

Contributions are licensed under the [Apache License 2.0](LICENSE), the same as the project. The vendored suite under `third_party/emgp-conformance/` keeps its own MIT licence (see [NOTICE](NOTICE)).
