---
title: Drydock Verification Evidence
status: active
tags: [drydock, planning, evidence, verification]
---

# Drydock Verification Evidence

Do not claim commands/tests pass until run and recorded.

## 2026-12-18 — Docs vault seed

- Created Obsidian-style docs vault from Quay external seed/component/gap docs + edge-device composition design + frontier corrections.
- Status: docs-first scaffold; no implementation/tests yet. Frontier validation record will be appended after review.

## 2026-12-18 — Frontier audit corrections (docs-only)

- Resolved frontier audit findings: OQ-26 reference, cache-invariant wording, prosumer reuse, package/spec-type alignment (`drydock-model/v1`), exit/token boundary wording, Home wording/planned links, AGENTS, proposed ADR, and validate-only descriptor vs probe-gate integration wording.
- Docs-only check: all 16 Markdown files have frontmatter; relative links/paths resolve; no implementation or tests exist yet.

## 2026-12-18 — Base repo setup (tooling and CI)

- Added `.editorconfig`, `.gitattributes`, `.gitignore`, tailored `SECURITY.md`, root `doc.go`, `AGENTS.md` tooling baseline, `Taskfile.yml` (pinned tools), `.golangci.yml` depguard rules, `tools/archtest` + tests, `tools/check_depguard.py`, docs link/coverage checkers, `.github` workflows (CI, vuln, CodeQL, dependency review, Scorecard), `setup-task` action, and Dependabot.
- Architecture rules: dependency rules keep core roots (`registry`, `hf`, `cache`, `verify`, `convert`, `model_spec`, `bundle`) stdlib/own-module only, adapters limited to public Linkport contract/ports and Quay runtime facade, and `cmd`/`tools` scoped.
- Local verification: task check passed (including 11 depguard smoke cases); task cover 89.5% (threshold 75.0%, tools/archtest only); task vuln clean; task docs:links passed (17 Markdown files + 7 checker tests).
- Status: docs-first scaffold plus base setup; implementation has not started.

## 2026-12-18 — Planning hierarchy, Order-0 alignment, and frontier follow-up fixes

- Added canonical root `ROADMAP.md` (D0–D4) and `TASKS.md`; kept `docs/planning/roadmap.md` as detailed narrative with D0–D4 IDs; planning Home/README link root files.
- Applied frontier audit findings: D0 defines `drydock-model/v1` types/validator/fixtures (no emission) with canonical `hash`/`artifact_path`/`artifacts[].digest`/`location` semantics, `provenance.digest` as optional source metadata, optional `variant`, stdlib-only core (`encoding/json` + `DisallowUnknownFields`), and a spec↔manifest↔descriptor mapping table; D3 handles emission/CLI/bundles.
- Task/blocker hygiene: fixtures under `<pkg>/testdata/` or in-package `_test.go`; new package roots require coreRoots/depguard smoke updates; `dd-source-pin-parser` owns cache layout, `dd-verify-fixture-baseline` consumes it and is blocked by source parser + `dd-model-spec-schema`.
- Updated examples/status: planned v1 wording, Drydock-owned artifact paths instead of Quay tree, drydock archtest comment fix, related repo/planned markers.
- Verification: `task check` passed; `task cover` 89.5% (threshold 75.0%); `task vuln` clean; `task docs:links` passed (19 Markdown files + 7 checker tests).
- Follow-up frontier verification (PASS): resolved remaining low nits (leftover cross-artifact path wording, drydock mapping table primary/non-primary digest semantics, open-question mapping scope). Re-ran `task check` and `task docs:links` (19 files + 7 tests) — passed.

## 2026-12-18 — Model source ports/adapters decision and plan

