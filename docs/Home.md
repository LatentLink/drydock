---
title: Drydock Documentation
status: active
tags: [drydock, latentlink, home, huggingface, model-registry]
---

# Drydock Documentation

Drydock resolves Hugging Face model references and local mirrors into verified, runtime-ready local artifacts and model-artifact specs for the LatentLink edge stack (Convoy + Quay + Linkport + PASO).

Drydock is **not** an inference runtime, policy engine, coordinator, controller, or evaluator. It is a deployment/model-supply-chain component that makes Hugging Face/safetensors models usable safely, reproducibly, and offline.

## Documentation areas

| Area | Purpose | Start here |
|---|---|---|
| **Architecture** | Components, boundaries, data/control flow, integration constraints | [Architecture Home](architecture/Home.md) |
| **Requirements** | Numbered Drydock requirements and acceptance criteria | [Requirements Home](requirements/Home.md) |
| **Usage** | Planned CLI/config flows and Hugging Face examples | [Usage Home](usage/Home.md) |
| **Planning** | Phased roadmap, open questions, evidence log | [Planning Home](planning/Home.md) |
| **Program** | DICE relationship, boundaries, and non-goals | [Program Home](program/Home.md) |
| **Decisions** | Architecture decision records | [ADR-0001: Boundaries and Integration](decisions/ADR-0001-boundaries-and-integration.md) |

## Status

Docs-first scaffold. API/CLI/config shapes in [Usage](usage/quickstart.md) are planned v0 contracts; no runtime behavior should be claimed until implementation and tests exist.

Core related projects:

- [Quay](https://github.com/LatentLink/quay) — onboard inference runtime and engine seam
- [Linkport](https://github.com/LatentLink/linkport) — local adaptor contract/endpoint/ports/conformance
- [PASO](https://github.com/LatentLink/paso) — external P2P/overlay transport
- `LatentLink/convoy` (planned repo; publish before linking) — single-entrypoint node launcher and node-manifest owner
