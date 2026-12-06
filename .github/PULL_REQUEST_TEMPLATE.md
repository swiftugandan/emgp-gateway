## What and why

<!-- One or two sentences. What does this change, and why? -->

## Issue

<!-- Required. Use a closing keyword for the issue this PR completes. One issue per PR. -->

Closes #

## Checklist

- [ ] The description above contains `Closes #<issue number>`
- [ ] Every commit is signed off (`git commit -s`, see [CONTRIBUTING.md](../CONTRIBUTING.md))
- [ ] Tests added or updated, and they pass
- [ ] Docs updated if behaviour, config or errors changed
- [ ] Core packages import only the Go standard library
- [ ] No secrets, tokens or key material in code, tests, logs or fixtures
- [ ] Nothing under `third_party/emgp-conformance/` was edited
- [ ] If this changes a shared contract (`docs/contract.md`, `internal/app/wire.go` or a config struct): the PR is labelled `contract-change`

## Conformance

<!-- Paste the relevant `make conformance` result once that target exists, and name the test IDs this PR turns green or keeps green. Write "n/a" if none. -->
