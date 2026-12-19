# Drydock Tasks

<!-- policy: Read AGENTS.md, ROADMAP.md, docs/Home.md, docs/requirements/requirements.md, and docs/planning/open-questions.md before starting work.
     policy: Enforce AGENTS.md architecture rules and `task check`; use installed Go skills (use-modern-go, go) for Go work.
     policy: Do not tick checkboxes; claim with (@agent), remove the whole task block on completion, and record verification evidence in docs/planning/evidence.md.
     policy: Do not emit engine.ModelDescriptor; no runtime network/downloads; no fine-tuning/adaptation; offline fixtures by default; core is stdlib-only. Fixtures stay under <pkg>/testdata/ or in-package _test.go; new package roots require coreRoots/depguard smoke updates. -->

## P1 — 2026-12-19 audit remediation (non-PASO)

### `dd-audit-streaming-download-cache`

- **ID:** `dd-audit-streaming-download-cache`
- **Tags:** drydock, audit, memory, streaming, cache, non-paso
- **Milestone:** Audit remediation (before remaining D4 work)
- **Details:** Stream multi-GB artifacts in cache PutObject/bundle Create+Verify/verify CLI (no os.ReadFile/io.ReadAll whole-object), cap untrusted tar entries, replace whole HTTP response timeout with header/idle-read timeout and ctx-aware copies/offline APIs, make cache temp files unique (`CreateTemp`), add fsync before rename, per-digest locking, incremental quota accounting, and bounded parallel verify/hash benchmarks.
- **Files:** `cache/`, `bundle/`, `verify/`, `cmd/drydock/`, `<pkg>/testdata/`, docs
- **Acceptance:** Large synthetic streaming tests bounded memory; timeout/tar-cap negatives; race concurrent cache downloads unique temp/no corrupt; quota accounting tests; parallel verify deterministic benchmark; evidence recorded.
- **Verification:** `task check`, `task test:race`, `task cover`; evidence recorded.
- **Blocked by:** —

### `dd-audit-conversion-supply-chain`

- **ID:** `dd-audit-conversion-supply-chain`
- **Tags:** drydock, audit, conversion, supply-chain, security, non-paso
- **Milestone:** Audit remediation (before remaining D4 work)
- **Details:** Wire `convert.PrepareGGUF` through `cmd/drydock` with explicit toolchain availability, digest/version pinning of conversion/quantize tools, safe argument/env handling and cleanup of intermediates; require metadata/tokenizer/chat-template digests in spec/bundle; require HTTPS or explicit insecure opt-in and immutable 40-hex HF commit IDs; document unsigned spec/bundle non-claim and Convoy caveat.
- **Files:** `convert/`, `emit/`, `adapters/source/hf/`, `cmd/drydock/`, docs
- **Acceptance:** Conversion CLI fixture/mock tests; pinned-tool digest mismatch fail closed; metadata/tokenizer digest/pinning tests; http/immutable-commit negatives; docs caveat; evidence recorded.
- **Verification:** `task check`, `task test:race`, `task cover`; evidence recorded.
- **Blocked by:** —
## Queue

No active tasks — D0–D3 and D4 delivered items (standalone credentials/private-source fetch + static HTTPS URL adapter) are complete. Remaining D4 backlog is deferred pending prioritization and tracked by DD-REQ-014–020: supply-chain signatures/gated mirrors/DTN automation, release-binary install/user PATH, SSH-key/SSH-agent private-platform auth, proprietary adapter packaging, Keel/Mandate hooks, direct-safetensors/VLM research, scale/disk stress.
