# AGENTS.md — Drydock

## Purpose

Drydock is the model artifact registry and Hugging Face on-ramp for LatentLink: pin/fetch/verify/inspect/convert/cache/package models and emit `drydock-model/v1` artifact specs + resolved local artifacts for Convoy/Quay engine adapters.

## Boundaries

- Go module `github.com/LatentLink/drydock`; docs-first scaffold (no implementation yet).
- Do not implement inference/runtime/engine descriptors, policy/ROE, trust/revocation, coordination/control, simulation/evaluation, transport, or telemetry sinks.
- Do not emit `engine.ModelDescriptor` directly; Quay descriptors remain adapter-derived and validated by Convoy through the engine adapter.
- Never import Quay runtime internals, Linkport internals, or vendor transports in core. Optional adapters use public contracts only.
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
