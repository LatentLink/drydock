---
title: Drydock Quickstart and Planned CLI Contracts
status: active
tags: [drydock, usage, cli, huggingface, safetensors, offline]
---

# Drydock Quickstart and Planned CLI Contracts

Status: **planned v0**; code has not been implemented yet. Commands/flags below are the target UX for implementation and tests.

## Planned commands

```bash
# Resolve/pin a Hugging Face source and inspect metadata without conversion
drydock resolve hf://org/model@<revision>

# Fetch/verify into local cache (network allowed in prepare phase only)
drydock fetch hf://org/model@<revision> --cache /var/lib/drydock/cache

# Prepare a runtime variant (e.g. GGUF for llama.cpp), pinned toolchain
drydock prepare hf://org/model@<revision> --format gguf --quant q4_k_m   --cache /var/lib/drydock/cache --out /var/lib/quay/models/scout

# Verify a local cache or bundle offline
drydock verify /var/lib/quay/models/scout

# Create an offline/sneakernet/DTN bundle
drydock bundle /var/lib/quay/models/scout --out /media/transfer/scout.bundle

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
  "format": "gguf",
  "quantization": "q4_k_m",
  "artifact_path": "/var/lib/quay/models/scout/model.gguf",
  "hash": "sha256:...",
  "tokenizer": {"name": "...", "version": "...", "vocab_size": 32000},
  "chat_template": {"name": "...", "version": "...", "format": "..."},
  "license": {"spdx": "...", "name": "...", "url": "..."},
  "provenance": {"source": "hf://...", "version": "...", "digest": "..."},
  "artifacts": [{"id": "gguf-q4_k_m", "kind": "weights", "platform": "linux-amd64", "format": "gguf", "quantization": "q4_k_m", "digest": "sha256:...", "size_bytes": 0}]
}
```

This is **not** a Quay `engine.ModelDescriptor`; Convoy/engine adapter constructs and validates that descriptor offline.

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
