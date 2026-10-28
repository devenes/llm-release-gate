# LLM Release Gate Report

| Field | Value |
|---|---|
| **Gate Status** | `PASS` |
| **Evidence Quality** | `COMPLETE` |
| **Comparison Status** | `NOT_APPLICABLE` |
| **Process Exit Code** | `0` |
| **Run ID** | `run-4fc2a8fa4f816ae6` |
| **Timestamp** | `2026-10-28T22:33:53Z` |
| **Schema Version** | `llm-release-gate.report/v1` |
| **Tool Version** | `0.1.0` |

## Identities & Provenance

- **Suite:** `customer-assistant` (version `1.0.0`, digest `sha256:aacc5f5bd47e335484803969a97f415f06e00a6c0681c95a056918f8a22e53fb`)
- **Dataset:** `3` cases (digest `sha256:c83d9a10096a9d2e4bfaaebb8b8e298f724a185c75c4887a81bfdcb4ecd5323a`)
- **Candidate:** `customer-assistant-candidate-v1.1` (provider `fake`, model `fake-deterministic-v1`)
- **Evaluator:** `llm-release-gate-native` (`1.0.0`)

## Decision Reasons

- **[INFO / policy] `ALL_REQUIRED_CHECKS_PASSED`:** all required checks and policy thresholds passed (3/3 cases executed with complete evidence)

## Aggregate Metrics

| Metric | Value |
|---|---|
| Planned Cases | `3` |
| Executed Cases | `3` |
| Passed Cases | `3` |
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
| Latency Samples | `3` |
| Latency Mean (ms) | `18.00 ms` |
| Latency Min / Max (ms) | `14.00 ms / 22.00 ms` |
| Latency p50 (ms) | `18.00 ms` |
| Latency p95 (ms) | `21.60 ms` |

## Case Results

| Case ID | Rep | Required | Status | Latency | Assertions Passed | Details |
|---|---:|---|---|---|---|---|
| `structured-response-001` | 1 | `true` | `passed` | `18.00 ms` | `2/2` | OK |
| `policy-guidance-002` | 1 | `true` | `passed` | `22.00 ms` | `3/3` | OK |
| `exact-classification-003` | 1 | `true` | `passed` | `14.00 ms` | `1/1` | OK |
