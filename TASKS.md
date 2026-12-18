# Drydock Tasks

<!-- policy: Read AGENTS.md, ROADMAP.md, docs/Home.md, docs/requirements/requirements.md, and docs/planning/open-questions.md before starting work.
     policy: Enforce AGENTS.md architecture rules and `task check`; use installed Go skills (use-modern-go, go) for Go work.
     policy: Do not tick checkboxes; claim with (@agent), remove the whole task block on completion, and record verification evidence in docs/planning/evidence.md.
     policy: Do not emit engine.ModelDescriptor; no runtime network/downloads; no fine-tuning/adaptation; offline fixtures by default; core is stdlib-only. Fixtures stay under <pkg>/testdata/ or in-package _test.go; new package roots require coreRoots/depguard smoke updates. -->

## P1

### `dd-source-pin-parser`

- **ID:** `dd-source-pin-parser`
- **Tags:** drydock, phase-1, resolver, hf, cache, vertical-slice
- **Milestone:** D1
- **Details:** Implement the source-agnostic `registry/` port (canonical locator, resolved immutable pin/file manifest, open/download stream with optional offset, typed source errors) and explicit composition wiring (no global adapter registry); core packages never import `adapters/` or source/vendor SDKs. Implement `adapters/source/hf/` for `hf://<org>/<repo>@<pinned-revision>` with configurable Hub-compatible endpoint for internal/mirror HF registries, rejecting floating/unversioned `main` and resolving pinned tags/short SHAs to immutable commits; implement `adapters/source/local/` for offline directory/mirror imports with declared content-digest checks. Source adapters use stdlib + `registry/` only; core owns cache/verify/spec policy and content verification. Own the `cache/` layout, content-addressed keying, quota/resume hooks, and Keyring/secret-ref credential handling without logging secrets. Add a fake non-HF source adapter fixture proving proprietary/custom registries extend the adapter set without core or `drydock-model/v1` changes.
- **Files:** `registry/`, `adapters/source/hf/`, `adapters/source/local/`, `cache/`, `<pkg>/testdata/`, docs/arch rules as needed
- **Acceptance:** Pinned HF/local-mirror/HF-compatible-endpoint/fake-source tests; invalid/floating/unknown-scheme/auth-failure tests; no runtime network path; tokens never logged; offline fixtures; cache layout deterministic; core has no adapter/vendor imports; source adapters classified by archtest/depguard with `registry`-only imports (no cache/verify/model_spec/vendor imports); no top-level `hf` package; no new package root without updating rules.
- **Verification:** `task check`, `task test:race`, `task cover`; evidence recorded.
- **Blocked by:** —

### `dd-verify-fixture-baseline`

- **ID:** `dd-verify-fixture-baseline`
- **Tags:** drydock, phase-1, verify, security
- **Milestone:** D1
- **Details:** Implement `verify/` for `model.safetensors.index.json`/per-shard hash/size checks, partial/corrupt cache fail-closed behavior, and license/provenance metadata extraction; consume the cache fixture layout owned by `dd-source-pin-parser` (do not duplicate cache layout ownership); add token-redaction negative tests. This partially satisfies license/provenance (DD-REQ-003/007); tokenizer/chat-template extraction remains D2.
- **Files:** `verify/`, `<pkg>/testdata/` fixtures
- **Acceptance:** Valid/missing/corrupt/shard-mismatch fixtures fail/pass as specified; secret/token redaction tests pass; no runtime download path; no new package root.
- **Verification:** `task check`, `task test:race`, `task cover`; evidence recorded.
- **Blocked by:** `dd-source-pin-parser` (cache fixture layout).