- Added ADR-0002 (accepted): source-agnostic `registry/` port; source adapters under `adapters/source/*` wired explicitly by composition roots; Hugging Face and local-mirror adapters in v1; proprietary/custom registries extend adapters without core or `drydock-model/v1` changes; raw static URL adapter requires explicit digest/size; closed-model API-only endpoints out of scope.
- Updated Drydock requirements (DD-REQ-001/007/008/013), roadmap D1/D4 scope, tasks `dd-source-pin-parser` (port + HF/local adapters + fake non-HF fixture), open questions, DICE alignment (`Q47`/`Q65`/`Q79` vendor-agnostic/heterogeneous custom sources), architecture overview/Home/README/AGENTS/quickstart, and ADR-0001 reference.
- Updated archtest coreRoots to remove top-level `hf` (source adapters live under `adapters/source/*`), keeping core stdlib/own-core and no adapter imports.
- Aligned Convoy manifest/requirements/overview/quickstart/Home/open-questions with Drydock source locators (proprietary/custom registries via Drydock adapters; closed APIs not Drydock artifacts), fixed stale `cv-offline-validate-cli` primary-artifact wording, and aligned coord external-component/edge-device model-source notes.
- Verification: Drydock `task check` passed (20 Markdown files + 7 checker tests, archtest/depguard smoke included); Convoy `task docs:links` passed (21 Markdown files + 7 tests); coord/convoy/drydock relative link scan found 0 missing links.
- Reviewer follow-up fixes: narrowed ADR-0002 to stdlib + `registry/` for source adapters (future third-party SDKs require explicit license-vetted dependency policy + gates); clarified adapter manifest-digest enforcement vs core `verify/` content checks; aligned pinned-tag/floating-ref wording; added D0 canonical spec fields including `source`/`model_id`/`version`/`format`/`quantization` and exact `models[].source` == spec `source` contract; added source-adapter archtest/depguard rules (registry-only) + smoke fixtures; updated ADR-0001/0002 status/date; aligned remaining HF-only wording.
- Re-verified: Drydock `task check` passed (14 depguard smoke cases including source-adapters allow/deny; archtest includes source adapter + top-level `hf` rejection; 20 Markdown files + 7 checker tests).

## 2026-12-18 — D0 `dd-model-spec-schema` implementation

- Added `model_spec/` stdlib-only `drydock-model/v1` types, strict `Decode` (`DisallowUnknownFields` + trailing-value rejection), validation, and fixtures under `model_spec/testdata/` (valid + unknown-field/schema/primary-digest/primary-path/duplicate-id/hash-format/missing-source/no-artifacts negatives).
- Validation covers canonical required fields (`schema_version`, `source`, `model_id`, `version`, `format`, `artifact_path`, `hash`, `provenance.source`), sha256 digest shape, unique artifact IDs, exact primary-artifact `location == artifact_path`/`digest == hash`, non-primary digest non-comparison, artifact size/metadata, and tokenizer/chat-template/license metadata.
- Removed `dd-model-spec-schema` from `TASKS.md`; D1 is active next.
- Verification: `task check` passed (14 depguard smoke cases, archtest, test -race, build, workflows, docs links 20 files + 7 tests); `task cover` 91.8% (threshold 75.0%).
- Reviewer follow-up fixes: switched strict decoding to stdlib `encoding/json/v2` (`RejectUnknownMembers`, case-sensitive/duplicate-key rejection), enforced lowercase canonical sha256 digests, primary artifact format/quantization agreement, duplicate-location rejection, added coverage/tests, and updated status docs/evidence. Re-verified `task check` passed (14 smoke cases, 20 docs + 7 tests) and `task cover` 92.1%.

## 2026-12-18 — D1 `dd-source-pin-parser` and `dd-verify-fixture-baseline` implementation

- Added `registry/`: source port (`Source`), canonical locator/file/resolved types, typed source errors, secret resolver interface, and explicit `Router` (no global adapter registry); fake non-HF adapter test proves extension without core changes.
- Added `adapters/source/hf/`: stdlib-only `hf://<org>/<repo>@<pinned-revision>` parser (refuses floating main/master/HEAD/latest), configurable Hub-compatible endpoint, injected secret-ref auth with safe errors, tag/short-SHA -> immutable commit resolution, LFS digest/file manifest, offset/ranged Open; httptest offline tests incl. auth/no-secret-leak.
- Added `adapters/source/local/`: offline `local://` directory mirror with deterministic file manifest/content digests and offset Open; traversal/missing/empty fail closed.
- Added `cache/`: `drydock-cache/v1` entries under `sources/<key>`, content-addressed `objects/sha256/...`, quota checks, atomic writes, object read/put verification, and `.partial` resume-offset hooks.
- Added `verify/`: verifies cached object hashes/sizes fail-closed, requires/checks `model.safetensors.index.json` weight_map/shard presence/size totals, extracts partial license/provenance config metadata, and ensures errors do not echo corrupt content/secrets; fixtures under `verify/testdata/`.
- Dependency compliance: source adapters import stdlib + `registry` only; core packages stdlib/own core only; archtest/depguard pass; no top-level `hf` package.
- Verification: `task check` passed (14 smoke cases, archtest, race tests, build, workflows, docs links 20 files + 7 tests); `task cover` 84.0% (threshold 75.0%). Removed completed D1 tasks; D2 next.

