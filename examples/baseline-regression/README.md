# Example B — Baseline Regression Qualification (`examples/baseline-regression`)

This example demonstrates how **LLM Release Gate** verifies baseline comparability and enforces quality and latency regression rules against an approved baseline report using synthetic data.

## Files

- `suite.yaml` — Defines `order-triage-regression-suite` (`v1.0.0`) with regression rules (`maxPassRateDrop: 0.0`, `maxErrorRateIncrease: 0.0`, `maxLatencyP95IncreasePercent: 20.0`, `maxLatencyMeanIncreasePercent: 20.0`).
- `cases.jsonl` — 4 synthetic order-triage test cases (`triage-json-001`, `triage-json-002`, `policy-summary-003`, `route-queue-004`).
- `baseline-candidate.yaml` — The baseline model configuration (`triage-model-v1.0`, mean latency `30.00 ms`, p95 latency `35.40 ms`).
- `baselines/approved.json` & `baselines/approved.md` — Pre-generated approved baseline report artifact.
- `candidate-pass.yaml` — Upgraded model (`triage-model-v1.1`) that maintains `100%` pass rate and improves latency (`mean: 28.75 ms`, `p95: 34.40 ms` -> **`PASS`, exit code `0`**).
- `candidate-fail-latency.yaml` — Unoptimized model (`triage-model-v1.1-unoptimized`) that passes all content assertions (`100%` pass rate) and stays below the absolute ceiling (`500 ms`), but regresses latency by `+151.67%` mean and `+150.85%` p95 relative to the baseline -> **`FAIL`, exit code `1`**.

## Step-by-Step Commands

### 1. Validate the Regression Suite, Candidate, and Approved Baseline

```bash
./bin/llm-release-gate validate \
  --suite examples/baseline-regression/suite.yaml \
  --candidate examples/baseline-regression/candidate-pass.yaml \
  --baseline examples/baseline-regression/baselines/approved.json
```

### 2. Evaluate Passing Candidate Against Baseline (Exit Code `0`)

```bash
./bin/llm-release-gate run \
  --suite examples/baseline-regression/suite.yaml \
  --candidate examples/baseline-regression/candidate-pass.yaml \
  --baseline examples/baseline-regression/baselines/approved.json \
  --output artifacts/example-b/pass/
```

### 3. Evaluate Regressed Candidate Against Baseline (Exit Code `1`)

```bash
./bin/llm-release-gate run \
  --suite examples/baseline-regression/suite.yaml \
  --candidate examples/baseline-regression/candidate-fail-latency.yaml \
  --baseline examples/baseline-regression/baselines/approved.json \
  --output artifacts/example-b/fail-latency/
```

### 4. Compare Two Existing Reports Offline (Zero Model Calls)

```bash
./bin/llm-release-gate compare \
  --baseline examples/baseline-regression/baselines/approved.json \
  --candidate artifacts/example-b/fail-latency/report.json \
  --suite examples/baseline-regression/suite.yaml \
  --output artifacts/example-b/offline-compare/
```
