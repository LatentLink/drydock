---
title: Drydock Quickstart and Planned CLI Contracts
status: active
tags: [drydock, usage, cli, huggingface, safetensors, offline]
---

# Drydock Quickstart and Planned CLI Contracts

Status: **v1 offline CLI implemented**: D0–D3 core packages, `cmd/drydock resolve/fetch/prepare/verify/bundle`, spec emission, deterministic bundles, and standalone private-HF auth (`env:`/`file:` credential refs, streaming/resumable cache downloads, fetched-cache prepare) are implemented; conversion execution remains a pinned-toolchain boundary (CLI offline prepare accepts existing GGUF).

## Standalone private registry / real-fetch flow

```bash
# Public or private HF-compatible registry (endpoint + explicit credential ref)
drydock fetch hf://org/model@<pinned-revision> \
  --endpoint https://hub.internal \
  --credential-ref env:HF_TOKEN \
  --cache /var/lib/drydock/cache

# Prepare from the fetched cache entry (existing GGUF artifact in v1 CLI)
drydock prepare hf://org/model@<pinned-revision> \
  --endpoint https://hub.internal --credential-ref env:HF_TOKEN \
  --cache /var/lib/drydock/cache --out /var/lib/drydock/artifacts/scout \
  --format gguf --quantization q4_k_m --model-id scout-model --version 1.0.0

# Verify offline/spec or bundle, then hand spec/artifact to Convoy validate/run
drydock verify /var/lib/drydock/artifacts/scout/spec.json
```

Credential refs: `env:NAME` (environment lookup) and `file:PATH` (regular file with no group/other permission bits) are wired now; OS keyring (`keyring:`), secret managers, and arbitrary shell helpers are future D4 adapters. Tokens are never written to specs, cache entries, or bundles and are never echoed in errors. `fetch` streams large LFS objects through resumable `.partial` cache files at offset; `prepare --cache` consumes the fetched entry (metadata inspection uses cached files, so no extra download). Offline edge nodes only need `drydock verify` + Convoy.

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

## Example model-artifact spec (planned shape)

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
  "tokenizer": {"name": "...", "version": "...", "vocab_size": 32000},
  "chat_template": {"name": "...", "version": "...", "format": "..."},
  "license": {"spdx": "...", "name": "...", "url": "..."},
  "provenance": {"source": "hf://...", "version": "...", "digest": "sha256:source-revision-digest"},
  "artifacts": [{"id": "gguf-q4_k_m", "kind": "weights", "platform": "linux-amd64", "format": "gguf", "quantization": "q4_k_m", "digest": "sha256:...", "location": "/var/lib/drydock/artifacts/scout/model.gguf", "size_bytes": 0}]
}
```

This is **not** a Quay `engine.ModelDescriptor`; Convoy/engine adapter constructs and validates that descriptor offline.

### Source locators and proprietary registries

`source` is a Drydock source locator, not a Convoy- or Quay-owned protocol. v1 ships a Hugging Face adapter (`hf://<org>/<repo>@<pinned-revision>`; configurable Hub-compatible endpoint for internal/mirror registries; reject floating/unversioned refs and resolve pinned refs to immutable commits; gated tokens via Keyring/secret refs only) and a local-mirror adapter. An internal object store, OCI registry, bespoke model API, or internal HF-compatible hub is supported by adding a source adapter under `adapters/source/*` behind the `registry/` port and wiring it in `drydock`; no core or `drydock-model/v1` change is needed. A raw static `https://` URL is not a trusted source by itself; an optional generic URL adapter requires explicit expected digest/size. Closed-model API-only endpoints are not Drydock artifacts (handled by Quay engine adapters and policy). See [ADR-0002](../decisions/ADR-0002-model-source-ports-and-adapters.md).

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