## 2026-12-18 — D2 `dd-inspect-artifacts` and `dd-variant-convert-boundary` implementation

- Added `inspect/`: stdlib-only `LoadDir`/`Inspect(fs.FS)`; requires/parses config.json, extracts model_type/architecture/vocab size/provenance; rejects vision/audio/video/multimodal configs/modalities; derives Tokenizer metadata from tokenizer_config.json/tokenizer.json + config vocab size; derives ChatTemplate from chat_template.jinja or tokenizer_config and fails on mismatch; extracts config/README frontmatter license; no overclaim when optional metadata missing. Fixtures under inspect/testdata; added inspect to archtest coreRoots.
- Added `convert/`: deterministic `SelectVariant` preferring existing GGUF, explicit format/quantization match; architecture matrix (llama/mistral/qwen2/gemma) rejecting multimodal/unknown; `PrepareGGUF` pinned Python `convert_hf_to_gguf.py` + `llama-quantize` command boundary with injectable `CommandRunner`, deterministic output paths, toolchain version report, fail-closed output/runner validation, no shell/network. Mock runner tests cover exact commands/failures.
- Updated statuses/roadmap/tasks/evidence; D2 complete, D3 active next.
- Verification: `task check` passed (14 smoke cases, archtest, race tests, build, workflows, docs links 21 files + 7 tests); `task cover` 85.0% (threshold 75.0%).

## 2026-12-18 — D3 `dd-spec-emission` and `dd-cli-offline` implementation

- Added stdlib-only `emit/`: emits validated `drydock-model/v1` specs from prepared artifacts with sha256/size artifact metadata, inspect-derived tokenizer/chat-template/license/provenance, strict model_spec validation, deterministic JSON atomic write; added to archtest coreRoots.
- Added `bundle/`: deterministic uncompressed tar bundle (`spec.json` + `artifacts/<id>`, normalized headers) with digest-verified create/verify and fail-closed tamper/missing checks.
- Added `cmd/drydock`: explicit HF/local source router wiring; `resolve`, `fetch` (cache objects/entry), `prepare` (offline local existing-GGUF + inspect metadata -> emitted spec), `verify` (spec/artifacts or bundle), `bundle`, `version`; flags after positionals supported; exit codes 0/1/2.
- Added emit/bundle/CLI workflow tests; offline temp fixture exercises resolve->fetch->prepare->verify->bundle->verify. Remaining D3 task `dd-convoy-e2e-integration` added (cross-repo emitted-spec Convoy fixture + bundle retention/rollback).
- Verification: `task check` passed (14 smoke cases, archtest, race tests, build, workflows, docs links 21 files + 7 tests); `task cover` 81.5% (threshold 75.0%).

## 2026-12-18 — D3 completion (`dd-convoy-e2e-integration`)

- Added `bundle.Retain` deterministic retention (newest N by modtime/name) and rollback-safety test proving failed `Create` does not clobber an existing bundle; CLI `bundle --retain N` wires retention.
- Cross-repo offline validation: ran `cmd/drydock prepare` on a local mirror fixture (emitted `spec.json` + `model.gguf`), then ran Convoy `validate --config` against a manifest referencing the emitted spec/artifact; Convoy returned `valid:true` (exit 0), confirming emitted spec/descriptor/path/hash/source agreement on the conv MVP path.
- Removed completed D3 tasks; ROADMAP marks D3 complete and D4 active next (including standalone private-source credentials).
- Verification: `task check` passed (14 smoke cases, archtest, race tests, build, workflows, docs links 21 files + 7 tests); `task cover` ~81% (threshold 75.0%).

## 2026-12-18 — D4 `dd-standalone-credentials-and-fetch` implementation

- CLI credentials: `--credential-ref` wired to `registry.SecretResolver`; `env:NAME` and permission-checked `file:PATH` resolvers; unsupported schemes fail closed; tokens never logged/spec/cache/bundle (test asserts no token in output).
- Streaming/resumable cache: `cache.Store.DownloadObject` (range opener, `.partial` resume offset, expected size/digest verify, atomic commit), `ObjectSize`, and read-only `EntryFS` over cache entries.
- CLI fetch streams LFS digests with resume; CLI prepare supports fetched HF/private HF-compatible cache entries (select existing GGUF, stream object to output, inspect metadata via `EntryFS`, emit spec with cache-derived metadata).
- Tests: cache download resume/error/EntryFS; private HF-compatible httptest auth fetch→prepare→verify workflow with token redaction; credential resolver env/file/permission tests; quickstart docs standalone private registry flow.
- Verification: `task check` passed (14 smoke cases, archtest, race tests, build, workflows, docs links 21 files + 7 tests); `task cover` 81.4% (threshold 75.0%).

