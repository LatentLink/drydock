---
title: Drydock Architecture Overview
status: active
tags: [drydock, architecture, huggingface, safetensors, model-registry, source-adapters]
---

# Drydock Architecture Overview

## Mission

Drydock turns a model source locator (Hugging Face first, local mirror, or another adapter-backed source) into a verified, reproducible, runtime-ready artifact set for the LatentLink edge stack:

- pin an HF repo/revision and verify index/shards/hashes/sizes
- retrieve into a local cache/mirror with gated-repo token/LFS/Xet handling
- extract architecture/config/tokenizer/chat-template/license/provenance
- select an existing variant or convert/quantize (for example `.safetensors` → GGUF for llama.cpp)
- emit a **Drydock model-artifact spec** + resolved local artifact path/variant
- produce offline bundles for DTN/air-gapped edge deployment and verify before load

## DICE relationship and scope

Drydock is a **deployment/productization extra**, not a DICE stack mandate. DICE assigns agent/model provisioning to the TA3 performer (`Q79`) and assumes fixed underlying models (`Q95`); fine-tuning/adaptation questions `Q24`/`Q25` remain open. DICE expects heterogeneous, vendor-agnostic, TA3-provided agents/models (`Q47`/`Q65`/`Q79`), heavy use of non-latest closed models, and small efficient open-weight models (`Q42`/`Q56`/`Q89`/`Q96`/`Q106`). Drydock therefore keeps its core source-agnostic and makes Hugging Face one adapter rather than a required backend; closed-model version/purpose-rights policy and API-only access remain external (Quay engine adapters, Keyring, Mandate/Chart/deployment policy).

DICE is simulation-only and excludes physical platforms, real-world experiments, hardware, and GFE compute (`Q8`/`Q17`/`Q32`/`Q42`). Drydock's use for laptop/drone/submarine nodes is product/field scope, not a DICE program claim.

## Boundaries and non-goals

Drydock does **not**:

- run inference or implement an engine runtime (Quay + engine adapters own that)
- emit or own `engine.ModelDescriptor` directly — Quay descriptors remain adapter-derived; Convoy/engine adapter constructs and validates them
- own policy/ROE/authority/leases (Mandate), trust/revocation (Vouch), monitoring (Lookout), coordination/control (Muster/Helm), simulation/evaluation (Sandtable), or telemetry/audit sink (Beacon)
- fine-tune, train, or adapt weights (`Q24`/`Q25` open; `Q95` fixed models)
- silently download/change models at runtime; network access belongs to explicit prepare/fetch steps
- normalize/convert every export/runtime format; export-based runtimes (ONNX Runtime/TensorRT/OpenVINO) require their own conversion/export pipeline

## Component flow

```text
Convoy node manifest / CLI
        │  source locator: hf://org/model@<pinned-revision> | local mirror | future registry adapter
        ▼
Source port (registry/) ◄── adapters/source/hf, adapters/source/local, proprietary adapters
        │  resolved immutable pin + file manifest (auth/protocol stays in adapter)
        ▼
Resolver/verifier ──► local cache/mirror ──► artifact inspector
                                             (config/tokenizer/template/license)
                                                   │
                                                   ▼
                          variant selector / converter (pinned toolchain)
                          existing GGUF preferred; safetensors→GGUF optional
                                                   │
                                                   ▼
                      Drydock model-artifact spec + resolved local artifact path
                                                               │
                         ┌─────────────────────────────────────┴───────────────────────────────┐
                         ▼                                                     ▼
             Convoy validate/run                                 engine adapters (Quay llama.cpp)
             constructs adapter, validates adapter-owned descriptor   load resolved local artifact
```

## Integration points

- **Convoy**: consumes Drydock artifact specs/resolved paths for node-manifest `models[]`; `models[].source` is a Drydock source locator prepared out-of-band through a Drydock source adapter (Hugging Face first, local mirrors, or a configured custom adapter), never a Convoy-owned protocol or runtime resolution. Convoy checks exact canonical `models[].source` == spec `source`; `convoy validate` constructs the selected engine adapter offline and validates the adapter-owned descriptor only (no probes/side effects); probe↔manifest agreement runs in `convoy run` after load/warm (explicit `convoy validate --probe` is not implemented in v1).
- **Quay**: engine adapters load local artifacts; Quay does not import Drydock or fetch models at runtime.
- **Keyring** (planned): supplies HF/gated-repo tokens and credentials as secret references; tokens must not be logged or embedded in specs.
- **Keel** (planned): optional local storage encryption/retention for cache and bundles.
- **Mandate** (planned): license/purpose-rights policy enforcement; Drydock records license/provenance metadata.
- **Beacon** (planned): audit/provenance events for prepare/fetch/verify/convert actions.
- **Chart** (planned, optional): only if a shared cross-product schema package is later needed; Drydock owns its artifact-spec model until then.
- **Linkport/PASO**: no core dependency; deployment/transport not Drydock's concern.

## Dependency direction

Drydock is an independent Go module (`github.com/LatentLink/drydock`). It must not import Quay runtime internals, Linkport internals, or vendor transport stacks. Core packages (`registry`, `cache`, `verify`, `convert`, `model_spec`, `bundle`, `inspect`, `emit`) depend on the standard library and own core packages only (stdlib `encoding/json/v2` strict options, no third-party schema libraries); core never imports `adapters/` or source/vendor SDKs. Source adapters live under `adapters/source/*`, implement the `registry` source port, and are wired explicitly by `cmd`/tests; they own source protocol/auth/listing/download translation, not cache/verification/spec semantics. External conversion tooling is invoked as a pinned subprocess at prepare time, not imported as a Go dependency. Optional integration adapters may depend on public contracts if required, but core model-spec/cache/verify/convert logic stays independent. See [ADR-0002](../decisions/ADR-0002-model-source-ports-and-adapters.md).

