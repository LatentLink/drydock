# AGENTS.md — Drydock

## Purpose

Drydock is the vendor-neutral model artifact registry and source on-ramp for LatentLink (Hugging Face first, local mirrors, and pluggable source adapters): pin/fetch/verify/inspect/convert/cache/package models and emit `drydock-model/v1` artifact specs + resolved local artifacts for Convoy/Quay engine adapters.

## Boundaries

- Go module `github.com/LatentLink/drydock`; D0–D3 core/CLI/bundles/Convoy validation, standalone private-HF credentials/fetch, static HTTPS URL adapter, and 2026-12-19 non-PASO audit remediation (streaming/cache/bundle/verify, HTTP timeouts, pinned conversion CLI, metadata digest pinning, HF HTTPS/immutable commits) implemented/validated; remaining D4 backlog deferred; P1 perf/fuzz hardening (`dd-p1-perf-fuzz-hardening`) queued in TASKS.
- Do not implement inference/runtime/engine descriptors, policy/ROE, trust/revocation, coordination/control, simulation/evaluation, transport, or telemetry sinks.
- Do not emit `engine.ModelDescriptor` directly; Quay descriptors remain adapter-derived and validated by Convoy through the engine adapter.
- Never import Quay runtime internals, Linkport internals, or vendor transports in core. Optional integration adapters use public contracts only.
- Core (`registry`, `cache`, `verify`, `convert`, `model_spec`, `bundle`) is source-agnostic and never imports `adapters/` or source/vendor SDKs. Source adapters live under `adapters/source/*`, implement the `registry` source port, and are wired explicitly by `cmd`/tests; no global adapter registry. Source adapters use stdlib + `registry/` only (no cache/verify/model_spec/cmd/tools/vendor imports); any future third-party SDK requires an explicit license-vetted dependency-policy update plus matching archtest/depguard/smoke coverage. Hugging Face is one adapter, not core coupling; proprietary/custom registries add source adapters without changing core or `drydock-model/v1`. Closed-model API-only endpoints are out of scope (Quay engine adapters/policy).
- Runtime/prepare split: network only in explicit prepare/fetch; runtime is offline and never downloads/changes models. v1 text-only; no fine-tuning/adaptation (`Q24`/`Q25` open; `Q95` fixed models).
- Do not write into Quay KV/checkpoint/session paths or clear Quay quarantine markers; Drydock cache is content-addressed/deletable.

## Docs and conventions

- `docs/` is an Obsidian-style vault: YAML frontmatter (`title`, `status`, `tags`), area `Home.md` hubs, relative Markdown links, no local machine paths or `.obsidian/` state.
- Keep requirement IDs (`DD-REQ-*`), acceptance/verification, roadmap/open questions/evidence aligned.
- Do not claim commands/tests passed until run and recorded in `docs/planning/evidence.md`.
- Related repos: Quay (runtime/engine), Linkport (contract/endpoint), PASO (transport), Convoy (node launcher/manifest); mark unpublished repos as planned until published.

## Tooling baseline

Run from this repo root:

```bash
task check        # fmt, tidy, vet, lint, lint:smoke, archtest, test -race, build, workflows, docs links
task test:race
task cover        # coverage profile + threshold check (fails on empty profile unless --allow-empty is passed)
task vuln
task docs:links
task fmt
task tools        # install pinned tools into .bin
```

Requirements: Go 1.27.5+ and Task v3.55.0. No Makefile.
