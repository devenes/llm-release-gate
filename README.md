# LLM Release Gate

**LLM Release Gate** is a Go-native, evaluator-independent release qualification CLI and deterministic evaluation layer for LLM prompts, model upgrades, LoRA adapters, and AI application configurations.

Its central operational question is:

> **Does the available evaluation evidence justify allowing this candidate version to proceed to release?**

---

## Why LLM Release Gate?

Established evaluation tools (such as Promptfoo, DeepEval, and EleutherAI `lm-evaluation-harness`) focus on running prompts or academic benchmarks. **LLM Release Gate** focuses on the **release qualification boundary** in CI/CD pipelines:

- **Versioned Result Contract (`llm-release-gate.report/v1`):** Machine-readable JSON and human-readable Markdown generated from a single validated decision struct.
- **Explicit Evidence Completeness (`COMPLETE` vs `LIMITED`):** Missing, skipped, or errored required model requests can never silently become `PASS`.
- **Strict Baseline Comparability:** Verifies suite identity, SHA-256 dataset digest, grader compatibility, sample counts, and execution profile comparability before calculating regression deltas.
- **Null-Safe Metric Semantics:** Unavailable metrics are serialized as `null` (`N/A (unavailable)` in Markdown), never substituted with numeric `0`.
- **Deterministic Offline Engine + External Ingestion:** Runs deterministic evaluations locally (`fake` provider or `openai-compatible` HTTP chat-completions endpoint) and normalizes external Promptfoo `v3` outputs (`ingest --source promptfoo`).
- **Predictable Process Exit Codes (`0`..`4`):** Separates passed gates (`0`), quality/policy failures (`1`), invalid configurations (`2`), blocked/incomplete evidence (`3`), and unexpected internal errors (`4`).

---

## Process Exit Code Contract

| Exit Code | Gate Status | Meaning |
|---:|---|---|
| `0` | `PASS` | All required assertions, policy thresholds, and baseline regression checks passed with `COMPLETE` evidence. |
| `1` | `FAIL` | One or more required assertions, quality/latency thresholds, or regression rules failed. |
| `2` | _(N/A)_ | Invalid CLI arguments, YAML/JSONL configuration, JSON Schema definition, or unsupported external input schema. Validated before any model call. |
| `3` | `BLOCKED` / `NOT_RUN` | Required evidence is incomplete (`LIMITED`), minimum sample count was not met, baseline is `NOT_COMPARABLE`, or evaluation was not executed. |
| `4` | _(Internal)_ | Unexpected internal or filesystem artifact error. |

---

## Quick Start

### 1. Build

```bash
make build
```

### 2. Validate a Suite, Dataset, Candidate, and Baseline

```bash
./bin/llm-release-gate validate \
  --suite examples/basic/suite.yaml \
  --candidate examples/basic/candidate.yaml \
  --baseline examples/basic/baselines/approved.json
```

### 3. Run an Evaluation Gate (with Optional Baseline Comparison)

```bash
./bin/llm-release-gate run \
  --suite examples/basic/suite.yaml \
  --candidate examples/basic/candidate.yaml \
  --baseline examples/basic/baselines/approved.json \
  --output artifacts/evaluation/
```

### 4. Compare Existing Baseline and Candidate Reports Offline

```bash
./bin/llm-release-gate compare \
  --baseline examples/basic/baselines/approved.json \
  --candidate artifacts/evaluation/report.json \
  --suite examples/basic/suite.yaml \
  --output artifacts/comparison/
```

### 5. Ingest External Promptfoo (`v3`) Results

```bash
./bin/llm-release-gate ingest \
  --source promptfoo \
  --input testdata/promptfoo/valid-v3.json \
  --output artifacts/promptfoo-normalized/
```

---

## Repository Layout

```text
cmd/
  llm-release-gate/       # CLI entrypoint
internal/
  cli/                    # Command parsing, execution flow, and E2E tests
  config/                 # YAML suite & candidate validation, SHA-256 digests, secret redaction
  dataset/                # JSONL dataset loader and pre-flight grader/schema validation
  provider/               # Provider interface
    fake/                 # Deterministic offline provider for testing
    openaicompat/         # OpenAI-compatible HTTP chat-completions adapter
  evaluator/
    native/               # Native deterministic evaluation runner
    promptfoo/            # Promptfoo v3 JSON ingestion and normalization adapter
  grader/                 # Deterministic graders and JSON Schema validator
  result/                 # Versioned report contract, statuses, and exit code mapping
  evaluation/             # Orchestration connecting provider, grader, metrics, baseline, and policy
  metrics/                # Observation aggregation and percentile calculation
  baseline/               # Baseline comparability verification and delta calculation
  policy/                 # Release policy evaluation engine
  evidence/               # Artifact bundle management and SHA-256 checksums
  report/
    json/                 # Validated JSON report renderer
    markdown/             # Markdown report renderer
schemas/                  # JSON Schema definitions for reports, suites, candidates, and datasets
examples/basic/           # Working sample suite, dataset, candidates, and approved baseline
testdata/promptfoo/       # Sanitized Promptfoo v3 and unsupported v2 test fixtures
docs/                     # Architecture, configuration, methodology, security, and CI documentation
```

---

## Documentation

- [Product Positioning & Phase 0 Validation](docs/product-positioning.md)
- [Architecture & Responsibility Boundaries](docs/architecture.md)
- [Configuration & Dataset Contract](docs/configuration.md)
- [Evaluation & Baseline Regression Methodology](docs/evaluation-methodology.md)
- [Security, Privacy & Secret Handling](docs/security.md)
- [CI/CD Integration Guide](docs/ci-integration.md)
- [Changelog](CHANGELOG.md)
