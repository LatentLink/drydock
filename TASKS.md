# Drydock Tasks

<!-- policy: Read AGENTS.md, ROADMAP.md, docs/Home.md, docs/requirements/requirements.md, and docs/planning/open-questions.md before starting work.
     policy: Enforce AGENTS.md architecture rules and `task check`; use installed Go skills (use-modern-go, go) for Go work.
     policy: Do not tick checkboxes; claim with (@agent), remove the whole task block on completion, and record verification evidence in docs/planning/evidence.md.
     policy: Do not emit engine.ModelDescriptor; no runtime network/downloads; no fine-tuning/adaptation; offline fixtures by default; core is stdlib-only. Fixtures stay under <pkg>/testdata/ or in-package _test.go; new package roots require coreRoots/depguard smoke updates. -->

## P1

### `dd-convoy-e2e-integration`

- **ID:** `dd-convoy-e2e-integration`
- **Tags:** drydock, phase-3, d3, integration, bundles, retention
- **Milestone:** D3
- **Details:** Finish D3 exit gate: add an offline cross-repo fixture/evidence path proving a Drydock-emitted `drydock-model/v1` spec (with matching artifact) validates through Convoy's manifest/offline adapter validation path; add deterministic bundle retention/rollback cleanup behavior over cache/bundles and document any remaining D3 gaps. Do not emit Quay descriptors or duplicate Convoy manifest schema.
- **Files:** `cmd/drydock/`, `bundle/`, `cache/`, docs/planning/evidence.md, Convoy fixture path as coordinated
- **Acceptance:** Offline Drydock emit → Convoy validate fixture/test evidence; deterministic bundle retention/rollback tests; no descriptor duplication; task check/cover; evidence recorded.
- **Verification:** `task check`, `task test:race`, `task cover`; cross-repo fixture evidence.
- **Blocked by:** —

## Queue

D0–D2 and D3 emission/CLI/bundle tasks are complete; `dd-convoy-e2e-integration` above is active next.
