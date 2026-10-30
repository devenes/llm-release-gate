# Changelog

All notable changes to **LLM Release Gate** are documented in this file.

## [0.1.0-rc.1] - 2026-10-30

### Added
- Build provenance and version metadata (`internal/result/version.go`) supporting `-ldflags` injection (`ToolVersion`, `GitCommit`, `BuildDate`, `BuildType`) and `runtime/debug.ReadBuildInfo` fallback, plus `llm-release-gate version --json`.
- Subcommand `--help` and `help <subcommand>` support across `validate`, `run`, `compare`, `ingest`, and `version` with exit code `0`.
- Pre-flight output path conflict validation (`evidence.ValidateOutputPath`) preventing accidental directory/file collisions before model execution.
- Complete **Example B — Baseline Regression Qualification** (`examples/baseline-regression/`) alongside **Example A — Offline Evaluation** (`examples/basic/`).
- Cross-platform release packaging script (`scripts/package-release.sh`), `make release-artifacts` target, and GitHub Actions release packaging workflow (`.github/workflows/release.yml`) generating binaries, archives, `SHA256SUMS`, and `manifest.json` for `darwin/arm64`, `darwin/amd64`, `linux/amd64`, `linux/arm64`, and `windows/amd64`.

### Security
- Pinned Go toolchain to `go 1.27.3` in `go.mod` and GitHub Actions workflows, resolving `crypto/x509` standard library advisory `GO-2026-6809` (`govulncheck ./...` reports `No vulnerabilities found.`).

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
