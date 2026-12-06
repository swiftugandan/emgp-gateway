#!/usr/bin/env python3
"""Fail if coverage is below the F0 floors.

Overall statements must be >= 85%. Security-critical packages must be >= 90%.
cmd/ and tools/ are CLI entrypoints; they are included in overall but not in
the security floor.
"""
from __future__ import annotations

import subprocess
import sys
from collections import defaultdict

OVERALL_MIN = 85.0
SECURITY_MIN = 90.0
SECURITY_PREFIXES = (
    "github.com/swiftugandan/emgp-gateway/internal/config",
    "github.com/swiftugandan/emgp-gateway/internal/proxy",
    "github.com/swiftugandan/emgp-gateway/internal/identity",
    "github.com/swiftugandan/emgp-gateway/internal/gwerr",
    "github.com/swiftugandan/emgp-gateway/internal/mcp",
    "github.com/swiftugandan/emgp-gateway/internal/pipeline",
)


def parse(path: str) -> list[tuple[str, int, int]]:
    out = subprocess.check_output(["go", "tool", "cover", f"-func={path}"], text=True)
    rows: list[tuple[str, int, int]] = []
    for line in out.splitlines():
        # file:line: name pct%
        if not line.strip() or line.startswith("total:"):
            continue
        parts = line.rsplit(None, 1)
        if len(parts) != 2 or not parts[1].endswith("%"):
            continue
        loc, name_unused = parts[0], None  # noqa: F841
        file = loc.split(":")[0]
        pct = float(parts[1][:-1])
        # We only have percents here; overall uses the total line.
        rows.append((file, 0, 0))
        _ = pct
    total = None
    for line in out.splitlines():
        if line.startswith("total:"):
            total = float(line.rsplit(None, 1)[1][:-1])
    return rows, total, out


def package_percents(cover_out: str) -> dict[str, float]:
    """Parse a coverprofile, merging duplicate blocks from -coverpkg=./...

    `go test ./... -coverpkg=./...` writes the same block once per test
    package. Keep the maximum count per location so denominators stay real.
    """
    blocks: dict[str, tuple[int, int]] = {}
    with open(cover_out, encoding="utf-8") as f:
        header = f.readline()
        if not header.startswith("mode:"):
            raise SystemExit(f"bad cover profile: {header!r}")
        for line in f:
            loc, numstmt, count = line.rsplit(None, 2)
            n = int(numstmt)
            c = int(count)
            prev = blocks.get(loc)
            if prev is None or c > prev[1]:
                blocks[loc] = (n, c)
    stmts: dict[str, list[int]] = defaultdict(lambda: [0, 0])
    for loc, (n, c) in blocks.items():
        file = loc.split(":")[0]
        pkg = file.rsplit("/", 1)[0]
        stmts[pkg][0] += n
        if c > 0:
            stmts[pkg][1] += n
    pcts = {}
    for pkg, (n, covered) in stmts.items():
        pcts[pkg] = 0.0 if n == 0 else 100.0 * covered / n
    return pcts, stmts


def main() -> int:
    if len(sys.argv) != 2:
        print("usage: check-coverage.py coverage.out", file=sys.stderr)
        return 2
    path = sys.argv[1]
    _, total, raw = parse(path)
    print(raw)
    if total is None:
        print("check-coverage: no total line", file=sys.stderr)
        return 1
    failed = False
    if total + 1e-9 < OVERALL_MIN:
        print(f"check-coverage: overall {total:.1f}% < {OVERALL_MIN}%", file=sys.stderr)
        failed = True
    else:
        print(f"check-coverage: overall {total:.1f}% >= {OVERALL_MIN}%")

    pcts, stmts = package_percents(path)
    for pkg, (n, covered) in sorted(stmts.items()):
        print(f"  {pkg}: {100.0 * covered / n if n else 0:.1f}% ({covered}/{n})")

    # Roll up security prefixes (including subpackages).
    for prefix in SECURITY_PREFIXES:
        n = c = 0
        for pkg, (num, covered) in stmts.items():
            if pkg == prefix or pkg.startswith(prefix + "/"):
                n += num
                c += covered
        if n == 0:
            print(f"check-coverage: no statements for {prefix}", file=sys.stderr)
            failed = True
            continue
        pct = 100.0 * c / n
        if pct + 1e-9 < SECURITY_MIN:
            print(f"check-coverage: {prefix} {pct:.1f}% < {SECURITY_MIN}%", file=sys.stderr)
            failed = True
        else:
            print(f"check-coverage: {prefix} {pct:.1f}% >= {SECURITY_MIN}%")
    return 1 if failed else 0


if __name__ == "__main__":
    raise SystemExit(main())
