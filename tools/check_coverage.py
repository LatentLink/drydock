#!/usr/bin/env python3
"""Check total Go statement coverage from a `go test -coverprofile` file."""

from __future__ import annotations

import sys
from pathlib import Path

DEFAULT_THRESHOLD = 75.0


def total_coverage(profile: Path) -> tuple[float, int]:
    # A `go test -coverpkg=./...` profile can contain the same statement block
    # once per test binary; merge counts by block before totaling.
    blocks: dict[str, tuple[int, int]] = {}
    for line in profile.read_text(encoding="utf-8").splitlines():
        line = line.strip()
        if not line or line.startswith("mode:"):
            continue
        parts = line.split()
        if len(parts) < 3:
            continue
        block = parts[0]
        statements = int(parts[-2])
        count = int(parts[-1])
        previous = blocks.get(block)
        if previous is None:
            blocks[block] = (statements, count)
        else:
            blocks[block] = (previous[0], max(previous[1], count))
    total = sum(statements for statements, _ in blocks.values())
    if total == 0:
        return 0.0, 0
    covered = sum(statements for statements, count in blocks.values() if count > 0)
    return 100.0 * covered / total, total


def main() -> int:
    args = [arg for arg in sys.argv[1:] if arg != "--allow-empty"]
    if not args:
        print("usage: check_coverage.py <coverage.out> [threshold] [--allow-empty]", file=sys.stderr)
        return 2
    profile = Path(args[0])
    threshold = float(args[1]) if len(args) > 1 else DEFAULT_THRESHOLD
    try:
        coverage, total = total_coverage(profile)
    except (OSError, ValueError) as err:
        print(f"coverage check failed: {err}", file=sys.stderr)
        return 1
    if total == 0:
        if "--allow-empty" in sys.argv[1:]:
            print(f"Total coverage: no Go statements found (threshold {threshold:.1f}%; explicitly allowed)")
            return 0
        print("coverage check failed: no Go statements found (pass --allow-empty to allow an empty profile)", file=sys.stderr)
        return 1
    print(f"Total coverage: {coverage:.1f}% (threshold {threshold:.1f}%)")
    if coverage < threshold:
        print("Coverage threshold FAILED", file=sys.stderr)
        return 1
    print("Coverage threshold OK")
    return 0


if __name__ == "__main__":
    sys.exit(main())