## 2026-12-18 — D4 `dd-http-static-source-adapter` implementation

- Added `adapters/source/http`: static `https://host/path#sha256=<64-hex>&size=<bytes>` source adapter; requires explicit lowercase digest and non-negative size, rejects http/userinfo/query/extra fragment keys; no network Resolve manifest; ranged Open with status mapping; stdlib + registry only.
- Wired adapter into default CLI router; TLS httptest tests cover parse/floating/missing digest/offset/status errors; `task check` and docs links pass; coverage 81.6%.
- Documented deferred D4 items requested: installable binary/user-PATH distribution and SSH-key/SSH-agent private-platform auth (ROADMAP D4, DD-REQ-014/015, architecture/open-questions/quickstart); not implemented yet.

## 2026-12-19 — Non-PASO audit remediation (`dd-audit-streaming-download-cache`, `dd-audit-conversion-supply-chain`)

- Streaming/bounded artifact handling: `cache.PutObjectFrom` streams to unique `os.CreateTemp` temp files with hash tee, incremental quota reservations, fsync + atomic rename + directory sync; `DownloadObject` streams partial/resume with correct partial/quota accounting, per-digest serialization, ctx-aware copies, existing-object hash verification, and poison/oversize partial reset. `bundle.CreateContext`/`VerifyContext` stream artifact/tar entries with bounded spec/tar caps, unique temp/fsync/atomic commit, deterministic output, duplicate/size/entry negative checks; `verify.CacheContext`/`HashFile` hash in a bounded worker pool with pooled 1 MiB buffers, context cancellation, and deterministic index-ordered errors; CLI verify/fetch/prepare/bundle stream artifacts/metadata (no whole-object `os.ReadFile`/`io.ReadAll`), with bounded spec reads.
- HTTP timeouts: HF and static-HTTP adapters replace whole-response `http.Client.Timeout` with `ResponseHeaderTimeout` on transport plus per-read idle deadline wrapper; tests cover header timeout, slow-progress streaming not truncated, stalled-body timeout, and auth/digest/redaction preservation.
- Cache hardening tests: concurrent same-digest downloads/puts serialized without corrupt/temp leftovers; concurrent different-digest quota accounting; incremental quota (no per-op tree walk), resume/unknown-size/oversize-partial/empty-object quota tests; large 16 MiB synthetic `PutObjectFrom` bounded-allocation test; `BenchmarkPutObjectFromStreaming`/`BenchmarkCheckQuotaIncremental`; parallel verify deterministic error ordering + `BenchmarkCacheVerify`.
- Conversion/supply-chain: `convert.Toolchain` requires lowercase sha256 digests for convert script and quantize binary plus version; `PrepareGGUF` verifies tool availability/digests, rejects leading-dash/control/unsupported quantization arguments, runs minimal allowlisted env (no inherited secret env), cleans `converted.gguf`/failed output; CLI `prepare` wires conversion with explicit `--toolchain-*` flags and tested fixture scripts (digest mismatch fail-closed, option injection, cleanup). `model_spec` requires tokenizer/chat-template digests; `inspect` computes them; `emit` includes existing config/tokenizer/chat-template/model-card files as digest-pinned artifacts copied by prepare and verified in bundles. HF endpoints require HTTPS unless explicit `--allow-insecure-http`/`AllowInsecureHTTP` opt-in; resolved immutable commits must be 40-hex; negatives added. Docs document unsigned spec/bundle non-claim and Convoy caveat (declared-value validation only, C3/queued status not delivered).
- Updated requirements/open-questions/roadmap/quickstart/architecture/README/AGENTS/Home/TASKS; removed both completed task blocks per policy.
- Verification: `GOTOOLCHAIN=go1.27.5 task check` passed (fmt:check, tidy:check, vet, lint, 14 depguard smoke cases, archtest, test -race shuffle, build, actionlint, 21 Markdown files + 7 link-checker tests); `GOTOOLCHAIN=go1.27.5 task test:race` passed; `GOTOOLCHAIN=go1.27.5 task cover` passed (coverage 78.5%, threshold 75.0%); `GOTOOLCHAIN=go1.27.5 task vuln` passed (no vulnerabilities found); `GOTOOLCHAIN=go1.27.5 task docs:links` passed; `go test ./cache ./verify -run '^$' -bench . -benchtime=1x` passed.
