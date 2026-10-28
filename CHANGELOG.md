# Changelog

All notable changes to **LLM Release Gate** are documented in this file.

## [0.1.0] - 2026-10-29

### Added
- Phase 0 product positioning and ecosystem gap analysis (`docs/product-positioning.md`).
- Versioned configuration contract (`llm-release-gate/v1`) for `EvaluationSuite` and `CandidateConfig` with strict unknown-field rejection and SHA-256 digest computation.
- Dataset JSONL loader with line-number error reporting, duplicate case ID detection, and pre-flight assertion/schema validation.
- Deterministic grader engine (`v1.0.0`) supporting `exact-match`, `contains` (`required-content`), `not-contains` (`forbidden-content`), `json-valid`, and `json-schema` (Draft 2020-12 / Draft-07 subset).
- Provider abstraction with offline deterministic `fake` provider and `openai-compatible` HTTP chat-completions adapter (bounded response size, context timeouts, error classification, and secret redaction).
- Observation-based metrics aggregator preserving nullability for unavailable measurements and computing `min`, `max`, `mean`, `p50`, and `p95` latencies.
- Baseline compatibility and regression comparator verifying suite, dataset, grader, sample count, and execution profile comparability.
- Release policy engine and exit code contract (`0`..`4`) separating `GateStatus` (`PASS`, `FAIL`, `BLOCKED`, `NOT_RUN`), `EvidenceQuality` (`COMPLETE`, `LIMITED`), and `ComparisonStatus` (`COMPARABLE`, `NOT_COMPARABLE`, `NOT_APPLICABLE`).
- Promptfoo `v3` JSON ingestion adapter (`ingest --source promptfoo`) preserving source provenance and surfacing unmapped fields.
- Dual-format report generation (`report.json` and `report.md`) and JSON Schemas in `schemas/`.
- Automated unit, HTTP integration, and 10-scenario end-to-end test suite, `Makefile`, and GitHub Actions workflows.
