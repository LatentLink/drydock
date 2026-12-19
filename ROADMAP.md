# Drydock Roadmap

**Canonical sequence, status, dependencies, and exit gates for Drydock engineering.** Detailed phase narrative remains in [docs/planning/roadmap.md](docs/planning/roadmap.md); requirements are canonical in [docs/requirements/requirements.md](docs/requirements/requirements.md) (`DD-REQ-*`); active tasks are in [TASKS.md](TASKS.md).

## Current position

- Docs vault and base repo setup complete; Order-0 O0-02 resolved: Drydock owns `drydock-model/v1`; Quay owns no registry/manifest schema in v1; engine descriptors stay adapter-derived; Convoy validates offline and fails closed if `adapter.Descriptor()` is absent.
- Source boundary decided (ADR-0002): core is source-agnostic behind a `registry/` source port; Hugging Face is the first adapter, local mirrors second, proprietary/custom registries add `adapters/source/*` without core/spec changes; closed-model API-only endpoints are out of scope.
- v1 assumes fixed models/no fine-tuning (`Q95`; `Q24`/`Q25` open); untrusted-update verification is a Drydock/Convoy supply-chain obligation (digest + provenance + cross-artifact agreement).
- **D0 complete:** `model_spec` implements strict `drydock-model/v1` decoding/validation + fixtures.
- **D1 complete:** `registry/` source port + explicit router + typed errors/secret resolver; `adapters/source/hf/` and `adapters/source/local/`; `cache/` content-addressed layout/quota/resume; `verify/` index/shard/content verification + metadata extraction. `task check`/`task cover` passed (coverage 84.0%).
- **D2 complete:** `inspect/` extracts text-model/tokenizer/chat-template/license/provenance metadata with text-only guard; `convert/` deterministic variant selection + pinned-toolchain GGUF mockable boundary; `task check`/`task cover` passed (coverage 85.0%).
- **D3 complete:** `emit/`, deterministic `bundle/` + retention/rollback safety, `cmd/drydock` offline CLI, and offline Drydock-emitted spec -> Convoy `validate` cross-repo evidence; `task check`/`task cover` passed (coverage ~81%).
- **2026-12-19 non-PASO audit remediation complete:** cache/bundle/verify/CLI artifact handling streams with bounded memory/tar caps, unique temp files, fsync, per-digest locking/incremental quota, and bounded parallel verify; HF/static-HTTP adapters use response-header/idle-read timeouts (not whole-response timeout); `drydock prepare` wires pinned GGUF conversion with tool digest/version pinning, safe argument checks, allowlisted env, and cleanup; metadata/tokenizer/chat-template files are digest-pinned in specs/bundles; HF requires HTTPS (or explicit insecure opt-in) and 40-hex immutable commits; unsigned spec/bundle caveat documented. Evidence recorded in [docs/planning/evidence.md](docs/planning/evidence.md).
- **P1 perf/fuzz hardening queued:** `dd-p1-perf-fuzz-hardening` in [TASKS.md](TASKS.md) covers fuzz/benchmarks/modern-Go follow-ups.
- **D4 partially complete / remaining backlog deferred:** delivered standalone `--credential-ref` (`env:`/permission-checked `file:`) HF-compatible private registry fetch/prepare with streaming/resumable cache downloads and the optional static HTTPS URL adapter; remaining D4 scope is explicitly deferred backlog (supply-chain signatures/gated mirrors/DTN automation, proprietary adapter packaging, Keel/Mandate hooks, direct-safetensors/VLM research, scale/disk stress, release-binary install/user-PATH, SSH-key/SSH-agent private-platform auth) tracked by DD-REQ-014–020.

## Phases

| ID | Phase | Scope | Depends on | Exit gate | Status |
|---|---|---|---|---|---|
| **D0** | Contracts and scope lock | `drydock-model/v1` **types + validator + fixtures (no emission yet)**; canonical field/digest/path mapping to Convoy manifest/descriptor; fixed-model/no-fine-tune boundary; stdlib-only core | Order-0 O0-02 | Spec/validation/mapping tests reviewed; no blocking ambiguity | **Complete** |
| **D1** | Source port, resolver, cache, verifier | Source-agnostic `registry/` port + `adapters/source/hf/` (pinned `hf://` + configurable HF-compatible endpoint, gated secret refs) + `adapters/source/local/` mirror adapter; content-addressed cache layout/quota/resume (owned by source task); index/shard hash/size/provenance verification; token redaction | D0 | Offline fixtures pass incl. fake non-HF adapter proving core independence; corrupt/partial cache fail-closed; no runtime network path; core has no adapter/vendor imports | **Complete** |
| **D2** | Inspection, variants, conversion | Tokenizer/chat-template extraction from produced artifact; text-only guard; prefer existing GGUF; optional safetensors→GGUF boundary with pinned toolchain; native/export variant specs | D1 | Fixture/mock conversion tests; unsupported modalities/architectures fail explicitly | **Complete** |
| **D3** | Model-artifact emission, CLI, bundles, Convoy integration | Emit/validate `drydock-model/v1` specs from prepared artifacts; `cmd/drydock` resolve/fetch/prepare/verify/bundle; deterministic offline bundles/retention/rollback; Convoy laptop-slice integration | D0–D2 | Offline end-to-end workflow; Convoy offline validation/descriptor ownership preserved; evidence recorded | **Complete** |
| **D4** | Hardening and future variants | **Delivered:** standalone credential resolution/private HF-compatible source fetch (`env:`/`file:`), optional generic static-URL adapter (explicit digest/size), and 2026-12-19 non-PASO audit remediation (streaming/timeouts/cache hardening/pinned conversion CLI/metadata digests/HF HTTPS+40-hex commits/unsigned caveat). **Remaining deferred backlog (DD-REQ-014–020):** supply-chain signatures/gated mirrors/DTN automation; proprietary source adapter packaging; release-binary installation/user-PATH distribution; SSH-key/SSH-agent private-platform auth; Keel/Mandate hooks; direct-safetensors/VLM research; scale/disk stress | D3 | Deferred backlog requirements verified/evidence recorded when prioritized | **Partially complete; backlog deferred** |

## Constraints

- Do not emit `engine.ModelDescriptor`; do not import Quay runtime internals, Linkport internals, `adapters/`, or source/vendor SDKs in core. Source adapters live under `adapters/source/*` and implement the `registry` port.
- Network access only in explicit prepare/fetch; runtime is offline and never downloads/changes models.
- v1 text-only; `certification_claim: none` (deployment/productization extra, not a DICE mandate).

## DICE alignment

- Drydock is a deployment/productization extra supporting model artifact preparation for `04`/`00` with provenance/reproducibility metadata for `09`; it is not a DICE stack requirement.
- Aligns with fixed-model/no-fine-tune (`Q95`; `Q24`/`Q25` open), TA3-provided heterogeneous models (`Q79`), offline/air-gapped operation, no runtime downloads, and simulation-only caveat (`Q8`/`Q17`/`Q32`/`Q42`). See [DICE alignment](docs/program/dice-alignment.md).
