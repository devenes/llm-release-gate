# Architecture & Responsibility Boundaries

## 1. Design Philosophy

LLM Release Gate is structured as a single-binary, CLI-first Go application with strict separation of concerns between transport execution, deterministic assertion grading, statistical aggregation, baseline comparability verification, release-policy evaluation, and report rendering.

```mermaid
flowchart LR
    CLI["internal/cli"] --> CFG["internal/config & internal/dataset"]
    CLI --> EVAL["internal/evaluation"]
    CLI --> CMP["internal/baseline"]
    CLI --> PF["internal/evaluator/promptfoo"]
    EVAL --> NAT["internal/evaluator/native"]
    NAT --> PROV["internal/provider (fake | openaicompat)"]
    NAT --> GRD["internal/grader"]
    EVAL --> MET["internal/metrics"]
    EVAL --> CMP
    EVAL --> POL["internal/policy"]
    PF --> MET
    PF --> POL
    POL --> RES["internal/result.Report"]
    RES --> EVID["internal/evidence (JSON + Markdown)"]
```

---

## 2. Component Responsibility Boundaries

### Provider Adapter (`internal/provider`, `internal/provider/fake`, `internal/provider/openaicompat`)
- **Responsibilities:** Invokes a configured endpoint (`Invoke(ctx, Request) -> (Response, *ExecutionError)`), normalizes response content and provider-reported token usage, measures end-to-end request latency in milliseconds, enforces response body size limits (`maxResponseBytes`), redacts credentials from transport errors, and classifies failures (`timeout`, `canceled`, `auth`, `rate_limit`, `http_4xx`, `http_5xx`, `connection`, `malformed_response`, `missing_content`, `response_too_large`).
- **Explicit Non-Responsibilities:** Never evaluates assertions, never aggregates statistics, and never decides whether a release passes.

### Deterministic Grader Engine (`internal/grader`)
- **Responsibilities:** Validates assertion definitions and JSON Schema syntax before execution (`ValidateAssertion`, `ValidateSchemaDefinition`) and checks candidate output strings against explicit assertions (`exact-match`, `contains` / `required-content`, `not-contains` / `forbidden-content`, `json-valid`, `json-schema`).
- **Explicit Non-Responsibilities:** Never invokes a secondary judge model, never performs network calls, and never applies suite-level release policy.

### Metrics Aggregator (`internal/metrics`)
- **Responsibilities:** Aggregates case execution counts (`TotalPlannedCases`, `ExecutedCases`, `PassedCases`, `FailedCases`, `ErroredCases`, `TimeoutCases`, `SkippedCases`, `NotRunCases`), computes pass/error/timeout ratios when `ExecutedCases > 0`, and summarizes observed latencies (`min`, `max`, `mean`, `p50`, `p95`) with sample counts and `"ms"` units.
- **Explicit Non-Responsibilities:** Never substitutes numeric `0` for unavailable metrics (uses `nil` pointers serialized as `null`) and never invents percentiles when raw observations are absent.

### Baseline Comparator (`internal/baseline`)
- **Responsibilities:** Verifies whether a baseline report and candidate report share compatible schema versions, suite name/version, dataset SHA-256 digest, case count, grader identities/versions, and complete evidence (`QualityComparable`). Separately evaluates whether execution mode, concurrency, repetitions, environment, and endpoint routing permit valid latency comparison (`PerformanceComparable`). Computes absolute deltas and mathematically valid relative percentage deltas.
- **Explicit Non-Responsibilities:** Never silently ignores incompatible fields or zero baselines.

### Release Policy Engine (`internal/policy`)
- **Responsibilities:** Evaluates aggregated metrics, evidence completeness, assertion outcomes, performance ceilings, and baseline deltas against the suite's `PolicyConfig` to produce `GateStatus` (`PASS`, `FAIL`, `BLOCKED`, `NOT_RUN`), `EvidenceQuality` (`COMPLETE`, `LIMITED`), `ComparisonStatus` (`COMPARABLE`, `NOT_COMPARABLE`, `NOT_APPLICABLE`), structured `DecisionReasons`, `Warnings`, and deterministic process exit codes (`0`, `1`, `3`).

### Evidence & Report Generators (`internal/evidence`, `internal/report/json`, `internal/report/markdown`)
- **Responsibilities:** Validates the `result.Report` contract invariants (`Report.Validate()`), checks that no secret patterns appear in rendered outputs, writes `report.json` and `report.md`, and records the SHA-256 content digest of generated artifacts.
- **Explicit Non-Responsibilities:** The Markdown renderer strictly formats the existing `result.Report` fields and never independently recalculates or contradicts the gate status.

---

## 3. Repository & Package Layout

```text
cmd/
  llm-release-gate/       # CLI entrypoint (signal handling & exit code propagation)
internal/
  cli/                    # Command flags, execution flow, and 10-scenario E2E suite
  config/                 # Strict YAML suite & candidate validation, SHA-256 digests, secret redaction
  dataset/                # JSONL dataset loader and pre-flight grader/schema validation
  provider/               # Normalized Provider interface (Request / Response / ExecutionError)
    fake/                 # Deterministic offline provider for testing & CI verification
    openaicompat/         # OpenAI-compatible HTTP chat-completions adapter
  evaluator/
    native/               # Native deterministic evaluation runner (warmups, repetitions, grading)
    promptfoo/            # Promptfoo v3 JSON ingestion and normalization adapter
  grader/                 # Deterministic graders and Draft 2020-12 / Draft-07 JSON Schema validator
  result/                 # Versioned report contract (llm-release-gate.report/v1) and exit code mapping
  evaluation/             # Orchestration connecting provider, grader, metrics, baseline, and policy
  metrics/                # Observation aggregation and percentile calculation (min, max, mean, p50, p95)
  baseline/               # Baseline comparability verification and delta calculation
  policy/                 # Release policy evaluation state machine
  evidence/               # Artifact bundle management, RFC 8785 bundle-manifest verification, and DSSE v1.0 attestation signing
  report/
    json/                 # Validated JSON report renderer
    markdown/             # Human-readable Markdown report renderer
schemas/                  # JSON Schema definitions for reports, suites, candidates, and datasets
examples/
  basic/                  # Working sample suite, dataset, candidates, and approved baseline
  baseline-regression/    # Baseline regression qualification example (pass and latency-regression candidates)
scripts/                  # Cross-platform release packaging script (package-release.sh)
testdata/promptfoo/       # Sanitized Promptfoo v3 and unsupported v2 test fixtures
docs/                     # Architecture, configuration, methodology, security, and CI documentation
.github/workflows/        # Offline CI, cross-platform release packaging, and manual live-endpoint workflows
```
