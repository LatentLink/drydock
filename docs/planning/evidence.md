---
title: Drydock Verification Evidence
status: active
tags: [drydock, planning, evidence, verification]
---

# Drydock Verification Evidence

Do not claim commands/tests pass until run and recorded.

## 2026-12-18 — Docs vault seed

- Created Obsidian-style docs vault from Quay external seed/component/gap docs + edge-device composition design + frontier corrections.
- Status: docs-first scaffold; no implementation/tests yet. Frontier validation record will be appended after review.

## 2026-12-18 — Frontier audit corrections (docs-only)

- Resolved frontier audit findings: OQ-26 reference, cache-invariant wording, prosumer reuse, package/spec-type alignment (`drydock-model/v1`), exit/token boundary wording, Home wording/planned links, AGENTS, proposed ADR, and validate-only descriptor vs probe-gate integration wording.
- Docs-only check: all 16 Markdown files have frontmatter; relative links/paths resolve; no implementation or tests exist yet.

## 2026-12-18 — Base repo setup (tooling and CI)

- Added `.editorconfig`, `.gitattributes`, `.gitignore`, tailored `SECURITY.md`, root `doc.go`, `AGENTS.md` tooling baseline, `Taskfile.yml` (pinned tools), `.golangci.yml` depguard rules, `tools/archtest` + tests, `tools/check_depguard.py`, docs link/coverage checkers, `.github` workflows (CI, vuln, CodeQL, dependency review, Scorecard), `setup-task` action, and Dependabot.
- Architecture rules: dependency rules keep core roots (`registry`, `hf`, `cache`, `verify`, `convert`, `model_spec`, `bundle`) stdlib/own-module only, adapters limited to public Linkport contract/ports and Quay runtime facade, and `cmd`/`tools` scoped.
- Local verification: task check passed (including 11 depguard smoke cases); task cover 89.5% (threshold 75.0%, tools/archtest only); task vuln clean; task docs:links passed (17 Markdown files + 7 checker tests).
- Status: docs-first scaffold plus base setup; implementation has not started.

## 2026-12-18 — Planning hierarchy, Order-0 alignment, and frontier follow-up fixes

- Added canonical root `ROADMAP.md` (D0–D4) and `TASKS.md`; kept `docs/planning/roadmap.md` as detailed narrative with D0–D4 IDs; planning Home/README link root files.
- Applied frontier audit findings: D0 defines `drydock-model/v1` types/validator/fixtures (no emission) with canonical `hash`/`artifact_path`/`artifacts[].digest`/`location` semantics, `provenance.digest` as optional source metadata, optional `variant`, stdlib-only core (`encoding/json` + `DisallowUnknownFields`), and a spec↔manifest↔descriptor mapping table; D3 handles emission/CLI/bundles.
- Task/blocker hygiene: fixtures under `<pkg>/testdata/` or in-package `_test.go`; new package roots require coreRoots/depguard smoke updates; `dd-source-pin-parser` owns cache layout, `dd-verify-fixture-baseline` consumes it and is blocked by source parser + `dd-model-spec-schema`.
- Updated examples/status: planned v1 wording, Drydock-owned artifact paths instead of Quay tree, drydock archtest comment fix, related repo/planned markers.
- Verification: `task check` passed; `task cover` 89.5% (threshold 75.0%); `task vuln` clean; `task docs:links` passed (19 Markdown files + 7 checker tests).
- Follow-up frontier verification (PASS): resolved remaining low nits (leftover cross-artifact path wording, drydock mapping table primary/non-primary digest semantics, open-question mapping scope). Re-ran `task check` and `task docs:links` (19 files + 7 tests) — passed.
