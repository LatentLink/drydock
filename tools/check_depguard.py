#!/usr/bin/env python3
"""Smoke-test this repo's depguard architecture rules against temporary fixtures."""

from __future__ import annotations

import fcntl
import os
import shutil
import signal
import subprocess
import sys
from pathlib import Path

REPO = "drydock"
ROOT = Path(__file__).resolve().parent.parent
LINT = ROOT / ".bin" / "golangci-lint"
LINKPORT_STUB = ROOT / "zz_depguard_linkport_stub"
QUAY_STUB = ROOT / "zz_depguard_quay_stub"
GOWORK = ROOT / "zz_depguard_smoke.work"
OWN_STUB_FILES = [
    ROOT / "registry" / "zz_depguard_registry_tmp.go",
    ROOT / "cache" / "zz_depguard_cache_tmp.go",
]
CREATED_DIRS: set[Path] = set()


def ensure_dir(path: Path) -> None:
    missing: list[Path] = []
    current = path
    while current != ROOT and not current.exists():
        missing.append(current)
        current = current.parent
    path.mkdir(parents=True, exist_ok=True)
    if path != ROOT:
        CREATED_DIRS.add(path)
    CREATED_DIRS.update(missing)


def go_version() -> str:
    for line in (ROOT / "go.mod").read_text(encoding="utf-8").splitlines():
        fields = line.split()
        if len(fields) == 2 and fields[0] == "go":
            return fields[1]
    raise RuntimeError("go.mod has no go directive")


def setup_workspace() -> None:
    version = go_version()
    for stub, module, files in [
        (
            LINKPORT_STUB,
            "github.com/LatentLink/linkport",
            {
                "contract/contract.go": "package contract\n\nconst ZZDepguardSmokeMarker = 1\n",
                "ports/ports.go": "package ports\n\nconst ZZDepguardSmokeMarker = 1\n",
                "endpoint/endpoint.go": "package endpoint\n\nconst ZZDepguardSmokeMarker = 1\n",
            },
        ),
        (
            QUAY_STUB,
            "github.com/LatentLink/quay",
            {
                "runtime/runtime.go": "package runtime\n\nconst ZZDepguardSmokeMarker = 1\n",
                "runtime/session/session.go": "package session\n\nconst ZZDepguardSmokeMarker = 1\n",
                "engine/engine.go": "package engine\n\nconst ZZDepguardSmokeMarker = 1\n",
            },
        ),
    ]:
        stub.mkdir(parents=True, exist_ok=True)
        (stub / "go.mod").write_text(f"module {module}\n\ngo {version}\n", encoding="utf-8")
        for relpath, content in files.items():
            path = stub / relpath
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(content, encoding="utf-8")
    for stub in OWN_STUB_FILES:
        ensure_dir(stub.parent)
        pkg = stub.parent.name
        stub.write_text(f"package {pkg}\n\nconst ZZDepguardSmokeMarker = 1\n", encoding="utf-8")
    GOWORK.write_text(
        f"go {version}\n\nuse (\n\t.\n\t./zz_depguard_linkport_stub\n\t./zz_depguard_quay_stub\n)\n",
        encoding="utf-8",
    )


def cleanup_workspace() -> None:
    GOWORK.unlink(missing_ok=True)
    shutil.rmtree(LINKPORT_STUB, ignore_errors=True)
    shutil.rmtree(QUAY_STUB, ignore_errors=True)
    for stub in OWN_STUB_FILES:
        stub.unlink(missing_ok=True)


def remove_stale_artifacts() -> None:
    for path in sorted(ROOT.rglob("zz_depguard_*"), key=lambda p: len(p.parts), reverse=True):
        if any(part in {".git", ".bin", ".obsidian"} for part in path.parts):
            continue
        if path.is_dir():
            shutil.rmtree(path, ignore_errors=True)
        else:
            path.unlink(missing_ok=True)


def cleanup_fixture_dirs() -> None:
    for path in sorted(CREATED_DIRS, key=lambda p: len(p.parts), reverse=True):
        try:
            path.rmdir()
        except OSError:
            pass


def run_case(relpath: str, content: str, expect_fail: bool) -> bool:
    path = ROOT / relpath
    ensure_dir(path.parent)
    try:
        path.write_text(content, encoding="utf-8")
        pkg = Path(relpath).parent.as_posix()
        env = os.environ.copy()
        env["GOWORK"] = str(GOWORK)
        proc = subprocess.run(
            [str(LINT), "run", "--enable-only=depguard", f"./{pkg}"],
            cwd=ROOT,
            env=env,
            text=True,
            capture_output=True,
        )
        output = proc.stdout + proc.stderr
        ok = (
            proc.returncode != 0
            and "depguard" in output
            and "is not allowed from list" in output
        ) if expect_fail else (proc.returncode == 0)
        if not ok:
            print(f"FAILED smoke case: {relpath} expect_fail={expect_fail}")
            print(output)
        else:
            print(f"ok: {relpath} (expect_fail={expect_fail})")
        return ok
    finally:
        path.unlink(missing_ok=True)


