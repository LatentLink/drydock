---
title: Drydock Roadmap
status: active
tags: [drydock, roadmap, planning]
---

# Drydock Roadmap

Canonical sequence/status/exit gates live in [ROADMAP.md](../../ROADMAP.md); active task queue is [TASKS.md](../../TASKS.md). This document remains the detailed phase narrative.

Status: D0–D3 implemented and verified, including cross-repo emitted-spec validation and bundle retention/rollback; D4 hardening and standalone private-source credentials next. Order-0 O0-02 decided (Drydock owns `drydock-model/v1`; adapter-derived descriptors; fixed models/no fine-tuning). Source port/adapters decided in [ADR-0002](../decisions/ADR-0002-model-source-ports-and-adapters.md).

## Phase 0 — Contracts and scope lock (D0)

- Model-artifact spec ownership decided (O0-02): Drydock owns `drydock-model/v1`; D0 defines types + validator + fixtures (no emission yet); mapping to Convoy node manifest/Quay llama.cpp adapter config remains to finalize per engine adapter.
- Quay OQ-26 resolved/deferred (O0-02): adapter-derived descriptor rule, fail-closed `Descriptor()` handling in Convoy, fixed models/no fine-tuning (`Q95`; `Q24`/`Q25` open), and untrusted-update supply-chain verification via digest+provenance+cross-artifact agreement.
- Define HF pinning/verification requirements and pinned toolchain packaging plan.
- **Exit:** spec and interface tests documented; no unresolved blocking contract ambiguity. **Complete:** `model_spec` strict decode/validate + fixtures implemented (`model_spec/`; `task check`, coverage 91.8%).

## Phase 1 — Resolver, cache, and verifier (D1)

- Implement source-agnostic `registry/` port and explicit adapter wiring: canonical locator/resolved immutable pin/file manifest/open-download contract, typed errors, no global registry.
- Implement `adapters/source/hf/` (`hf://<org>/<repo>@<pinned-revision>`, configurable Hub-compatible internal/mirror endpoint, reject floating/unversioned refs and resolve pinned tags/short SHAs to immutable commits, gated tokens via Keyring/secret refs) and `adapters/source/local/` (offline directory/mirror with declared digest verification); own cache layout, content-addressed keying, quota/resume hooks, token redaction. Source adapters use stdlib + `registry/` only; core owns content verification.
- Add a fake non-HF source adapter fixture proving proprietary/custom registries extend the adapter set without core or `drydock-model/v1` changes.
- Implement `verify/`: index/shard hash/size verification, corrupt/partial cache fail-closed, license/provenance metadata extraction.
- Add fixture-based tests with no live network; token redaction negative tests.
- **Exit:** offline fixtures pass; cache/verify invariants tested; no runtime download path. **Complete:** `registry` port/router, HF/local adapters, `cache` layout/quota/resume, `verify` index/shard/cache checks; coverage 84.0%.

## Phase 2 — Artifact inspection, variants, and conversion (D2)

- Implement tokenizer/chat-template extraction from produced artifacts (`tokenizer_config.json`/`chat_template.jinja`), architecture/config metadata, text-only modality guard.
- Implement variant selection preferring verified existing GGUF/quantized repos; optional safetensors→GGUF conversion boundary with pinned Python toolchain + `llama-quantize`; document architecture coverage/air-gap packaging.
- Define native-safetensors vs export-runtime variant specs without pretending conversion is unnecessary.
- **Exit:** fixture/mock conversion tests; toolchain version/pin report; unsupported modalities/architectures fail explicitly. **Complete:** `inspect` metadata/text-only guard + `convert` deterministic selection/GGUF pinned-runner boundary; coverage 85.0%.

## Phase 3 — Model-artifact emission, CLI, bundles, Convoy integration (D3)

- Emit/validate `drydock-model/v1` specs from prepared artifacts; implement `cmd/drydock` `resolve`/`fetch`/`prepare`/`verify`/`bundle` over packages.
- Integrate Convoy laptop vertical slice: Drydock prepare/resolve → Convoy manifest → Quay llama.cpp adapter offline validation.
- Implement deterministic offline bundles, retention/rollback/cleanup, audit events to Beacon when wired.
- **Exit:** end-to-end fixture workflow; `convoy validate` validates adapter-owned descriptor only (probe↔manifest agreement in `run`/explicit `--probe`); no network at runtime; evidence recorded. **Complete:** emission/bundle/CLI + bundle retention/rollback + Drydock-emitted spec validated by Convoy `validate` (exit 0).

## Phase 4 — Hardening and future variants (D4)

- Supply-chain/signature options, gated-repo/enterprise mirrors, DTN/sneakernet automation, Keel encryption integration, Mandate license/purpose policy hooks.
- Optional generic static-URL source adapter (requires explicit expected digest/size; no implicit trust), proprietary registry adapter packaging/distribution, and closed-model API boundary review.
- Optional direct-safetensors runtime variant specs and VLM/VLA multimodal preparation research (not v1).
- Scale/large-shard/disk-quota stress tests; rerun docs/conformance gates.
- **Exit:** accepted hardening requirements verified and recorded in evidence.
