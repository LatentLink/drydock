# Drydock

Model artifact registry and extensible source on-ramp for the LatentLink stack (Hugging Face first, local mirrors, and pluggable source adapters): pin, fetch, verify, inspect, convert, cache, and package models for Convoy and Quay.

Drydock is a deployment/productization component, not an inference runtime and not a DICE core requirement. It prepares model-artifact specs and resolved local artifacts; engine adapters (for example Quay's llama.cpp adapter) remain responsible for their own `engine.ModelDescriptor`.

- Documentation: [`docs/Home.md`](docs/Home.md)
- Requirements: [`docs/requirements/requirements.md`](docs/requirements/requirements.md)
- Architecture: [`docs/architecture/overview.md`](docs/architecture/overview.md)
- Source port decision: [`docs/decisions/ADR-0002-model-source-ports-and-adapters.md`](docs/decisions/ADR-0002-model-source-ports-and-adapters.md)
- Roadmap: [`ROADMAP.md`](ROADMAP.md) · Tasks: [`TASKS.md`](TASKS.md)
- Detailed phase notes: [`docs/planning/roadmap.md`](docs/planning/roadmap.md)
- DICE relationship: [`docs/program/dice-alignment.md`](docs/program/dice-alignment.md)

Status: D0–D3 implemented plus D4 delivered items (standalone `env:`/`file:` credential refs, private HF-compatible fetch/prepare, static HTTPS URL adapter) and 2026-12-19 non-PASO audit remediation (streaming artifacts/cache/bundles/verify, HTTP header/idle-read timeouts, pinned GGUF conversion CLI with tool digests, metadata/tokenizer/chat-template digest pinning, HF HTTPS/40-hex commit validation, unsigned caveat). Remaining D4 backlog (supply-chain signatures/gated mirrors/DTN automation, proprietary adapter packaging, Keel/Mandate hooks, direct-safetensors/VLM research, scale/disk stress, deferred install/SSH auth) is deferred pending prioritization; P1 perf/fuzz hardening (`dd-p1-perf-fuzz-hardening`) is queued in TASKS.
