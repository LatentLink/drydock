---
title: Drydock Quickstart and Planned CLI Contracts
status: active
tags: [drydock, usage, cli, huggingface, safetensors, offline]
---

# Drydock Quickstart and Planned CLI Contracts

Status: **v1 offline CLI implemented**: D0–D3 core packages, `cmd/drydock resolve/fetch/prepare/verify/bundle`, spec emission, deterministic bundles, standalone private-HF auth (`env:`/`file:` credential refs, streaming/resumable cache downloads, fetched-cache prepare), and the 2026-12-19 non-PASO audit remediation are implemented. `prepare` accepts an existing GGUF or runs safetensors→GGUF conversion through `convert.PrepareGGUF` with explicit pinned toolchain paths, sha256 digests, and version label.

## Standalone private registry / real-fetch flow

```bash
# Public or private HF-compatible registry (endpoint + explicit credential ref)
drydock fetch hf://org/model@<pinned-revision> \
  --endpoint https://hub.internal \
  --credential-ref env:HF_TOKEN \
  --cache /var/lib/drydock/cache

# Prepare from the fetched cache entry (existing GGUF artifact)
drydock prepare hf://org/model@<pinned-revision> \
  --endpoint https://hub.internal --credential-ref env:HF_TOKEN \
  --cache /var/lib/drydock/cache --out /var/lib/drydock/artifacts/scout \
  --format gguf --quantization q4_k_m --model-id scout-model --version 1.0.0

# Or convert safetensors→GGUF with explicit pinned toolchain tool digests/version
drydock prepare hf://org/model@<pinned-revision> \
  --endpoint https://hub.internal --credential-ref env:HF_TOKEN \
  --cache /var/lib/drydock/cache --out /var/lib/drydock/artifacts/scout \
  --format gguf --quantization q4_k_m --model-id scout-model --version 1.0.0 \
  --toolchain-python /opt/pinned/bin/python \
  --toolchain-convert-script /opt/pinned/convert_hf_to_gguf.py \
  --toolchain-convert-script-digest sha256:<64-hex> \
  --toolchain-quantize /opt/pinned/llama-quantize \
  --toolchain-quantize-digest sha256:<64-hex> \
  --toolchain-version pinned-v1

# Verify offline/spec or bundle, then hand spec/artifact to Convoy validate/run
drydock verify /var/lib/drydock/artifacts/scout/spec.json
```

Credential refs: `env:NAME` (environment lookup) and `file:PATH` (regular file with no group/other permission bits) are wired now; OS keyring (`keyring:`), secret managers, and arbitrary shell helpers are future D4 adapters. Tokens are never written to specs, cache entries, or bundles and are never echoed in errors. `fetch` streams large LFS objects through resumable `.partial` cache files at offset; metadata/non-LFS files are streamed to unique staging files and content-addressed objects without whole-file buffering. `prepare --cache` consumes the fetched entry and copies pinned metadata files into the output directory. Offline edge nodes only need `drydock verify` + Convoy.

HF-compatible endpoints must use HTTPS. Plain `http://` is rejected unless `--allow-insecure-http` is passed explicitly for local testing. Resolved revisions must be immutable 40-hex git commit SHAs; tags/short SHAs are resolved through the Hub API and non-40-hex commits fail closed.

Conversion notes: pinned convert script and quantize binary digests are verified before execution; tool paths must be existing regular files; quantization/argument values with leading `-` or control characters are rejected; subprocesses run with a minimal allowlisted environment (no arbitrary host secret env vars); intermediate `converted.gguf` and failed output files are cleaned up. Metadata/artifacts: emitted specs require lowercase sha256 `digest` values on tokenizer/chat-template metadata and include existing `config.json`/`tokenizer_config.json`/`tokenizer.json`/`chat_template.jinja`/`README.md` files as digest-pinned non-primary artifacts copied into the output so offline bundles carry and verify them.

**Unsigned caveat / Convoy caveat:** `drydock-model/v1` specs and offline bundles are unsigned deterministic integrity containers. Verification catches corruption/tampering relative to declared digests/sizes, but anyone can rewrite content and recompute digests; there is no signature/trust-root/SBOM attestation yet (deferred DD-REQ-016). Convoy `validate` checks declared spec/manifest/descriptor values only and does not re-hash or verify signatures. Do not read Drydock verification or Convoy's overview as proof of publisher authenticity or delivered C3 provider/drainer/egress capability; see Convoy ROADMAP for C3 status.

## Deferred installation and SSH-key source plans

- **Installable program/PATH (deferred):** release binaries with checksums plus an install script/package-manager path so users can put `drydock` on PATH; installation itself remains offline/credential-safe.
- **SSH-key private platforms (deferred):** a future source adapter can download proprietary models from SSH-key/SSH-agent-authenticated endpoints (for example git/SSH registries), using injected credential/key refs, host-key verification, and redacted errors; keys never enter specs/cache/bundles or runtime execution. This is planned, not implemented in D4.

## Planned commands

