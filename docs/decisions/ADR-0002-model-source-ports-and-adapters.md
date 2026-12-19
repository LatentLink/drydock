---
title: "ADR-0002: Model Source Ports and Adapters"
status: accepted
tags: [drydock, adr, architecture, ports, adapters, sources]
date: 2026-12-18
---

# ADR-0002: Model Source Ports and Adapters

## Context

Drydock's first model source is Hugging Face, but DICE expects heterogeneous, TA3-provided agents/models and vendor-agnostic integration (`Q47`, `Q65`, `Q79`), while DARPA adopters or testers may use custom models in private/internal registries, mirrors, or artifact stores. Hugging Face repositories are not merely static file URLs: they carry repository/revision semantics, file manifests, LFS/Xet storage, and gated-repository authentication. A URL-only design would either reimplement those semantics in Drydock core or push unpinned/mutable downloads into the core path.

Quay and Linkport already use Ports and Adapters to keep vendor/protocol details outside the core. Drydock needs the same boundary for model sources so Hugging Face is an adapter, not a core dependency.

## Decision

1. **Core is source-agnostic.** A pure source port lives in `registry/` and defines canonical source-agnostic values and operations: normalized locator, resolved immutable revision/pin, file manifest entries (path, size, optional expected digest/media type), open/download stream (with optional offset), and typed source errors. Core packages (`cache/`, `verify/`, `model_spec/`, `convert/`, `bundle/`, `inspect/`, `emit/`) depend on the port contract, not on Hugging Face or any vendor SDK.
2. **Source adapters implement the port.** Source-specific protocol, authentication, listing, and download logic lives under `adapters/source/<name>/` (for example `adapters/source/hf/`, `adapters/source/local/`). Adapters are wired explicitly by composition roots (`cmd/drydock`, tests); there is no global adapter registry or implicit discovery. Adapters do not write the cache, create `drydock-model/v1` specs, or own model-content verification; those core responsibilities remain centralized. An adapter may enforce a declared manifest digest while streaming a file (the port carries optional expected digests) and must fail closed on mismatch, but index/shard/content verification and license/provenance extraction remain in core `verify/`.
3. **First-party v1 adapters:**
   - **Hugging Face:** `hf://<org>/<repo>@<pinned-revision>`, with a configurable Hub-compatible endpoint for internal/mirror HF-compatible registries. A pinned revision (including a tag or short SHA) is resolved to an immutable commit recorded in provenance; unversioned sources and floating default-branch names (for example bare `main`) are refused for prepared artifacts. It returns the repository file manifest and supports gated-repository credentials only through injected secret refs (never in specs/logs).
   - **Local mirror:** offline directory/mirror sources used for staged, air-gapped, and bundle workflows; declared content digests/checksums are verified before a spec is emitted.
4. **Proprietary/custom registries extend the adapter set, not core.** An internal object store, OCI registry, bespoke model API, or HF-compatible internal hub is integrated by implementing the source port in an adapter and wiring it in the composition root. The manifest/Drydock spec schema does not need to change. A generic raw `https://` URL adapter, if added later, is a separate narrow adapter that requires explicit expected digest/size (and sidecar metadata/spec where available); URLs are mutable and unauthenticated by default, so "just supply a URL" is not a trusted source model.
5. **Closed-model API endpoints are out of scope.** Drydock prepares downloadable/local model artifacts. Closed models accessed only through vendor APIs remain handled by Quay engine adapters (for example closed/shallow providers), Keyring credential refs, and Mandate/deployment policy; Drydock must not claim to provision them.
6. **Security and provenance.** Adapters resolve credentials through injected Keyring/secret references, redact errors/logs, and fail closed for unknown schemes, missing auth, unavailable sources, and declared manifest-digest mismatches. Core verification fails closed on content/verification mismatches. There is no silent fallback between sources or adapters. Provenance records the redacted canonical source locator, requested revision, resolved immutable commit/digest, artifact digests, and license/provenance metadata.

## Consequences

- Hugging Face compatibility ships first without locking Drydock core to Hugging Face or to HF's protocol details.
- A DARPA/internal custom registry can be supported by adding one adapter package and composition wiring, with existing cache, verification, conversion, spec, and bundle logic reused unchanged.
- Core dependency rules stay strict: core imports standard library and own core packages only; core never imports `adapters/` or vendor/source SDKs. Source adapters use the standard library and `github.com/LatentLink/drydock/registry` only; they never import other drydock core packages, `cmd/`, `tools/`, or source/vendor SDKs unless a future accepted dependency-policy decision explicitly allowlists a license-vetted adapter-only dependency.
- Fixture tests use a fake non-Hugging-Face source adapter to prove the port boundary and extension path, in addition to HF/local fixtures.
- Open implementation details: exact Go method signatures remain open; the static HTTPS URL source adapter is implemented (explicit expected digest/size; no implicit trust) and remains optional/D4-delivered, not a v1 core dependency.

## Dependency rules

- Core packages (`registry`, `cache`, `verify`, `convert`, `model_spec`, `bundle`, `inspect`, `emit`) stay stdlib/own-module only and must not import `adapters/`, `cmd/`, `tools/`, or vendor/source libraries.
- `adapters/source/*` implements the `registry` port using the standard library and `github.com/LatentLink/drydock/registry` only; it must not import other drydock core packages (`cache`, `verify`, `model_spec`, etc.), `cmd/`, `tools/`, or vendor/source libraries unless a future accepted dependency-policy decision explicitly allowlists a license-vetted adapter-only dependency with matching archtest/depguard/smoke coverage.
- `cmd/drydock` is the composition root that selects and wires source adapters; tests may wire fake source adapters.
