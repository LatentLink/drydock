---
title: Drydock Requirements
status: active
tags: [drydock, requirements, huggingface, models]
---

# Drydock Requirements

Status: planned v1 requirements; implementation not started. Requirement IDs are stable; acceptance is testable/offline unless explicitly marked opt-in.

| ID | Requirement | Acceptance / verification |
|---|---|---|
| **DD-REQ-001** | Resolve `hf://<org>/<repo>@<revision>` and local-mirror sources with pinned revisions; never float `main` at runtime. | Resolver tests for pinned/local mirror/invalid source; no runtime network path. |
| **DD-REQ-002** | Verify retrieved artifacts: validate `model.safetensors.index.json`, per-shard hashes/sizes, total size/disk quota, partial/resume state, gated-repo token/LFS/Xet limits. | Fixture-based verifier tests for valid/missing/corrupt/shard mismatch; token redaction tests. |
| **DD-REQ-003** | Extract/record architecture, config, tokenizer, chat template, license, provenance, and artifact metadata; derive tokenizer/template metadata from the produced artifact (`tokenizer_config.json` or `chat_template.jinja`). | Golden fixture tests; no overclaim when template/tokenizer missing/mismatched. |
| **DD-REQ-004** | Select/prepare runtime variants without network at run time: prefer verified existing GGUF/quantized repos; optional `.safetensors`→GGUF conversion uses pinned Python `convert_hf_to_gguf` dependencies + pinned `llama-quantize`; native/export runtimes documented separately. | Offline fixture conversion test (or mock converter) + capability/architecture matrix; toolchain pin/version report. |
| **DD-REQ-005** | Emit a Drydock model-artifact spec (`schema_version: drydock-model/v1`) + resolved local artifact path/variant containing version/hash/format/variant/tokenizer/template/license/provenance/artifacts; never emit `engine.ModelDescriptor` directly. | Spec schema validation tests; Convoy/adapter mapping test; descriptor ownership remains adapter-derived. |
| **DD-REQ-006** | Cache/mirror/bundle deterministically: key by repo+revision+file hashes, enforce quotas, support retention/rollback/cleanup and offline/DTN/sneakernet bundles. | Cache/bundle fixture tests; corrupt/partial cache fail-closed; quota/rollback tests. |
| **DD-REQ-007** | Provenance/license/security: record model source/revision/license/conversion provenance; never log tokens/secrets; no fine-tuning/adaptation (`Q24`/`Q25` open; `Q95` fixed models); no DICE model-provisioning overclaim (`Q79`). | Negative tests for secret redaction; license/provenance metadata fixtures; docs review. |
| **DD-REQ-008** | Provide standalone `cmd/drydock` + reusable `registry/`, `hf/`, `cache/`, `verify/`, `convert/gguf/`, `convert/native/`, `model_spec/`, `bundle/` packages (exporting `drydock-model/v1`); optional integration adapter for Convoy/Quay public contracts; no inference/policy/control/coordination/simulation/telemetry-sink logic. | Package boundary tests/arch rules; spec schema tests; CLI smoke tests on fixtures; Convoy/Drydock agree on `model_spec` export type path. |
| **DD-REQ-009** | v1 is text-only; VLM/VLA multimodal projectors/media tokenization are future work and must not be claimed. | Requirement/doc gates; capability rejection tests for unsupported modalities. |
| **DD-REQ-010** | Integration contract with Convoy: `convoy validate` constructs selected engine adapter offline and validates adapter-owned descriptor only (no probes/side effects); probe↔manifest agreement runs in `convoy run` after load/warm (or explicit `convoy validate --probe`); Drydock does not create a second descriptor source of truth. | End-to-end fixture test in Convoy once integration exists; interface tests. |
| **DD-REQ-011** | Offline/air-gapped operation: prepare/fetch and run are separate; runtime never downloads/changes models; bundles carry needed toolchain/spec/checksum metadata. | Tests asserting no network in runtime paths; air-gap bundle validation. |
| **DD-REQ-012** | Evidence/verification: fixture-based tests without live network by default; live HF fetch optional/opt-in; record commands/results in planning/evidence.md. | `go test`/local gates; evidence log entries. |
