#!/usr/bin/env python3
"""Verify the pinned suite or vendor an immutable EMGP suite GitHub release."""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile
import urllib.request
from collections import Counter
from pathlib import Path, PurePosixPath

ROOT = Path(__file__).resolve().parent.parent
LOCK = ROOT / "conformance" / "suite.lock.json"
DEFAULT_REPO = "swiftugandan/emgp-conformance"
MAX_DOWNLOAD = 200 * 1024 * 1024
MAX_EXTRACTED = 512 * 1024 * 1024
MAX_FILE = 100 * 1024 * 1024
HEX64 = re.compile(r"^[0-9a-f]{64}$")
TAG_RE = re.compile(r"^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$")


class SuiteError(RuntimeError):
    pass


def sha256(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            h.update(chunk)
    return h.hexdigest()


def tree_sha256(root: Path, excluded: tuple[str, ...] = ()) -> str:
    files = [p for p in root.rglob("*") if p.is_file() and p.name not in excluded]
    files.sort(key=lambda p: os.fsencode("./" + p.relative_to(root).as_posix()))
    listing = hashlib.sha256()
    for path in files:
        listing.update(f"{sha256(path)}  ./{path.relative_to(root).as_posix()}\n".encode())
    return listing.hexdigest()


def catalogue(path: Path) -> tuple[list[dict], dict[str, int]]:
    try:
        entries = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        raise SuiteError(f"invalid test catalogue: {exc}") from exc
    if not isinstance(entries, list):
        raise SuiteError("test-catalog.json must be a JSON array")
    ids: set[str] = set()
    counts = Counter()
    for item in entries:
        if not isinstance(item, dict) or not isinstance(item.get("id"), str) or not item["id"].strip():
            raise SuiteError("every test catalogue entry must have a non-empty id")
        if item["id"] in ids:
            raise SuiteError(f"duplicate test ID: {item['id']}")
        ids.add(item["id"])
        if item.get("automation") not in {"automated", "conditional", "planned"}:
            raise SuiteError(f"{item['id']}: invalid automation status")
        counts[item["automation"]] += 1
    return entries, {key: counts.get(key, 0) for key in ("automated", "conditional", "planned")}


def verify_local(root: Path = ROOT) -> dict:
    lock = json.loads((root / "conformance/suite.lock.json").read_text(encoding="utf-8"))
    vendor = root / lock["vendor"]["path"]
    actual_tree = tree_sha256(vendor, tuple(lock["vendor"].get("treeHashExcludes", ["UPSTREAM.md"])))
    if actual_tree != lock["vendor"]["treeSha256"]:
        raise SuiteError(f"vendor tree digest mismatch: expected {lock['vendor']['treeSha256']}, got {actual_tree}")
    catalog_path = root / lock["catalogue"]["path"]
    if sha256(catalog_path) != lock["catalogue"]["sha256"]:
        raise SuiteError("catalogue digest does not match suite.lock.json")
    entries, counts = catalogue(catalog_path)
    if len(entries) != lock["catalogue"]["entryCount"] or counts != lock["catalogue"]["automationCounts"]:
        raise SuiteError(f"catalogue counts mismatch: {len(entries)} entries, {counts}")
    readme = (vendor / "README.md").read_text(encoding="utf-8")
    upstream = (vendor / "UPSTREAM.md").read_text(encoding="utf-8")
    suite = lock["suite"]
    for expected in (f"**Suite version:** {suite['version']}",
                     f"**Target profile:** EMGP {suite['emgpProfileVersion']}",
                     f"**MCP baseline:** `{suite['mcpProtocolRevision']}`"):
        if expected not in readme:
            raise SuiteError(f"suite README is missing pinned metadata: {expected}")
    tree_match = re.search(r"## Tree digest\s+```\s*([0-9a-f]{64})\s*```", upstream)
    if not tree_match or tree_match.group(1) != actual_tree:
        raise SuiteError("UPSTREAM.md tree digest does not match the computed vendor tree")
    source = lock.get("source", {})
    bootstrap = source.get("bootstrapArchive", {})
    if source.get("repositoryStatus") == "pending-initial-publication":
        if f"| Zip SHA-256 | `{bootstrap.get('sha256')}` |" not in upstream:
            raise SuiteError("UPSTREAM.md bootstrap archive digest disagrees with suite.lock.json")
    if source.get("repositoryStatus") == "published":
        if f"| Source repository | {source['repository']} |" not in upstream:
            raise SuiteError("UPSTREAM.md source repository disagrees with suite.lock.json")
    return {"suiteVersion": suite["version"], "profileVersion": suite["emgpProfileVersion"],
            "mcpProtocolRevision": suite["mcpProtocolRevision"], "treeSha256": actual_tree,
            "catalogueEntries": len(entries), "automationCounts": counts}


def download(url: str, destination: Path) -> None:
    request = urllib.request.Request(url, headers={"User-Agent": "emgp-suite-vendor/1"})
    with urllib.request.urlopen(request, timeout=30) as response, destination.open("wb") as out:
        total = 0
        while chunk := response.read(1024 * 1024):
            total += len(chunk)
            if total > MAX_DOWNLOAD:
                raise SuiteError(f"download exceeds size limit: {url}")
            out.write(chunk)


def safe_extract(archive: Path, destination: Path) -> None:
    total, seen = 0, set()
    destination.mkdir(parents=True)
    try:
        with tarfile.open(archive, "r:gz") as tar:
            members = tar.getmembers()
            if not members:
                raise SuiteError("empty source archive")
            for member in members:
                path = PurePosixPath(member.name)
                if not member.name or path.is_absolute() or ".." in path.parts:
                    raise SuiteError(f"unsafe archive path: {member.name!r}")
                if member.name in seen:
                    raise SuiteError(f"duplicate archive path: {member.name!r}")
                seen.add(member.name)
                if not (member.isdir() or member.isfile()):
                    raise SuiteError(f"links and special files are not allowed: {member.name!r}")
                if member.isfile():
                    if member.size < 0 or member.size > MAX_FILE:
                        raise SuiteError(f"archive member too large: {member.name!r}")
                    total += member.size
                    if total > MAX_EXTRACTED:
                        raise SuiteError("archive extracted size exceeds limit")
            for member in members:
                target = destination.joinpath(*PurePosixPath(member.name).parts)
                if destination.resolve() not in target.resolve().parents and target.resolve() != destination.resolve():
                    raise SuiteError(f"archive path escapes extraction root: {member.name!r}")
                if member.isdir():
                    target.mkdir(parents=True, exist_ok=True)
                else:
                    target.parent.mkdir(parents=True, exist_ok=True)
                    source = tar.extractfile(member)
                    if source is None:
                        raise SuiteError(f"cannot read archive member: {member.name!r}")
                    with source, target.open("xb") as out:
                        shutil.copyfileobj(source, out)
                    target.chmod(0o755 if member.mode & 0o111 else 0o644)
    except (tarfile.TarError, OSError) as exc:
        raise SuiteError(f"cannot extract source archive: {exc}") from exc


def vendor(tag: str, repo: str, dry_run: bool) -> dict:
    if not TAG_RE.fullmatch(tag):
        raise SuiteError("tag must be an immutable semver tag such as v0.4.0")
    if not re.fullmatch(r"[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+", repo):
        raise SuiteError("repository must be owner/name")
    asset = f"emgp-conformance-{tag}.tar.gz"
    base = f"https://github.com/{repo}/releases/download/{tag}"
    with tempfile.TemporaryDirectory(prefix="emgp-suite-", dir=ROOT / "third_party") as tmp:
        tmp = Path(tmp)
        archive, manifest_file, sums_file = tmp / asset, tmp / "suite-manifest.json", tmp / "SHA256SUMS"
        download(f"{base}/{asset}", archive)
        download(f"{base}/suite-manifest.json", manifest_file)
        download(f"{base}/SHA256SUMS", sums_file)
        sums = {}
        for line in sums_file.read_text(encoding="utf-8").splitlines():
            match = re.fullmatch(r"([0-9a-f]{64})  ([A-Za-z0-9._-]+)", line.strip())
            if match:
                sums[match.group(2)] = match.group(1)
        for name, path in ((asset, archive), ("suite-manifest.json", manifest_file)):
            if sums.get(name) != sha256(path):
                raise SuiteError(f"SHA256SUMS mismatch or missing entry for {name}")
        manifest = json.loads(manifest_file.read_text(encoding="utf-8"))
        archive_hash = sha256(archive)
        if manifest.get("schemaVersion") != 1:
            raise SuiteError("unsupported suite manifest schema; expected schemaVersion 1")
        required = ("suiteVersion", "emgpProfileVersion", "mcpProtocolRevision", "sourceCommit",
                    "sourceTag", "license", "archiveFile", "archiveSha256", "treeSha256", "testCatalogueSha256")
        if manifest.get("schemaVersion") != 1 or any(not isinstance(manifest.get(k), str) or not manifest[k] for k in required):
            raise SuiteError("suite-manifest.json is missing required schema-v1 fields")
        if manifest["sourceTag"] != tag or f"v{manifest['suiteVersion']}" != tag:
            raise SuiteError("manifest suite version/tag mismatch")
        if manifest["archiveFile"] != asset or manifest["archiveSha256"] != archive_hash:
            raise SuiteError("manifest archive name/digest mismatch")
        if manifest["license"].upper() != "MIT":
            raise SuiteError("suite licence is not MIT")
        for key in ("treeSha256", "testCatalogueSha256"):
            if not HEX64.fullmatch(manifest[key]):
                raise SuiteError(f"manifest {key} must be a lowercase SHA-256 digest")
        if not re.fullmatch(r"[0-9a-f]{40}", manifest["sourceCommit"]):
            raise SuiteError("manifest sourceCommit must be a full Git commit SHA")
        stage = tmp / "source"
        safe_extract(archive, stage)
        if (stage / "UPSTREAM.md").exists():
            raise SuiteError("source archive must not contain gateway-specific UPSTREAM.md")
        for required_file in ("README.md", "LICENSE", "go.mod", "test-catalog.json", "cmd/emgp-conformance/main.go"):
            if not (stage / required_file).is_file():
                raise SuiteError(f"source archive is missing {required_file}")
        tree = tree_sha256(stage)
        if tree != manifest["treeSha256"] or sha256(stage / "test-catalog.json") != manifest["testCatalogueSha256"]:
            raise SuiteError("source tree or catalogue digest does not match release manifest")
        entries, counts = catalogue(stage / "test-catalog.json")
        readme = (stage / "README.md").read_text(encoding="utf-8")
        for expected in (f"**Suite version:** {manifest['suiteVersion']}",
                         f"**Target profile:** EMGP {manifest['emgpProfileVersion']}",
                         f"**MCP baseline:** `{manifest['mcpProtocolRevision']}`"):
            if expected not in readme:
                raise SuiteError(f"README and manifest disagree: {expected}")
        for command in (("go", "test", "-race", "-count=1", "./..."), ("go", "vet", "./...")):
            subprocess.run(command, cwd=stage, check=True)
        extensions = manifest.get("extensionSpecifications")
        if not isinstance(extensions, list):
            raise SuiteError("extensionSpecifications must be an array")
        for item in extensions:
            if not isinstance(item, dict) or any(not isinstance(item.get(k), str) or not item[k] for k in ("id", "revision", "maturity", "source")):
                raise SuiteError("each extension specification needs id, revision, maturity and source")
        if dry_run:
            return {"tag": tag, "archiveSha256": archive_hash, "treeSha256": tree,
                    "catalogueEntries": len(entries), "automationCounts": counts, "dryRun": True}
        lock = json.loads(LOCK.read_text(encoding="utf-8"))
        lock["suite"] = {"name": "EMGP Conformance Suite", "version": manifest["suiteVersion"],
                         "emgpProfileVersion": manifest["emgpProfileVersion"],
                         "mcpProtocolRevision": manifest["mcpProtocolRevision"]}
        lock["source"].update({"repository": f"https://github.com/{repo}", "repositoryStatus": "published",
                               "releaseTag": tag, "sourceCommit": manifest["sourceCommit"]})
        lock["vendor"] = {"path": "third_party/emgp-conformance", "treeSha256": tree,
                          "treeHashExcludes": ["UPSTREAM.md"]}
        lock["catalogue"] = {"path": "third_party/emgp-conformance/test-catalog.json",
                             "sha256": manifest["testCatalogueSha256"], "entryCount": len(entries),
                             "automationCounts": counts}
        (stage / "UPSTREAM.md").write_text(
            f"# Upstream record: EMGP conformance suite\n\n"
            f"| Item | Value |\n|---|---|\n| Version | {manifest['suiteVersion']} (EMGP profile {manifest['emgpProfileVersion']}, MCP `{manifest['mcpProtocolRevision']}`) |\n"
            f"| Source repository | https://github.com/{repo} |\n| Source tag | `{tag}` |\n| Source commit | `{manifest['sourceCommit']}` |\n"
            f"| Archive | `{asset}` |\n| Archive SHA-256 | `{archive_hash}` |\n| Licence | MIT |\n\n"
            f"## Tree digest\n\n```\n{tree}\n```\n\n"
            "Computed over all source files except this gateway-specific record.\n", encoding="utf-8")
        vendor_dir = ROOT / "third_party/emgp-conformance"
        backup = ROOT / "third_party/.emgp-conformance.backup"
        lock_backup = LOCK.read_bytes()
        if backup.exists():
            shutil.rmtree(backup)
        os.replace(vendor_dir, backup)
        try:
            os.replace(stage, vendor_dir)
            temporary_lock = LOCK.with_suffix(".json.tmp")
            temporary_lock.write_text(json.dumps(lock, indent=2) + "\n", encoding="utf-8")
            os.replace(temporary_lock, LOCK)
            shutil.rmtree(backup)
        except Exception:
            if vendor_dir.exists():
                shutil.rmtree(vendor_dir)
            os.replace(backup, vendor_dir)
            LOCK.write_bytes(lock_backup)
            raise
        return {"tag": tag, "archiveSha256": archive_hash, "treeSha256": tree,
                "catalogueEntries": len(entries), "automationCounts": counts, "dryRun": False}


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("verify", help="verify lock, README, catalogue and vendored tree")
    refresh = commands.add_parser("vendor", help="vendor a pinned GitHub release")
    refresh.add_argument("--tag", required=True)
    refresh.add_argument("--repository", default=DEFAULT_REPO)
    refresh.add_argument("--dry-run", action="store_true")
    args = parser.parse_args()
    try:
        result = verify_local() if args.command == "verify" else vendor(args.tag, args.repository, args.dry_run)
        print(json.dumps({"ok": True, **result}, indent=2))
        return 0
    except (SuiteError, OSError, ValueError, subprocess.CalledProcessError) as exc:
        print(f"suite-vendor: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
