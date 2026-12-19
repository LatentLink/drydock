---
title: Drydock Open Questions and Decisions
status: active
tags: [drydock, planning, open-questions]
---

# Drydock Open Questions and Decisions

1. **Model-artifact spec ownership — v1 decided (O0-02):** Drydock owns `drydock-model/v1`; Quay owns no model registry/manifest schema in v1; migrate to Chart only if a second product needs an identical schema. Untrusted-update verification is a Drydock/Convoy supply-chain obligation (digest + provenance + cross-artifact agreement), not a Quay feature.
2. **Quay descriptor boundary — v1 decided (O0-02):** descriptors remain adapter-derived; `Descriptor()` is an optional interface assertion (not part of `engine.Engine`), and Convoy fails closed if an adapter lacks it. Convoy maps artifact spec → engine adapter config and validates the adapter-owned descriptor in `validate` via a separate offline path (not `composition.New`, which loads/warms/probes); probe↔manifest agreement runs in `run` after load/warm (or explicit `validate --probe`). v1 assumes fixed models/no fine-tuning (`Q95`; `Q24`/`Q25` open). Remaining open: exact llama.cpp adapter config field mapping (subprocess/http_external); spec↔manifest↔descriptor digest/path mapping is locked in D0.
3. **Toolchain packaging:** how to package/pin/verify Python `convert_hf_to_gguf.py` dependencies + `llama-quantize` for offline/air-gapped builds; supported architectures/quantizations matrix.
4. **Cache and bundle format:** content-addressed layout, dedup/hardlinks, retention/quota policy, resumable downloads, bundle signing/verification.
5. **Source access and proprietary registries:** Hugging Face adapter first (`hf://<org>/<repo>@<pinned-revision>`; configurable Hub-compatible endpoint for internal/mirror HF registries; gated tokens via Keyring/secret refs; LFS/Xet limits/rate-limit behavior; pinned tags/short SHAs resolve to immutable commits; floating/unversioned refs rejected). Proprietary/custom registries (object store, OCI, bespoke API) implement `adapters/source/*` behind the `registry/` port without core/spec changes; adapter packaging/distribution and optional generic static-URL adapter (explicit digest/size required) remain open. Closed-model API-only endpoints stay outside Drydock (Quay engine adapters/policy). See [ADR-0002](../decisions/ADR-0002-model-source-ports-and-adapters.md).
6. **Variant policy:** when to prefer existing GGUF vs convert from safetensors; quality/fidelity checks; architecture/quantization compatibility.
7. **Direct safetensors/export runtimes:** which runtimes get first-class variant specs (MLX/custom binding vs export ONNX/TensorRT/OpenVINO); metadata/tokenizer/template requirements.
8. **License/provenance enforcement:** what Drydock records vs what Mandate enforces (purpose rights, closed models, BAA/deployment policy).
9. **Supply chain:** signatures, SBOM/provenance attestations, trust roots, offline verification; not a DICE base requirement but deployment hardening.
10. **Multimodal future:** VLM/VLA projector/media/tokenizer handling beyond v1 text-only; architecture coverage.
11. **Storage/encryption:** interface with Keel/deployment for encrypted cache/bundles; avoid inheriting Quay KV layout assumptions.
12. **Installation/distribution (deferred):** package Drydock as installable release binaries/checksums or an install script/package manager so `drydock` can be placed on a user PATH; preserve offline/credential-safety guarantees and no runtime downloads.
13. **SSH-key private model platforms (deferred):** define an SSH-key/SSH-agent-authenticated source adapter (for example git/SSH artifact endpoints) with host-key/known_hosts verification, injected key refs, no key/token logging, and offline bundle verification; not active in D4 yet.
14. **D4 remaining backlog (deferred):** supply-chain signatures/gated mirrors/DTN automation, proprietary adapter packaging, Keel/Mandate hooks, direct-safetensors/VLM research, and scale/disk stress are deferred pending prioritization (DD-REQ-016–018); none is a DICE requirement or active work item.