```bash
# Resolve/pin a source through a Drydock source adapter and inspect metadata without conversion
# v1 first-party adapters: hf://<org>/<repo>@<pinned-revision> and local-mirror locators; custom registries use a configured source adapter
drydock resolve hf://org/model@<pinned-revision>

# Fetch/verify into local cache (network allowed in prepare phase only)
drydock fetch hf://org/model@<pinned-revision> --cache /var/lib/drydock/cache

# Prepare a runtime variant (e.g. GGUF for llama.cpp), pinned toolchain
drydock prepare hf://org/model@<pinned-revision> --format gguf --quant q4_k_m   --cache /var/lib/drydock/cache --out /var/lib/drydock/artifacts/scout

# Verify a local cache or bundle offline
drydock verify /var/lib/drydock/artifacts/scout

# Create an offline/sneakernet/DTN bundle
drydock bundle /var/lib/drydock/artifacts/scout --out /media/transfer/scout.bundle

# List cached/resolved model specs
drydock list --cache /var/lib/drydock/cache
```

## Example model-artifact spec shape

```json
{
  "schema_version": "drydock-model/v1",
  "source": "hf://org/model@<pinned-revision>",
  "model_id": "scout-model",
  "version": "1.0.0",
  "variant": "gguf-q4_k_m",
  "format": "gguf",
  "quantization": "q4_k_m",
  "artifact_path": "/var/lib/drydock/artifacts/scout/model.gguf",
  "hash": "sha256:...",
  "tokenizer": {"name": "...", "version": "...", "vocab_size": 32000, "digest": "sha256:<64-hex>"},
  "chat_template": {"name": "...", "version": "...", "format": "...", "digest": "sha256:<64-hex>"},
  "license": {"spdx": "...", "name": "...", "url": "..."},
  "provenance": {"source": "hf://...", "version": "...", "digest": "sha256:source-revision-digest"},
  "artifacts": [
    {"id": "primary", "kind": "weights", "platform": "linux-amd64", "format": "gguf", "quantization": "q4_k_m", "digest": "sha256:...", "location": "/var/lib/drydock/artifacts/scout/model.gguf", "size_bytes": 0},
    {"id": "config", "kind": "metadata", "platform": "any", "format": "json", "digest": "sha256:...", "location": "/var/lib/drydock/artifacts/scout/config.json", "size_bytes": 0}
  ]
}
```

This is **not** a Quay `engine.ModelDescriptor`; Convoy/engine adapter constructs and validates that descriptor offline.

### Source locators and proprietary registries

`source` is a Drydock source locator, not a Convoy- or Quay-owned protocol. v1 ships a Hugging Face adapter (`hf://<org>/<repo>@<pinned-revision>`; configurable HTTPS Hub-compatible endpoint for internal/mirror registries, explicit insecure-HTTP opt-in for local testing only; reject floating/unversioned refs and resolve pinned refs to immutable 40-hex commits; gated tokens via Keyring/secret refs only) and a local-mirror adapter. An internal object store, OCI registry, bespoke model API, or internal HF-compatible hub is supported by adding a source adapter under `adapters/source/*` behind the `registry/` port and wiring it in `drydock`; no core or `drydock-model/v1` change is needed. A raw static `https://` URL is not a trusted source by itself; an optional generic URL adapter requires explicit expected digest/size. Closed-model API-only endpoints are not Drydock artifacts (handled by Quay engine adapters and policy). See [ADR-0002](../decisions/ADR-0002-model-source-ports-and-adapters.md).

### Spec ↔ Convoy manifest ↔ descriptor mapping (O0-02)

| Drydock spec field | Convoy manifest field | Adapter descriptor field |
|---|---|---|
| `source` (canonical redacted source locator) | `models[].source` (exact canonical string match) | provenance/source identity |
| `hash` (authoritative primary artifact digest) | `models[].hash` | `Hash` |
| primary `artifacts[].digest` (where `location == artifact_path`) | equals `hash`/`models[].hash` | `Hash` |
| non-primary `artifacts[].digest` | must be non-empty; not compared to `models[].hash` | own artifact digest |
| `artifact_path` / primary `artifacts[].location` | `models[].engine.model_path` | primary `Artifacts[].Location` |
| every `artifacts[].location` | must be non-empty; primary matches model_path | own artifact location |
| `format`/`quantization` | adapter config fields | descriptor quantization/format expectations |
| tokenizer/chat_template | verified inputs | adapter `Config` inputs |

`provenance.digest` is optional upstream/source metadata, not the authoritative artifact digest. Convoy `validate` compares declared values only; content re-hashing is Drydock `verify` at prepare time.

## Offline/air-gapped workflow

1. On a connected staging machine: `drydock fetch` + `prepare` + `bundle`.
2. Transfer bundle via approved media/DTN.
3. On the edge device: `drydock verify` then configure Convoy `model_spec`/`model_path`; no runtime network access.
4. Runtime loading uses Quay's engine adapter; Drydock does not talk to the internet during run.

## Planned errors/exit codes

- `0` success; `1` I/O/runtime/verification failure; `2` invalid usage/config; `3` network/prepare failure (partial state rolled back or retained in a Drydock-local failed-staging area — not Quay quarantine/containment).
- Tokens use Keyring/secret references (Keyring v1 is host-level refs) or deployment env allowlist (process-wide; no per-agent credential isolation claim); never printed in logs/specs.

## Boundaries

Drydock does not start inference, control agents, or make policy/license decisions; it records license/provenance metadata for Mandate/deployment policy enforcement.
