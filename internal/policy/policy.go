package policy

import (
	"fmt"

	"github.com/devenes/llm-release-gate/internal/config"
	"github.com/devenes/llm-release-gate/internal/result"
)

// Outcome holds the evaluated gate decision, evidence quality, comparison status, exit code, and reasons.
type Outcome struct {
	GateStatus       result.GateStatus
	EvidenceQuality  result.EvidenceQuality
	ComparisonStatus result.ComparisonStatus
	ExitCode         int
	Reasons          []result.DecisionReason
	Warnings         []string
}

// Evaluate applies the suite's PolicyConfig to the aggregated metrics, execution profile, and optional baseline comparison.
func Evaluate(
	suite *config.EvaluationSuite,
	exec result.ExecutionProfile,
	agg result.AggregateMetrics,
	comp *result.ComparisonResult,
) Outcome {
	out := Outcome{
		GateStatus:       result.GatePass,
		EvidenceQuality:  result.EvidenceComplete,
		ComparisonStatus: result.ComparisonNotApplicable,
	}

	if comp != nil {
		out.ComparisonStatus = comp.Status
	}

	p := suite.Policy
	requireAll := true
	if p.RequireAllCases != nil {
		requireAll = *p.RequireAllCases
	}
	allowOpt := true
	if p.AllowOptionalFailures != nil {
		allowOpt = *p.AllowOptionalFailures
	}

	// 1. Check if the evaluation was never executed at all (NOT_RUN)
	if exec.Mode == "not_run" || (agg.ExecutedCases == 0 && agg.TotalPlannedCases > 0 && agg.ErroredCases == 0) {
		out.GateStatus = result.GateNotRun
		out.EvidenceQuality = result.EvidenceLimited
		out.Reasons = append(out.Reasons, result.DecisionReason{
			Code:     "EVALUATION_NOT_RUN",
			Category: "execution",
			Severity: "error",
			Message:  fmt.Sprintf("evaluation was not executed (0 of %d planned cases ran)", agg.TotalPlannedCases),
		})
		out.ExitCode = result.ExitCodeForDecision(out.GateStatus, out.EvidenceQuality)
		return out
	}

	if agg.TotalPlannedCases == 0 || agg.ExecutedCases == 0 {
		out.GateStatus = result.GateBlocked
		out.EvidenceQuality = result.EvidenceLimited
		out.Reasons = append(out.Reasons, result.DecisionReason{
			Code:     "NO_EXECUTED_CASES",
			Category: "evidence",
			Severity: "error",
			Message:  "no evaluation cases were executed",
		})
		out.ExitCode = result.ExitCodeForDecision(out.GateStatus, out.EvidenceQuality)
		return out
	}

	hasFail := false
	hasBlock := false

	applyIncompleteAction := func(action, code, category, msg string) {
		out.EvidenceQuality = result.EvidenceLimited
		if action == config.ActionFail {
			hasFail = true
		} else {
			hasBlock = true
		}
		out.Reasons = append(out.Reasons, result.DecisionReason{
			Code:     code,
			Category: category,
			Severity: "error",
			Message:  msg,
		})
	}

	// 2. Check evidence completeness: missing, skipped, or errored cases
	incompleteCases := agg.NotRunCases + agg.SkippedCases
	if requireAll && incompleteCases > 0 {
		applyIncompleteAction(
			p.OnIncomplete,
			"INCOMPLETE_CASE_EXECUTION",
			"evidence",
			fmt.Sprintf("required cases were not completed: %d not run, %d skipped out of %d planned",
				agg.NotRunCases, agg.SkippedCases, agg.TotalPlannedCases),
		)
	}

	// Check request/provider errors
	if agg.ErroredCases > 0 {
		out.EvidenceQuality = result.EvidenceLimited
		if p.MaxErrorRate != nil && agg.RequestErrorRate != nil && *agg.RequestErrorRate > *p.MaxErrorRate {
			hasFail = true
			out.Reasons = append(out.Reasons, result.DecisionReason{
				Code:     "ERROR_RATE_EXCEEDED",
				Category: "policy",
				Severity: "error",
				Message:  fmt.Sprintf("request error rate %.4f exceeds configured maxErrorRate %.4f (%d errored cases)", *agg.RequestErrorRate, *p.MaxErrorRate, agg.ErroredCases),
			})
		} else if requireAll && (p.MaxErrorRate == nil || *p.MaxErrorRate == 0) {
			applyIncompleteAction(
				p.OnIncomplete,
				"PROVIDER_EXECUTION_UNAVAILABLE",
				"execution",
				fmt.Sprintf("%d required model call(s) failed with provider/transport error; complete evidence is unavailable", agg.ErroredCases),
			)
		}
	}

	// Check minimum sample count requirement
	completedValidSamples := agg.ExecutedCases - agg.ErroredCases
	if suite.Execution.MinSamples != nil && completedValidSamples < *suite.Execution.MinSamples {
		applyIncompleteAction(
			p.OnInsufficientSamples,
			"INSUFFICIENT_SAMPLES",
			"evidence",
			fmt.Sprintf("completed valid sample count %d is below required minSamples %d", completedValidSamples, *suite.Execution.MinSamples),
		)
	}

	// 3. Check required and optional assertions
	if agg.FailedRequiredCount > 0 {
		hasFail = true
		out.Reasons = append(out.Reasons, result.DecisionReason{
			Code:     "REQUIRED_ASSERTION_FAILED",
			Category: "assertion",
			Severity: "error",
			Message:  fmt.Sprintf("%d required assertion(s) failed across %d failed case(s)", agg.FailedRequiredCount, agg.FailedCases),
		})
	}

	if agg.FailedOptionalCount > 0 {
		if allowOpt {
			warnMsg := fmt.Sprintf("%d optional assertion(s) failed; allowed by policy (allowOptionalFailures=true)", agg.FailedOptionalCount)
			out.Warnings = append(out.Warnings, warnMsg)
			out.Reasons = append(out.Reasons, result.DecisionReason{
				Code:     "OPTIONAL_ASSERTION_WARNING",
				Category: "assertion",
				Severity: "warning",
				Message:  warnMsg,
			})
		} else {
			hasFail = true
			out.Reasons = append(out.Reasons, result.DecisionReason{
				Code:     "OPTIONAL_ASSERTION_FAILED",
				Category: "assertion",
				Severity: "error",
				Message:  fmt.Sprintf("%d optional assertion(s) failed and allowOptionalFailures is false", agg.FailedOptionalCount),
			})
		}
	}

	// 4. Check pass rate threshold
	if p.MinPassRate != nil {
		effectivePassRate := agg.PassRate
		if allowOpt && agg.RequiredPassRate != nil {
			effectivePassRate = agg.RequiredPassRate
		}
		if effectivePassRate == nil {
			applyIncompleteAction(p.OnIncomplete, "PASS_RATE_UNAVAILABLE", "evidence", "pass rate metric is unavailable")
		} else if *effectivePassRate < *p.MinPassRate {
			// If no graded cases failed and the pass-rate shortfall is solely due to unavailable/errored model calls
			// governed by onIncomplete=block, preserve BLOCKED semantics rather than converting to FAIL.
			if agg.FailedCases == 0 && agg.ErroredCases > 0 && p.OnIncomplete == config.ActionBlock && p.MaxErrorRate == nil {
				hasBlock = true
			} else {
				hasFail = true
				out.Reasons = append(out.Reasons, result.DecisionReason{
					Code:     "MIN_PASS_RATE_VIOLATED",
					Category: "policy",
					Severity: "error",
					Message:  fmt.Sprintf("pass rate %.4f is below required minPassRate %.4f", *effectivePassRate, *p.MinPassRate),
				})
			}
		}
	}

	// 5. Check timeout rate and latency thresholds
	if p.MaxTimeoutRate != nil && agg.TimeoutRate != nil && *agg.TimeoutRate > *p.MaxTimeoutRate {
		hasFail = true
		out.Reasons = append(out.Reasons, result.DecisionReason{
			Code:     "TIMEOUT_RATE_EXCEEDED",
			Category: "policy",
			Severity: "error",
			Message:  fmt.Sprintf("timeout rate %.4f exceeds configured maxTimeoutRate %.4f", *agg.TimeoutRate, *p.MaxTimeoutRate),
		})
	}

	if p.MaxLatencyMeanMs != nil {
		if agg.Latency == nil {
			applyIncompleteAction(p.OnIncomplete, "LATENCY_EVIDENCE_MISSING", "evidence", "latency mean threshold is configured but latency measurements are unavailable")
		} else if agg.Latency.MeanMs > *p.MaxLatencyMeanMs {
			hasFail = true
			out.Reasons = append(out.Reasons, result.DecisionReason{
				Code:     "LATENCY_MEAN_EXCEEDED",
				Category: "policy",
				Severity: "error",
				Message:  fmt.Sprintf("mean latency %.2f ms exceeds configured maxLatencyMeanMs %.2f ms", agg.Latency.MeanMs, *p.MaxLatencyMeanMs),
			})
		}
	}

	if p.MaxLatencyP95Ms != nil {
		if agg.Latency == nil || agg.Latency.P95Ms == nil {
			applyIncompleteAction(p.OnIncomplete, "LATENCY_P95_EVIDENCE_MISSING", "evidence", "latency p95 threshold is configured but p95 measurement is unavailable")
		} else if *agg.Latency.P95Ms > *p.MaxLatencyP95Ms {
			hasFail = true
			out.Reasons = append(out.Reasons, result.DecisionReason{
				Code:     "LATENCY_P95_EXCEEDED",
				Category: "policy",
				Severity: "error",
				Message:  fmt.Sprintf("p95 latency %.2f ms exceeds configured maxLatencyP95Ms %.2f ms", *agg.Latency.P95Ms, *p.MaxLatencyP95Ms),
			})
		}
	}

	// 6. Check baseline comparability and regression thresholds
	if comp != nil && comp.Status != result.ComparisonNotApplicable {
		reqComp := true
		if p.Regression.RequireComparableBaseline != nil {
			reqComp = *p.Regression.RequireComparableBaseline
		}

		switch comp.Status {
		case result.ComparisonNotComparable:
			if reqComp {
				msg := "baseline comparison is NOT_COMPARABLE"
				if len(comp.IncompatibilityReasons) > 0 {
					msg = fmt.Sprintf("baseline comparison is NOT_COMPARABLE: %s", comp.IncompatibilityReasons[0])
				}
				applyIncompleteAction(p.Regression.OnIncomparableBaseline, "BASELINE_NOT_COMPARABLE", "baseline", msg)
			} else {
				warnMsg := "baseline is not comparable, but requireComparableBaseline is false"
				out.Warnings = append(out.Warnings, warnMsg)
				out.Reasons = append(out.Reasons, result.DecisionReason{
					Code:     "BASELINE_NOT_COMPARABLE_WARNING",
					Category: "baseline",
					Severity: "warning",
					Message:  warnMsg,
				})
			}
		case result.ComparisonComparable:
			deltaByName := make(map[string]result.MetricDelta, len(comp.Deltas))
			for _, d := range comp.Deltas {
				deltaByName[d.Metric] = d
			}

			if p.Regression.MaxPassRateDrop != nil {
				if d, ok := deltaByName["passRate"]; ok && d.Comparable && d.AbsoluteDelta != nil {
					drop := -(*d.AbsoluteDelta)
					if drop > *p.Regression.MaxPassRateDrop {
						hasFail = true
						out.Reasons = append(out.Reasons, result.DecisionReason{
							Code:     "REGRESSION_PASS_RATE_DROP",
							Category: "regression",
							Severity: "error",
							Message:  fmt.Sprintf("passRate dropped by %.4f (baseline %.4f -> candidate %.4f), exceeding maxPassRateDrop %.4f", drop, *d.BaselineValue, *d.CandidateValue, *p.Regression.MaxPassRateDrop),
						})
					}
				}
			}

			if p.Regression.MaxErrorRateIncrease != nil {
				if d, ok := deltaByName["requestErrorRate"]; ok && d.Comparable && d.AbsoluteDelta != nil {
					if *d.AbsoluteDelta > *p.Regression.MaxErrorRateIncrease {
						hasFail = true
						out.Reasons = append(out.Reasons, result.DecisionReason{
							Code:     "REGRESSION_ERROR_RATE_INCREASE",
							Category: "regression",
							Severity: "error",
							Message:  fmt.Sprintf("requestErrorRate increased by %.4f (baseline %.4f -> candidate %.4f), exceeding maxErrorRateIncrease %.4f", *d.AbsoluteDelta, *d.BaselineValue, *d.CandidateValue, *p.Regression.MaxErrorRateIncrease),
						})
					}
				}
			}

			checkLatencyRegression := func(metricName, code string, maxIncPct *float64) {
				if maxIncPct == nil {
					return
				}
				if !comp.PerformanceComparable {
					if p.Regression.RequirePerformanceComparable != nil && *p.Regression.RequirePerformanceComparable {
						applyIncompleteAction(p.Regression.OnIncomparableBaseline, "PERFORMANCE_BASELINE_NOT_COMPARABLE", "baseline",
							fmt.Sprintf("%s regression check requires comparable execution conditions, but performanceComparable is false", metricName))
					} else {
						w := fmt.Sprintf("skipped %s regression threshold because execution profiles differ", metricName)
						out.Warnings = append(out.Warnings, w)
					}
					return
				}
				d, ok := deltaByName[metricName]
				if !ok || !d.Comparable || d.RelativeDeltaPercent == nil {
					applyIncompleteAction(p.OnIncomplete, "REGRESSION_METRIC_UNAVAILABLE", "evidence",
						fmt.Sprintf("regression check for %s could not be evaluated because relative delta is unavailable", metricName))
					return
				}
				if *d.RelativeDeltaPercent > *maxIncPct {
					hasFail = true
					out.Reasons = append(out.Reasons, result.DecisionReason{
						Code:     code,
						Category: "regression",
						Severity: "error",
						Message:  fmt.Sprintf("%s increased by %.2f%% (baseline %.2f ms -> candidate %.2f ms), exceeding limit %.2f%%", metricName, *d.RelativeDeltaPercent, *d.BaselineValue, *d.CandidateValue, *maxIncPct),
					})
				}
			}

			checkLatencyRegression("latency.meanMs", "REGRESSION_LATENCY_MEAN_INCREASE", p.Regression.MaxLatencyMeanIncreasePercent)
			checkLatencyRegression("latency.p95Ms", "REGRESSION_LATENCY_P95_INCREASE", p.Regression.MaxLatencyP95IncreasePercent)
		}
	}

	// 7. Determine final GateStatus and ExitCode
	switch {
	case hasFail:
		out.GateStatus = result.GateFail
	case hasBlock || out.EvidenceQuality == result.EvidenceLimited:
		out.GateStatus = result.GateBlocked
		out.EvidenceQuality = result.EvidenceLimited
	default:
		out.GateStatus = result.GatePass
		out.EvidenceQuality = result.EvidenceComplete
		out.Reasons = append(out.Reasons, result.DecisionReason{
			Code:     "ALL_REQUIRED_CHECKS_PASSED",
			Category: "policy",
			Severity: "info",
			Message:  fmt.Sprintf("all required checks and policy thresholds passed (%d/%d cases executed with complete evidence)", agg.ExecutedCases, agg.TotalPlannedCases),
		})
	}

	out.ExitCode = result.ExitCodeForDecision(out.GateStatus, out.EvidenceQuality)
	return out
}
