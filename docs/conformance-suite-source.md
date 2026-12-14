# EMGP conformance suite source and vendor lifecycle

## Current state

The gateway consumes suite v0.3.0 from `third_party/emgp-conformance/` as a pinned, read-only snapshot of public repository `swiftugandan/emgp-conformance` at commit `13042310e77f26e0a40248994ac032de072f86cb`. That commit is not yet an immutable release tag, so the lock pins it by the deterministic vendor-tree digest in `conformance/suite.lock.json` and `third_party/emgp-conformance/UPSTREAM.md` (the same digest algorithm as the provenance workflow). Catalogue automation at this pin is 19 automated, 26 conditional and 6 planned (still 51 IDs).

A later refresh should use `make vendor-suite TAG=vX.Y.Z` once the standalone repository publishes an immutable tag.

## Repository contract

The standalone repository is the source of truth for the suite. It must be buildable and testable without cloning `emgp-gateway`, must not import gateway packages, and must use only black-box MCP behaviour as its conformance oracle. Its root contains the Go module, CLI, deterministic upstream fixture, local test authorization authority, test catalogue, documentation, MIT licence and CI workflow. Generated binaries, test outputs, local secrets and gateway-specific configuration are excluded from releases.

The vendor copy under `third_party/emgp-conformance/` is immutable during ordinary gateway work. Do not edit it in protocol, identity, extension, documentation or gateway feature PRs. A suite update is a dedicated vendor-refresh PR that changes the vendor snapshot, `UPSTREAM.md` and `conformance/suite.lock.json` together.

## Release artifact contract

Each standalone suite release publishes these three assets under GitHub release tag `vX.Y.Z`:

- `emgp-conformance-vX.Y.Z.tar.gz` — source tree at archive root; no `.git`, generated binaries or test output.
- `suite-manifest.json` — release provenance and compatibility metadata.
- `SHA256SUMS` — checksums for both assets using the standard `sha256sum` two-space format.

Manifest schema version 1:

```json
{
  "schemaVersion": 1,
  "suiteVersion": "0.4.0",
  "emgpProfileVersion": "0.3.0",
  "mcpProtocolRevision": "2026-07-28",
  "sourceCommit": "full-git-commit-sha",
  "sourceTag": "v0.4.0",
  "license": "MIT",
  "archiveFile": "emgp-conformance-v0.4.0.tar.gz",
  "archiveSha256": "64-lowercase-hex-characters",
  "treeSha256": "64-lowercase-hex-characters",
  "testCatalogueSha256": "64-lowercase-hex-characters",
  "extensionSpecifications": [
    {
      "id": "io.modelcontextprotocol/skills",
      "revision": "exact-spec-revision-or-commit",
      "maturity": "beta",
      "source": "canonical-specification-url"
    }
  ]
}
```

`treeSha256` is computed from the sorted `sha256sum` lines for every source file in the archive, with no generated `UPSTREAM.md`. The release job must compute the archive and tree hashes from the exact bytes it publishes. `suiteVersion` and tag must agree; profile, MCP and extension revisions are independently versioned. Extension maturity must be sourced from the pinned specification/repository at release time, not inferred from the SEP index alone.

The release workflow must run `go test -race ./...`, `go vet ./...`, catalogue validation and a static build before publishing. A release is immutable: corrections require a new patch tag rather than replacing an asset behind an existing tag.

## Vendor refresh

When the standalone repository publishes an immutable tag, update the gateway with:

```sh
make vendor-suite TAG=v0.4.0
make verify-suite
```

Until a tag exists, pin an exact source commit by replacing `third_party/emgp-conformance/` with that tree (no local edits), recomputing the tree digest with the `UPSTREAM.md` `find | sha256sum` pipeline, and updating `conformance/suite.lock.json` in the same PR.

The vendor command downloads only the tagged GitHub release assets, verifies `SHA256SUMS` and manifest digests, rejects unsafe archive paths/links and oversized entries, checks manifest/README/catalogue agreement, runs the suite's Go tests and vet, then replaces the snapshot and lock only after every check succeeds. It generates the gateway-specific `UPSTREAM.md` locally; that file is excluded from the source tree digest.

For review, the vendor PR must include the source tag and commit, archive and tree digests, catalogue count/status delta, licence check, profile/MCP/extension revision delta, test results, and a human-readable source diff. CI verifies the new lock and tree digest. Do not merge the vendor PR until the suite release and its provenance have been independently reviewed.

## Local verification

```sh
make verify-suite
python3 -m unittest discover -s scripts -p 'test_suite_vendor.py'
```

The verification command is offline and standard-library-only. The vendor refresh command requires outbound HTTPS access to public GitHub release assets and a working Go toolchain.
