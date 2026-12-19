---
title: Drydock Roadmap
status: active
tags: [drydock, roadmap, planning]
---

# Drydock Roadmap

Canonical sequence/status/exit gates live in [ROADMAP.md](../../ROADMAP.md); active task queue is [TASKS.md](../../TASKS.md). This document remains the detailed phase narrative.

Status: D0–D3, D4 delivered items (standalone credentials/private HF-compatible fetch + static HTTPS URL adapter), and the 2026-12-19 non-PASO audit remediation (streaming/cache/bundle/verify, HTTP timeouts, pinned conversion CLI, metadata digests, HF HTTPS/40-hex commits) implemented and verified; remaining D4 backlog is deferred pending prioritization (DD-REQ-014–020). Order-0 O0-02 decided (Drydock owns `drydock-model/v1`; adapter-derived descriptors; fixed models/no fine-tuning). Source port/adapters decided in [ADR-0002](../decisions/ADR-0002-model-source-ports-and-adapters.md).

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
- **Exit:** end-to-end fixture workflow; `convoy validate` validates adapter-owned descriptor only (probe↔manifest agreement in `run`; explicit `validate --probe` is not implemented in v1); no network at runtime; evidence recorded. **Complete:** emission/bundle/CLI + bundle retention/rollback + Drydock-emitted spec validated by Convoy `validate` (exit 0).

## Phase 4 — Hardening and future variants (D4)

- **Delivered:** standalone credentials (`env:`/permission-checked `file:`) and private HF-compatible fetch/prepare; optional generic static-URL source adapter (explicit digest/size; no implicit trust); 2026-12-19 non-PASO audit remediation — streaming artifact/cache/bundle/verify with bounded memory/tar caps, unique temp/fsync/per-digest locking/incremental quota, HTTP header/idle-read timeouts, bounded parallel verify/benchmarks, CLI-wired pinned GGUF conversion (tool digests/version/safe args/allowlisted env/cleanup), metadata/tokenizer/chat-template digest pinning in specs/bundles, HF HTTPS enforcement/explicit insecure opt-in + 40-hex immutable commits, and unsigned spec/bundle caveat.
- **Deferred backlog (DD-REQ-014–020):** supply-chain signatures/attestations/gated mirrors/DTN-sneakernet automation; proprietary registry adapter packaging/distribution and closed-model API boundary review; Keel encryption/retention and Mandate license/purpose-policy hooks; optional direct-safetensors runtime variant specs and VLM/VLA multimodal preparation research; scale/large-shard/disk-quota stress tests; release-binary install/user-PATH and SSH-key/SSH-agent private-platform auth.
- **Exit:** deferred backlog requirements verified and recorded in evidence when prioritized; no active D4 claims until started.
