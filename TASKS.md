# Drydock Tasks

<!-- policy: Read AGENTS.md, ROADMAP.md, docs/Home.md, docs/requirements/requirements.md, and docs/planning/open-questions.md before starting work.
     policy: Enforce AGENTS.md architecture rules and `task check`; use installed Go skills (use-modern-go, go) for Go work.
     policy: Do not tick checkboxes; claim with (@agent), remove the whole task block on completion, and record verification evidence in docs/planning/evidence.md.
     policy: Do not emit engine.ModelDescriptor; no runtime network/downloads; no fine-tuning/adaptation; offline fixtures by default. -->

## P1

### `dd-model-spec-schema`

- **ID:** `dd-model-spec-schema`
- **Tags:** drydock, phase-0, spec, vertical-slice
- **Milestone:** D0
- **Details:** Define `model_spec/` types, validation, and versioning for `drydock-model/v1` (source/version/hash/format/variant/tokenizer/template/license/provenance/artifacts/resolved path), with golden/fixture tests. Do not create or own `engine.ModelDescriptor`; document the Convoy/adapter mapping boundary for llama.cpp `subprocess`/`http_external`.
- **Files:** `model_spec/`, fixtures, docs/planning/open-questions.md as needed
- **Acceptance:** Valid/invalid spec fixtures pass; unknown/invalid fields fail closed; schema_version `drydock-model/v1` required; no descriptor duplication; tests offline.
- **Verification:** `task check`, `task test:race`, `task cover`; evidence recorded.
- **Blocked by:** —
- **Blocked:** —

### `dd-source-pin-parser`

- **ID:** `dd-source-pin-parser`
- **Tags:** drydock, phase-1, resolver, hf, vertical-slice
- **Milestone:** D1
- **Details:** Implement `registry/` and `hf/` source parsing for `hf://<org>/<repo>@<pinned-revision>` and local-mirror sources; reject floating `main`; resolve local fixtures offline; define cache metadata/quota/resume hooks and Keyring/reference token handling without logging secrets.
- **Files:** `registry/`, `hf/`, fixtures
- **Acceptance:** Pinned/local-mirror/valid/invalid source tests; no runtime network path; tokens never logged; offline fixtures.
- **Verification:** `task check`, `task test:race`, `task cover`; evidence recorded.
- **Blocked by:** —

### `dd-verify-fixture-baseline`

- **ID:** `dd-verify-fixture-baseline`
- **Tags:** drydock, phase-1, verify, cache, security
- **Milestone:** D1
- **Details:** Implement `verify/` + minimal `cache/` fixture support for `model.safetensors.index.json`/per-shard hash/size checks, partial/corrupt cache fail-closed behavior, and license/provenance metadata extraction; add token-redaction negative tests.
- **Files:** `verify/`, `cache/`, fixtures
- **Acceptance:** Valid/missing/corrupt/shard-mismatch fixtures fail/pass as specified; secret/token redaction tests pass; no runtime download path.
- **Verification:** `task check`, `task test:race`, `task cover`; evidence recorded.
- **Blocked by:** `dd-source-pin-parser` for source fixture integration where needed; fixture-only tests may start immediately.
