# Evaluation & Baseline Regression Methodology

## 1. Release Decision State Machine

LLM Release Gate separates the **Gate Decision (`gateStatus`)**, **Evidence Quality (`evidenceQuality`)**, **Baseline Comparison Status (`comparisonStatus`)**, and **Process Exit Code (`exitCode`)**:

- **`GateStatus`:**
  - `PASS`: Every required check, threshold, and applicable baseline regression rule succeeded, and `evidenceQuality == COMPLETE`.
  - `FAIL`: At least one required assertion failed, a configured quality/performance threshold was violated, or a baseline regression limit was exceeded.
  - `BLOCKED`: Required evidence is incomplete (`evidenceQuality == LIMITED`), required model calls failed with transport/provider errors under `onIncomplete: block`, minimum sample count (`minSamples`) was not met, or a required baseline comparison was `NOT_COMPARABLE`.
  - `NOT_RUN`: Zero evaluation cases were executed (`execution.mode == "not_run"` or `executedCases == 0`).

- **`EvidenceQuality`:**
  - `COMPLETE`: All planned required cases were executed and graded without transport errors, and `minSamples` (when configured) was satisfied.
  - `LIMITED`: Any required case was skipped, not run, or errored at the provider layer, or required metrics/baselines were unavailable. `LIMITED` evidence can never produce `PASS` or exit code `0`.

---

## 2. Metrics Aggregation & Percentile Calculation

1. **Nullability of Unavailable Measurements:**
   - When `executedCases == 0`, `passRate`, `requiredPassRate`, `requestErrorRate`, and `timeoutRate` are `null`.
   - When no latency observations exist, `latency` is `null`.
   - When `TTFT` (Time To First Token) is not measured, `ttft` is omitted/`null`.
   - When token usage is not reported by the provider, token usage fields are omitted/`null` rather than fabricated or estimated.

2. **Latency Percentiles (`p50`, `p95`):**
   - Computed directly from the sorted slice of actual recorded case latencies (`[0..N-1]`) using linear interpolation (`pos = p * (N - 1)`), accompanied by `sampleCount: N` and `unit: "ms"`.
   - Percentiles are never approximated from an already aggregated mean.

---

## 3. Baseline Compatibility Verification

Before computing any regression deltas between a baseline report and a candidate report, `internal/baseline.Compare` verifies:

1. **Quality Comparability (`qualityComparable`):**
   - Both reports use `schemaVersion: llm-release-gate.report/v1`.
   - `suite.name` and `suite.version` match.
   - `dataset.digest` and `dataset.caseCount` match.
   - `graders` (grader types and versions) match.
   - Baseline `evidenceQuality` is `COMPLETE`.
   - `totalPlannedCases` and `executedCases` match.
   - If any check fails, `comparison.status` becomes `NOT_COMPARABLE`.

2. **Performance Comparability (`performanceComparable`):**
   - Even when `qualityComparable` is `true`, latency comparisons are valid only if `execution.mode`, `execution.concurrency`, `execution.repetitions`, `candidate.environment` (when specified), `candidate.endpoint` (when both are HTTP endpoints), latency units, and latency sample counts match.
   - If execution environments or routing differ, `performanceComparable` is set to `false`, latency deltas are marked `comparable: false`, and an explicit note is recorded so latency changes are not falsely attributed to model changes.

---

## 4. Delta Formulas & Zero-Baseline Handling

- **Higher-is-Better Metrics (`passRate`, `requiredPassRate`):**
  $$\text{absoluteDelta} = \text{candidate} - \text{baseline}$$
  A drop is evaluated as $-\text{absoluteDelta} > \text{maxPassRateDrop}$.

- **Lower-is-Better Metrics (`requestErrorRate`, `timeoutRate`, `latency.meanMs`, `latency.p50Ms`, `latency.p95Ms`):**
  $$\text{absoluteDelta} = \text{candidate} - \text{baseline}$$
  $$\text{relativeDeltaPercent} = \frac{\text{candidate} - \text{baseline}}{\text{baseline}} \times 100$$
  - **Zero-Baseline Rule:** When $\text{baseline} = 0$ and $\text{candidate} > 0$, division by zero is avoided: `relativeDeltaPercent` is set to `null` with `note: "baseline is 0; relative percentage delta is undefined"`, and error-rate regression policies evaluate `absoluteDelta` (`maxErrorRateIncrease`).
