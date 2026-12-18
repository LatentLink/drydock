---
title: Drydock Open Questions and Decisions
status: active
tags: [drydock, planning, open-questions]
---

# Drydock Open Questions and Decisions

1. **Model-artifact spec ownership:** Drydock-local model spec vs a shared cross-product schema in Chart. Default: Drydock owns `drydock-model/v1`; migrate only if a second product needs identical schema.
2. **Quay descriptor boundary:** confirmed descriptors remain adapter-derived; Convoy maps artifact spec → engine adapter config and validates adapter-owned descriptor in `validate`; probe↔manifest agreement runs in `run` after load/warm (or explicit `validate --probe`). Need exact mapping fields/locations per engine adapter (llama.cpp subprocess/http_external first).
3. **Toolchain packaging:** how to package/pin/verify Python `convert_hf_to_gguf.py` dependencies + `llama-quantize` for offline/air-gapped builds; supported architectures/quantizations matrix.
4. **Cache and bundle format:** content-addressed layout, dedup/hardlinks, retention/quota policy, resumable downloads, bundle signing/verification.
5. **HF access:** gated repos/tokens via Keyring, LFS/Xet limits/rate-limit behavior, enterprise/local mirrors, avoiding token leakage in errors/logs.
6. **Variant policy:** when to prefer existing GGUF vs convert from safetensors; quality/fidelity checks; architecture/quantization compatibility.
7. **Direct safetensors/export runtimes:** which runtimes get first-class variant specs (MLX/custom binding vs export ONNX/TensorRT/OpenVINO); metadata/tokenizer/template requirements.
8. **License/provenance enforcement:** what Drydock records vs what Mandate enforces (purpose rights, closed models, BAA/deployment policy).
9. **Supply chain:** signatures, SBOM/provenance attestations, trust roots, offline verification; not a DICE base requirement but deployment hardening.
10. **Multimodal future:** VLM/VLA projector/media/tokenizer handling beyond v1 text-only; architecture coverage.
11. **Storage/encryption:** interface with Keel/deployment for encrypted cache/bundles; avoid inheriting Quay KV layout assumptions.