## V1 scope and constraints

- **Source adapters:** v1 ships Hugging Face (`hf://<org>/<repo>@<pinned-revision>`; configurable Hub-compatible endpoint for internal/mirror HF-compatible registries; HTTPS required unless explicit insecure HTTP opt-in for local testing; reject floating/unversioned refs and resolve pinned tags/short SHAs to immutable 40-hex commits; gated tokens via `env:`/`file:` secret refs now, OS keyring/secret-manager refs deferred) and local-mirror adapters. Static `https://host/path#sha256=<64-hex>&size=<bytes>` URL adapter requires explicit expected digest/size and is not a trusted source model by itself. Proprietary/custom registries integrate as adapters without core or `drydock-model/v1` changes; **deferred:** SSH-key/SSH-agent auth for private model platforms (source adapter + injected key/credential resolver; no keys in specs/cache/logs; no runtime auth) and standalone release-binary installation onto a user PATH. Closed-model API-only endpoints are out of scope. See [ADR-0002](../decisions/ADR-0002-model-source-ports-and-adapters.md).
- **Text-only models in v1**; VLM/VLA multimodal projectors and media tokenization are future work.
- `.safetensors` is weights only: config/architecture/tokenizer/chat template must be resolved separately; `TokenizerInfo`/`ChatTemplateInfo` must be derived from the produced artifact (HF template may be in `tokenizer_config.json` or `chat_template.jinja`).
- For llama.cpp, conversion/quantization uses a pinned Python toolchain (`convert_hf_to_gguf.py` and dependencies) plus pinned `llama-quantize`. `drydock prepare` wires `convert.PrepareGGUF` when no existing GGUF is present: explicit toolchain flags are required with lowercase sha256 digests for the convert script and quantize binary plus a version label, tool files are verified before execution, option-like/control-char arguments are rejected, the subprocess environment is a minimal allowlist, and intermediate/failed outputs are cleaned up. Supported architectures and air-gap/supply-chain limits remain documented; prefer verified existing GGUF/quantized HF repos when available.
- Native safetensors runtimes (for example MLX or a custom C++/Rust/Go binding) need their own runtime adapter; ONNX Runtime/TensorRT/OpenVINO require export/conversion.
- Model-artifact descriptors remain adapter-derived; Drydock must not create a second source of truth for `engine.ModelDescriptor`.
- Runtime operation is offline by default; no implicit network access or model downloads.

## Security, cache, and offline behavior

- Never log HF tokens, credentials, or private model content; use Keyring refs and redaction.
- Verify pinned revision/index/shard hashes and sizes before emitting a spec; handle partial/corrupt caches fail-closed. Artifact/cache/bundle/CLI handling streams bytes with bounded metadata/tar caps (no whole-object `os.ReadFile`/`io.ReadAll`), context cancellation, bounded parallel verification with deterministic error ordering, and pooled hash buffers.
- Cache keyed by repo+revision+file hashes; support disk quotas, resumable transfers, retention/rollback/cleanup. Object writes/downloads use unique temp files, fsync before atomic rename, per-digest serialization, incremental quota accounting, and correct partial/resume accounting. HTTP source clients use response-header and per-read idle timeouts rather than a whole-response client timeout so large shards are not truncated.
- Metadata/tokenizer/chat-template files are digest-pinned: tokenizer/chat-template metadata carries a required lowercase sha256 `digest`, and existing config/tokenizer/chat-template/model-card files are emitted as non-primary spec artifacts copied into prepared outputs and verified in bundles.
- Offline bundles include spec, resolved artifacts/metadata, license/provenance, checksums, and toolchain metadata needed for reproducible preparation; no runtime network dependency. Bundle creation/verification streams artifact bytes, caps untrusted spec/tar entries, fsyncs temp output before atomic rename, and preserves deterministic tar/spec bytes.
- Drydock’s model cache is content-addressed and independently deletable; it must never write into Quay KV/checkpoint/session paths or clear Quay quarantine markers (those are Quay session-cache invariants, not Drydock’s model cache). Leave encryption-at-rest policy to Keel/deployment.

## Unsigned spec/bundle and Convoy caveat

Drydock `drydock-model/v1` specs and offline tar bundles are **unsigned** deterministic integrity containers. Declared sha256 digests and bundle verification detect corruption or mismatch against declared values (and emit/spec parity), but anyone can rewrite content and recompute declared hashes; there is no signer identity, signature, SBOM attestation, or trust-root verification yet (deferred DD-REQ-016). Do not treat a valid `drydock verify`/bundle result as proof of publisher authenticity. Convoy `validate` also compares declared spec/manifest/descriptor values only — it does not re-hash or verify signatures; Convoy's architecture overview describes C3 provider/drainer/egress/failure-signal capability as queued/planned, not delivered by Drydock or current Convoy validation. See [Requirements](../requirements/requirements.md) (DD-REQ-007/016) and [Quickstart](../usage/quickstart.md).

## Standalone / prosumer reuse

Drydock can be used without the full defense stack as a local model manager/registry: resolve from Hugging Face or a compatible/custom source adapter, download/pin/verify/convert/quantize/cache, model cards/provenance, LAN model cache, and offline transfer bundles for personal local-LLM setups.
