# Changelog

All notable changes to **LLM Release Gate** are documented in this file.

## [0.2.0] - 2026-12-06

### Added
- Native `bundle-identity/v1` manifest validation (`--bundle-manifest`) using RFC 8785 (JCS) canonicalization and automatic `candidate.metadata.model_bundle_id` binding.
- Evaluation-time **DSSE v1.0 / in-toto Statement v1** cryptographic attestation signing (`--signing-key`, `--signing-key-id`, `--attestation-output`) supporting Ed25519, ECDSA (P-256 / P-384 / P-521), and RSA PEM keys.
- MIT `LICENSE` file and inclusion of `LICENSE` inside cross-platform release archives.
- Unit and end-to-end test coverage for bundle-manifest binding, PEM key validation, and DSSE signature verification.

### Fixed
- Pre-flight PEM private key validation in `llm-release-gate run` so malformed `--signing-key` files fail fast with exit code `2` before any model call.
- Enforcement of `provider.requireApiKey: true` during `CandidateConfig` validation when `provider.apiKeyEnv` is omitted.
- Cross-platform `sha256sum` fallback in `scripts/package-release.sh`, `dist/` cleanup in `make clean`, case-insensitive `.json` handling in `ResolveAttestationOutputPath`, and corrected checksum verification command in `README.md`.

### Security
- Upgraded Go toolchain to `go 1.27.4` in `go.mod` and GitHub Actions workflows, resolving `net/http` standard library advisory `GO-2026-6859` (`govulncheck ./...` reports `0` vulnerabilities).

## [0.1.0] - 2026-10-30

### Added
- Product positioning and ecosystem gap analysis (`docs/product-positioning.md`).
- Versioned configuration contract (`llm-release-gate/v1`) for `EvaluationSuite` and `CandidateConfig` with strict unknown-field rejection and SHA-256 digest computation.
- Dataset JSONL loader with line-number error reporting, duplicate case ID detection, and pre-flight assertion/schema validation.
- Deterministic grader engine (`v1.0.0`) supporting `exact-match`, `contains` (`required-content`), `not-contains` (`forbidden-content`), `json-valid`, and `json-schema` (Draft 2020-12 / Draft-07 subset).
- Provider abstraction with offline deterministic `fake` provider and `openai-compatible` HTTP chat-completions adapter (bounded response size, context timeouts, error classification, and secret redaction).
- Observation-based metrics aggregator preserving nullability for unavailable measurements and computing `min`, `max`, `mean`, `p50`, and `p95` latencies.
- Baseline compatibility and regression comparator verifying suite, dataset, grader, sample count, and execution profile comparability.
- Release policy engine and exit code contract (`0`..`4`) separating `GateStatus` (`PASS`, `FAIL`, `BLOCKED`, `NOT_RUN`), `EvidenceQuality` (`COMPLETE`, `LIMITED`), and `ComparisonStatus` (`COMPARABLE`, `NOT_COMPARABLE`, `NOT_APPLICABLE`).
- Promptfoo `v3` JSON ingestion adapter (`ingest --source promptfoo`) preserving source provenance and surfacing unmapped fields.
- Dual-format report generation (`report.json` and `report.md`) and JSON Schemas in `schemas/`.
- Build provenance and version metadata (`internal/result/version.go`) supporting `-ldflags` injection (`ToolVersion`, `GitCommit`, `BuildDate`, `BuildType`) and `llm-release-gate version --json`.
- Subcommand `--help` and `help <subcommand>` support across `validate`, `run`, `compare`, `ingest`, and `version` with exit code `0`.
- Pre-flight output path conflict validation (`evidence.ValidateOutputPath`) preventing accidental directory/file collisions before model execution.
- Complete **Example B — Baseline Regression Qualification** (`examples/baseline-regression/`) alongside **Example A — Offline Evaluation** (`examples/basic/`).
- Cross-platform release packaging script (`scripts/package-release.sh`), `make release-artifacts` target, and GitHub Actions workflows (`.github/workflows/ci.yml`, `.github/workflows/release.yml`, `.github/workflows/live-endpoint.yml`).

### Security
- Pinned Go toolchain to `go 1.27.3` in `go.mod` and GitHub Actions workflows, resolving `crypto/x509` standard library advisory `GO-2026-6809` (`govulncheck ./...` reports `No vulnerabilities found.`).
