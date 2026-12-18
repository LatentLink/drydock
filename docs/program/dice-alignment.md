---
title: Drydock DICE Relationship and Boundaries
status: active
tags: [drydock, program, dice, scope, boundaries]
---

# Drydock DICE Relationship and Boundaries

## Classification

**Deployment/productization extra** — not a DICE stack requirement and not claimed as DICE model provisioning. DICE assigns agent/model provisioning to the TA3 performer (`Q79`) and fixes underlying models (`Q95`); `Q24`/`Q25` fine-tuning/adaptation questions remain open.

## Stack relationship

Drydock prepares model artifacts for inference layer `04`/compute layer `00` and records reproducibility/provenance metadata relevant to `09`. It does not own an inference runtime, coordination, control, simulation, policy, trust, or transport.

## DICE properties and caveats

- Heterogeneous, vendor-agnostic, TA3-provided agents/models (`Q47`/`Q65`/`Q79`) are expected; DICE also expects heavy use of non-latest closed models (`Q42`/`Q56`/`Q89`/`Q96`/`Q106`) and small efficient open-weight models. Drydock keeps its core source-agnostic so Hugging Face is one adapter and proprietary/custom registries are added as adapters without a global registry; closed-model API access/version/rights policy stays external (Quay engine adapters, Keyring, Mandate/Chart/deployment).
- DICE is simulation-only and excludes physical platforms, hardware, and GFE compute (`Q8`/`Q17`/`Q32`/`Q42`). Use of Drydock for laptop/drone/submarine nodes is product/field scope, not DICE program validation.
- No global truth, no training/fine-tuning, no hidden runtime downloads; fixed models (`Q95`).
- `certification_claim: none`; model artifacts/license/provenance are recorded, policy enforcement external.

## Non-goals

Inference execution, engine descriptors, policy/ROE, trust/revocation, monitoring/detection, coordination/control, simulation/evaluation, telemetry sink, transport.
