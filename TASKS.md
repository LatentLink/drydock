# Drydock Tasks

<!-- policy: Read AGENTS.md, ROADMAP.md, docs/Home.md, docs/requirements/requirements.md, and docs/planning/open-questions.md before starting work.
     policy: Enforce AGENTS.md architecture rules and `task check`; use installed Go skills (use-modern-go, go) for Go work.
     policy: Do not tick checkboxes; claim with (@agent), remove the whole task block on completion, and record verification evidence in docs/planning/evidence.md.
     policy: Do not emit engine.ModelDescriptor; no runtime network/downloads; no fine-tuning/adaptation; offline fixtures by default; core is stdlib-only. Fixtures stay under <pkg>/testdata/ or in-package _test.go; new package roots require coreRoots/depguard smoke updates. -->

## P1

### `dd-model-spec-schema`

- **ID:** `dd-model-spec-schema`
- **Tags:** drydock, phase-0, spec, vertical-slice
- **Milestone:** D0
- **Details:** Define `model_spec/` stdlib-only types, validation, and versioning for `drydock-model/v1` with golden/fixture tests. Canonical fields: `schema_version` required `drydock-model/v1`; `source` required canonical redacted source locator as requested (pinned; no credentials); `model_id` required; `version` required; `format` required; `quantization` optional; `hash` required authoritative sha256 digest of primary artifact; `artifact_path` required primary resolved local path; `artifacts[]` with `id`, `kind`, `platform`, `format`, `quantization`, `digest`, `location`, `size_bytes` (every artifact non-empty digest/location; the primary artifact whose location == `artifact_path` has digest == `hash`; non-primary digests not compared to `hash`); `variant` optional local variant identifier; `provenance.source` resolved canonical source locator, `provenance.version` optional upstream version, `provenance.digest` optional upstream/source digest only (not authoritative artifact digest); tokenizer/chat_template/license/provenance metadata. Convoy cross-artifact source rule: exact canonical string equality between `models[].source` and spec `source` (Drydock emits canonical form; mismatch fails closed; Convoy does not resolve locators). Publish a spec↔Convoy manifest↔adapter descriptor mapping table (no `engine.ModelDescriptor` creation/ownership; Convoy maps `source`/`hash`/`artifact_path`/`artifacts[].digest`/`location` to `models[].source`/`hash`/`model_path` and descriptor `Hash`/`Artifacts[].Location`). Use standard library (`encoding/json` + `DisallowUnknownFields`); no third-party schema libs.
- **Files:** `model_spec/`, `model_spec/testdata/`, docs/architecture/overview.md + docs/usage/quickstart.md mapping as needed
- **Acceptance:** Valid/invalid spec fixtures pass; unknown/invalid fields fail closed; schema_version required; canonical digest/location/provenance semantics tested; no descriptor duplication; tests offline; no new package root.
- **Verification:** `task check`, `task test:race`, `task cover`; evidence recorded.
- **Blocked by:** —
- **Blocked:** —

### `dd-source-pin-parser`

- **ID:** `dd-source-pin-parser`
- **Tags:** drydock, phase-1, resolver, hf, cache, vertical-slice
- **Milestone:** D1
- **Details:** Implement the source-agnostic `registry/` port (canonical locator, resolved immutable pin/file manifest, open/download stream with optional offset, typed source errors) and explicit composition wiring (no global adapter registry); core packages never import `adapters/` or source/vendor SDKs. Implement `adapters/source/hf/` for `hf://<org>/<repo>@<pinned-revision>` with configurable Hub-compatible endpoint for internal/mirror HF registries, rejecting floating/unversioned `main` and resolving pinned tags/short SHAs to immutable commits; implement `adapters/source/local/` for offline directory/mirror imports with declared content-digest checks. Source adapters use stdlib + `registry/` only; core owns cache/verify/spec policy and content verification. Own the `cache/` layout, content-addressed keying, quota/resume hooks, and Keyring/secret-ref credential handling without logging secrets. Add a fake non-HF source adapter fixture proving proprietary/custom registries extend the adapter set without core or `drydock-model/v1` changes.
- **Files:** `registry/`, `adapters/source/hf/`, `adapters/source/local/`, `cache/`, `<pkg>/testdata/`, docs/arch rules as needed
- **Acceptance:** Pinned HF/local-mirror/HF-compatible-endpoint/fake-source tests; invalid/floating/unknown-scheme/auth-failure tests; no runtime network path; tokens never logged; offline fixtures; cache layout deterministic; core has no adapter/vendor imports; source adapters classified by archtest/depguard with `registry`-only imports (no cache/verify/model_spec/vendor imports); no top-level `hf` package; no new package root without updating rules.
- **Verification:** `task check`, `task test:race`, `task cover`; evidence recorded.
- **Blocked by:** `dd-model-spec-schema` (soft, schema/mapping locks fixture records).

### `dd-verify-fixture-baseline`

- **ID:** `dd-verify-fixture-baseline`
- **Tags:** drydock, phase-1, verify, security
- **Milestone:** D1
- **Details:** Implement `verify/` for `model.safetensors.index.json`/per-shard hash/size checks, partial/corrupt cache fail-closed behavior, and license/provenance metadata extraction; consume the cache fixture layout owned by `dd-source-pin-parser` (do not duplicate cache layout ownership); add token-redaction negative tests. This partially satisfies license/provenance (DD-REQ-003/007); tokenizer/chat-template extraction remains D2.
- **Files:** `verify/`, `<pkg>/testdata/` fixtures
- **Acceptance:** Valid/missing/corrupt/shard-mismatch fixtures fail/pass as specified; secret/token redaction tests pass; no runtime download path; no new package root.
- **Verification:** `task check`, `task test:race`, `task cover`; evidence recorded.
- **Blocked by:** `dd-source-pin-parser` (cache fixture layout) and `dd-model-spec-schema`.
