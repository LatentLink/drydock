# Drydock Tasks

<!-- policy: Read AGENTS.md, ROADMAP.md, docs/Home.md, docs/requirements/requirements.md, and docs/planning/open-questions.md before starting work.
     policy: Enforce AGENTS.md architecture rules and `task check`; use installed Go skills (use-modern-go, go) for Go work.
     policy: Do not tick checkboxes; claim with (@agent), remove the whole task block on completion, and record verification evidence in docs/planning/evidence.md.
     policy: Do not emit engine.ModelDescriptor; no runtime network/downloads; no fine-tuning/adaptation; offline fixtures by default; core is stdlib-only. Fixtures stay under <pkg>/testdata/ or in-package _test.go; new package roots require coreRoots/depguard smoke updates. -->

## P1

### `dd-p1-perf-fuzz-hardening`

- **ID:** `dd-p1-perf-fuzz-hardening`
- **Tags:** drydock, audit-followup, performance, fuzz, modern-go
- **Milestone:** Post-audit P1 hardening (non-PASO)
- **Details:** Add fuzz tests for spec/cache/bundle/verify decoders and recovery, benchmarks/alloc smoke for verify/cache/bundle, modernize remaining `errors.As`/sort patterns where safe, and ensure streaming bounded-memory behavior; preserve unsigned-spec caveat/no network downloads.
- **Files:** model_spec/, cache/, bundle/, verify/, Taskfile.yml
- **Acceptance:** Fuzz/benchmarks present with no races; evidence recorded.
- **Verification:** task check, task test:race, task cover, task vuln; evidence recorded.
- **Blocked by:** —

## Queue

Active: `dd-p1-perf-fuzz-hardening` above. D0–D3, D4 delivered items (standalone credentials/private-source fetch + static HTTPS URL adapter), and the 2026-12-19 non-PASO audit remediation (streaming artifact/cache/bundle/verify, HTTP header/idle-read timeouts, cache locking/fsync/incremental quota, pinned GGUF conversion CLI, metadata/tokenizer/chat-template digest pinning, HF HTTPS/40-hex commits, unsigned caveat) are complete. Remaining D4 backlog is deferred pending prioritization and tracked by DD-REQ-014–020: supply-chain signatures/gated mirrors/DTN automation, release-binary install/user PATH, SSH-key/SSH-agent private-platform auth, proprietary adapter packaging, Keel/Mandate hooks, direct-safetensors/VLM research, scale/disk stress.
