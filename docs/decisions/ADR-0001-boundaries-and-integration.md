---
title: "ADR-0001: Drydock Boundaries and Integration"
status: accepted
tags: [drydock, adr, architecture, boundaries]
date: 2026-12-18
---

# ADR-0001: Drydock Boundaries and Integration

## Context

The LatentLink edge stack needs a safe, reproducible way to move Hugging Face/`.safetensors` models onto laptops, drones, submarines, and other edge nodes. Quay owns the inference runtime/engine seam; Convoy owns the node manifest/launcher; DICE does not mandate a model registry.

## Decision

Status note: boundary direction accepted; schema/toolchain details remain open in [open questions](../planning/open-questions.md).

1. Drydock is an independent deployment/productization repo (`github.com/LatentLink/drydock`) with `cmd/drydock` and reusable packages.
2. Drydock resolves model source locators through a source-agnostic port (`registry/`), verifies artifacts, prepares runtime variants, caches/bundles them, and emits a **model-artifact spec** plus resolved local artifact paths. Hugging Face is the first source adapter, local mirrors are second, and proprietary/custom registries extend the adapter set without core changes ([ADR-0002](ADR-0002-model-source-ports-and-adapters.md)); closed-model API-only endpoints are out of scope.
3. Drydock does **not** emit `engine.ModelDescriptor`; Quay descriptors stay adapter-derived and are validated by Convoy through the selected engine adapter.
4. Runtime/prepare separation: network access is allowed only in explicit prepare/fetch operations; runtime operation is offline and never downloads models.
5. Drydock does not implement inference, policy, trust, coordination, control, simulation, or telemetry sinks.
6. v1 supports text models only; VLM/VLA multimodal preparation is future work.

## Consequences

- Convoy must map Drydock artifact specs into engine-adapter config and validate the adapter-owned descriptor offline.
- Conversion uses pinned external toolchains with documented architecture coverage and air-gap packaging; direct-safetensors runtimes need separate engine adapters.
- Model identity/provenance can be audited without introducing a second descriptor source of truth.

## Dependency rules

- No Quay runtime internals, Linkport internals, or vendor transport imports in Drydock core; core never imports `adapters/` or source/vendor SDKs.
- Source adapters live under `adapters/source/*` and implement the `registry` source port; they are wired by `cmd`/tests and own source protocol/auth/download translation only.
- Optional integrations use public contracts or Convoy composition; `cmd/drydock` contains no policy/control/business logic.