def main() -> int:
    if not LINT.exists():
        print(f"missing {LINT}; run `task tools` first", file=sys.stderr)
        return 1

    def handle_sigterm(signum: int, _frame: object) -> None:
        raise SystemExit(128 + signum)

    signal.signal(signal.SIGTERM, handle_sigterm)
    lock_path = ROOT / ".bin" / ".depguard-smoke.lock"
    with lock_path.open("w", encoding="utf-8") as lock_file:
        fcntl.flock(lock_file, fcntl.LOCK_EX)
        try:
            remove_stale_artifacts()
            setup_workspace()
            cases = [
                (
                    "corefixture/zz_depguard_allow_tmp.go",
                    'package corefixture\n\nimport "fmt"\n\nvar _ = fmt.Sprint\n',
                    False,
                ),
                (
                    "corefixture/zz_depguard_fail_linkport_tmp.go",
                    'package corefixture\n\nimport _ "github.com/LatentLink/linkport/contract"\n',
                    True,
                ),
                (
                    "corefixture/zz_depguard_fail_own_adapters_tmp.go",
                    'package corefixture\n\nimport _ "github.com/LatentLink/drydock/adapters/linkport"\n',
                    True,
                ),
                (
                    "corefixture/zz_depguard_fail_test_tmp.go",
                    'package corefixture\n\nimport _ "github.com/LatentLink/linkport/contract"\n',
                    True,
                ),
                (
                    "adapters/fixture/zz_depguard_allow_tmp.go",
                    'package fixture\n\nimport (\n\t"github.com/LatentLink/linkport/contract"\n\t"github.com/LatentLink/linkport/ports"\n\t"github.com/LatentLink/quay/runtime"\n)\n\nvar _ = contract.ZZDepguardSmokeMarker\nvar _ = ports.ZZDepguardSmokeMarker\nvar _ = runtime.ZZDepguardSmokeMarker\n',
                    False,
                ),
                (
                    "adapters/fixture/zz_depguard_allow_test_tmp.go",
                    'package fixture\n\nimport (\n\t"github.com/LatentLink/linkport/contract"\n\t"github.com/LatentLink/linkport/ports"\n)\n\nvar _ = contract.ZZDepguardSmokeMarker\nvar _ = ports.ZZDepguardSmokeMarker\n',
                    False,
                ),
                (
                    "adapters/fixture/zz_depguard_fail_runtime_sub_tmp.go",
                    'package fixture\n\nimport _ "github.com/LatentLink/quay/runtime/session"\n',
                    True,
                ),
                (
                    "adapters/fixture/zz_depguard_fail_cmd_tmp.go",
                    'package fixture\n\nimport _ "github.com/LatentLink/drydock/cmd/drydock"\n',
                    True,
                ),
                (
                    "adapters/fixture/zz_depguard_fail_endpoint_tmp.go",
                    'package fixture\n\nimport _ "github.com/LatentLink/linkport/endpoint"\n',
                    True,
                ),
                (
                    "adapters/source/fixture/zz_depguard_allow_tmp.go",
                    'package fixture\n\nimport "github.com/LatentLink/drydock/registry"\n\nvar _ = registry.ZZDepguardSmokeMarker\n',
                    False,
                ),
                (
                    "adapters/source/fixture/zz_depguard_fail_runtime_tmp.go",
                    'package fixture\n\nimport _ "github.com/LatentLink/quay/runtime"\n',
                    True,
                ),
                (
                    "adapters/source/fixture/zz_depguard_fail_cache_tmp.go",
                    'package fixture\n\nimport _ "github.com/LatentLink/drydock/cache"\n',
                    True,
                ),
                (
                    "cmd/drydock/zz_depguard_allow_tmp.go",
                    'package main\n\nimport (\n\t"github.com/LatentLink/linkport/endpoint"\n\t"github.com/LatentLink/linkport/ports"\n\t"github.com/LatentLink/quay/runtime"\n)\n\nvar _ = endpoint.ZZDepguardSmokeMarker\nvar _ = ports.ZZDepguardSmokeMarker\nvar _ = runtime.ZZDepguardSmokeMarker\n\nfunc main() {}\n',
                    False,
                ),
                (
                    "zz_depguard_toolsfixture/tools/zz_depguard_fail_tmp.go",
                    'package tools\n\nimport _ "github.com/LatentLink/linkport/contract"\n',
                    True,
                ),
            ]
            results = [run_case(relpath, content, expect) for relpath, content, expect in cases]
            return 0 if all(results) else 1
        finally:
            cleanup_workspace()
            cleanup_fixture_dirs()
            remove_stale_artifacts()


if __name__ == "__main__":
    sys.exit(main())
