---
title: Drydock Roadmap
status: active
tags: [drydock, roadmap, planning]
---

# Drydock Roadmap

Status: docs-first scaffold; no implementation yet. Order 0 core contract decisions in Quay/Linkport/PASO may affect the model-artifact spec and Convoy integration.

## Phase 0 — Contracts and scope lock

- Confirm model-artifact spec schema ownership (Drydock-owned until/unless Chart is created) and mapping to Convoy node manifest/Quay llama.cpp adapter config.
- Confirm Quay open question **OQ-26** model-artifact/manifest format expectations, adapter-derived descriptor rule, and no-fine-tuning boundary (`Q24`/`Q25`/`Q95`).
- Define HF pinning/verification requirements and pinned toolchain packaging plan.
- **Exit:** spec and interface tests documented; no unresolved blocking contract ambiguity.

## Phase 1 — Resolver, cache, and verifier

- Implement `registry/` and `hf/`: parse pinned `hf://`/local mirror sources, resolve revision metadata, cache layout, resume/quota, token/Keyring references.
- Implement `verify/`: index/shard hash/size verification, corrupt/partial cache fail-closed, license/provenance metadata extraction.
- Add fixture-based tests with no live network; token redaction negative tests.
- **Exit:** offline fixtures pass; cache/verify invariants tested; no runtime download path.

## Phase 2 — Artifact inspection, variants, and conversion

- Implement tokenizer/chat-template extraction from produced artifacts (`tokenizer_config.json`/`chat_template.jinja`), architecture/config metadata, text-only modality guard.
- Implement variant selection preferring verified existing GGUF/quantized repos; optional safetensors→GGUF conversion boundary with pinned Python toolchain + `llama-quantize`; document architecture coverage/air-gap packaging.
- Define native-safetensors vs export-runtime variant specs without pretending conversion is unnecessary.
- **Exit:** fixture/mock conversion tests; toolchain version/pin report; unsupported modalities/architectures fail explicitly.

## Phase 3 — Model-artifact spec, CLI, bundles, Convoy integration

- Emit/validate Drydock model-artifact spec; implement `cmd/drydock` `resolve`/`fetch`/`prepare`/`verify`/`bundle` over packages.
- Integrate Convoy laptop vertical slice: Drydock prepare/resolve → Convoy manifest → Quay llama.cpp adapter offline validation.
- Implement deterministic offline bundles, retention/rollback/cleanup, audit events to Beacon when wired.
- **Exit:** end-to-end fixture workflow; `convoy validate` validates adapter-owned descriptor only (probe↔manifest agreement in `run`/explicit `--probe`); no network at runtime; evidence recorded.

## Phase 4 — Hardening and future variants

- Supply-chain/signature options, gated-repo/enterprise mirrors, DTN/sneakernet automation, Keel encryption integration, Mandate license/purpose policy hooks.
- Optional direct-safetensors runtime variant specs and VLM/VLA multimodal preparation research (not v1).
- Scale/large-shard/disk-quota stress tests; rerun docs/conformance gates.
- **Exit:** accepted hardening requirements verified and recorded in evidence.
