import hashlib
import io
import json
import sys
import tarfile
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from suite_vendor import SuiteError, catalogue, safe_extract, tree_sha256, verify_local


class DigestTests(unittest.TestCase):
    def test_tree_hash_matches_documented_sha256sum_pipeline(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            (root / "a file.txt").write_text("alpha\n")
            (root / "nested").mkdir()
            (root / "nested" / "b.txt").write_text("beta\n")
            (root / "UPSTREAM.md").write_text("excluded\n")
            lines = []
            for path in sorted((root / "a file.txt", root / "nested" / "b.txt"), key=lambda p: f"./{p.relative_to(root).as_posix()}".encode()):
                lines.append(f"{hashlib.sha256(path.read_bytes()).hexdigest()}  ./{path.relative_to(root).as_posix()}\n")
            self.assertEqual(tree_sha256(root, ("UPSTREAM.md",)), hashlib.sha256("".join(lines).encode()).hexdigest())


class CatalogueTests(unittest.TestCase):
    def test_duplicate_ids_are_rejected(self):
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp) / "catalogue.json"
            path.write_text(json.dumps([{"id": "CORE-01", "automation": "automated"}, {"id": "CORE-01", "automation": "planned"}]))
            with self.assertRaisesRegex(SuiteError, "duplicate test ID"):
                catalogue(path)

    def test_unknown_status_is_rejected(self):
        with tempfile.TemporaryDirectory() as temp:
            path = Path(temp) / "catalogue.json"
            path.write_text(json.dumps([{"id": "CORE-01", "automation": "skip"}]))
            with self.assertRaisesRegex(SuiteError, "invalid automation status"):
                catalogue(path)


class SafeExtractionTests(unittest.TestCase):
    def archive(self, root: Path, name: str, kind: str = "file") -> Path:
        path = root / "fixture.tar.gz"
        with tarfile.open(path, "w:gz") as tar:
            info = tarfile.TarInfo(name)
            if kind == "symlink":
                info.type = tarfile.SYMTYPE
                info.linkname = "../../outside"
                tar.addfile(info)
            else:
                payload = b"ok\n"
                info.size = len(payload)
                tar.addfile(info, io.BytesIO(payload))
        return path

    def test_regular_file_extracts(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            safe_extract(self.archive(root, "cmd/main.go"), root / "out")
            self.assertEqual((root / "out/cmd/main.go").read_text(), "ok\n")

    def test_parent_traversal_rejected(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            with self.assertRaisesRegex(SuiteError, "unsafe archive path"):
                safe_extract(self.archive(root, "../escape"), root / "out")

    def test_absolute_path_rejected(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            with self.assertRaisesRegex(SuiteError, "unsafe archive path"):
                safe_extract(self.archive(root, "/tmp/escape"), root / "out")

    def test_symlink_rejected(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            with self.assertRaisesRegex(SuiteError, "links and special files"):
                safe_extract(self.archive(root, "escape", "symlink"), root / "out")


class LockVerificationTests(unittest.TestCase):
    def test_lock_and_vendor_record_must_agree(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            vendor = root / "third_party/emgp-conformance"
            vendor.mkdir(parents=True)
            catalog = [{"id": "CORE-01", "automation": "automated", "title": "Protocol"}]
            catalog_bytes = json.dumps(catalog).encode()
            (vendor / "test-catalog.json").write_bytes(catalog_bytes)
            (vendor / "README.md").write_text("**Suite version:** 0.3.0\n**Target profile:** EMGP 0.3.0\n**MCP baseline:** `2026-07-28`\n")
            digest = tree_sha256(vendor)
            archive_sha = "a" * 64
            (vendor / "UPSTREAM.md").write_text(f"| Zip SHA-256 | `{archive_sha}` |\n\n## Tree digest\n\n```\n{digest}\n```\n")
            lock = {
                "suite": {"version": "0.3.0", "emgpProfileVersion": "0.3.0", "mcpProtocolRevision": "2026-07-28"},
                "source": {"repositoryStatus": "pending-initial-publication", "bootstrapArchive": {"sha256": archive_sha}},
                "vendor": {"path": "third_party/emgp-conformance", "treeSha256": digest, "treeHashExcludes": ["UPSTREAM.md"]},
                "catalogue": {"path": "third_party/emgp-conformance/test-catalog.json", "sha256": hashlib.sha256(catalog_bytes).hexdigest(), "entryCount": 1, "automationCounts": {"automated": 1, "conditional": 0, "planned": 0}}
            }
            (root / "conformance").mkdir()
            (root / "conformance/suite.lock.json").write_text(json.dumps(lock))
            result = verify_local(root)
            self.assertEqual(result["catalogueEntries"], 1)


if __name__ == "__main__":
    unittest.main()
