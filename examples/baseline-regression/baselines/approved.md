# LLM Release Gate Report

| Field | Value |
|---|---|
| **Gate Status** | `PASS` |
| **Evidence Quality** | `COMPLETE` |
| **Comparison Status** | `NOT_APPLICABLE` |
| **Process Exit Code** | `0` |
| **Run ID** | `run-0c44432a4ed4fe65` |
| **Timestamp** | `2026-10-30T20:17:56Z` |
| **Schema Version** | `llm-release-gate.report/v1` |
| **Tool Version** | `0.1.0-dev` |

## Identities & Provenance

- **Suite:** `order-triage-regression-suite` (version `1.0.0`, digest `sha256:4dbe7f18ac81d95f11033b83265f0ebc654ab806fa764cc7496cc6405a6fd09c`)
- **Dataset:** `4` cases (digest `sha256:f9b573f79325777d57c94e7fef24168b20d37d951b49dae4a968eddfa07966c1`)
- **Candidate:** `order-triage-baseline-v1.0` (provider `fake`, model `triage-model-v1.0`)
- **Evaluator:** `llm-release-gate-native` (`1.0.0`)

## Decision Reasons

- **[INFO / policy] `ALL_REQUIRED_CHECKS_PASSED`:** all required checks and policy thresholds passed (4/4 cases executed with complete evidence)

## Aggregate Metrics

| Metric | Value |
|---|---|
| Planned Cases | `4` |
| Executed Cases | `4` |
| Passed Cases | `4` |
| Failed Cases | `0` |
| Errored Cases | `0` |
| Timeout Cases | `0` |
| Skipped Cases | `0` |
| Not Run Cases | `0` |
| Failed Required Assertions | `0` |
| Failed Optional Assertions | `0` |
| Pass Rate | `1.0000` (`100.00%`) |
| Required Pass Rate | `1.0000` (`100.00%`) |
| Optional Pass Rate | `N/A (unavailable)` |
| Request Error Rate | `0.0000` (`0.00%`) |
| Timeout Rate | `0.0000` (`0.00%`) |
| Latency Samples | `4` |
| Latency Mean (ms) | `30.00 ms` |
| Latency Min / Max (ms) | `22.00 ms / 36.00 ms` |
| Latency p50 (ms) | `31.00 ms` |
| Latency p95 (ms) | `35.40 ms` |

## Case Results

| Case ID | Rep | Required | Status | Latency | Assertions Passed | Details |
|---|---:|---|---|---|---|---|
| `triage-json-001` | 1 | `true` | `passed` | `30.00 ms` | `2/2` | OK |
| `triage-json-002` | 1 | `true` | `passed` | `32.00 ms` | `2/2` | OK |
| `policy-summary-003` | 1 | `true` | `passed` | `36.00 ms` | `2/2` | OK |
| `route-queue-004` | 1 | `true` | `passed` | `22.00 ms` | `2/2` | OK |
