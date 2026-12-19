---
title: Drydock Documentation
status: active
tags: [drydock, latentlink, home, huggingface, model-registry, source-adapters]
---

# Drydock Documentation

Drydock resolves model source locators into verified, runtime-ready local artifacts and model-artifact specs for the LatentLink edge stack (Convoy + Quay + Linkport + PASO). Hugging Face is the first source adapter; local mirrors and proprietary/custom registry adapters use the same port.

Drydock is **not** an inference runtime, policy engine, coordinator, controller, or evaluator. It is a deployment/model-supply-chain component that makes model artifacts from supported sources usable safely, reproducibly, and offline.

## Documentation areas

| Area | Purpose | Start here |
|---|---|---|
| **Architecture** | Components, boundaries, data/control flow, integration constraints | [Architecture Home](architecture/Home.md) |
| **Requirements** | Numbered Drydock requirements and acceptance criteria | [Requirements Home](requirements/Home.md) |
| **Usage** | Implemented CLI/config flows and source locator examples (Hugging Face first) | [Usage Home](usage/Home.md) |
| **Planning** | Phased roadmap, open questions, evidence log | [Planning Home](planning/Home.md) |
| **Program** | DICE relationship, boundaries, and non-goals | [Program Home](program/Home.md) |
| **Decisions** | Architecture decision records | [ADR-0001: Boundaries and Integration](decisions/ADR-0001-boundaries-and-integration.md), [ADR-0002: Model Source Ports and Adapters](decisions/ADR-0002-model-source-ports-and-adapters.md) |

## Status

D0–D3 are implemented: `model_spec`, `registry` source port + HF/local/static-URL adapters, `cache`, `verify`, `inspect`, `convert`, `emit`, `bundle`, and `cmd/drydock` validate/emit/bundle/prepare/fetch/verify with offline Convoy validation evidence. D4 delivered standalone `env:`/`file:` credentials, private HF-compatible fetch/prepare, and 2026-12-19 non-PASO audit remediation (streaming/bounded artifact handling, HTTP header/idle-read timeouts, cache locking/fsync/incremental quota, CLI-wired pinned GGUF conversion, metadata digest pinning, HF HTTPS/40-hex commit validation); remaining D4 backlog (DD-REQ-014–020) is deferred pending prioritization.

Core related projects:

- [Quay](https://github.com/LatentLink/quay) — onboard inference runtime and engine seam
- [Linkport](https://github.com/LatentLink/linkport) — local adaptor contract/endpoint/ports/conformance
- [PASO](https://github.com/LatentLink/paso) — external P2P/overlay transport
- `LatentLink/convoy` — single-entrypoint node launcher and node-manifest owner
