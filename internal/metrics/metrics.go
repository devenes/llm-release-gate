package metrics

import (
	"math"
	"sort"

	"github.com/devenes/llm-release-gate/internal/result"
)

// Aggregate computes AggregateMetrics from actual per-case execution results.
// Unavailable measurements are represented as nil pointers, never substituted with 0.
func Aggregate(cases []result.CaseResult, totalPlanned int) result.AggregateMetrics {
	if totalPlanned < len(cases) {
		totalPlanned = len(cases)
	}

	m := result.AggregateMetrics{
		TotalPlannedCases: totalPlanned,
	}

	var latencies []float64
	var ttfts []float64

	promptTokenSum := 0
	hasPromptTokens := false
	completionTokenSum := 0
	hasCompletionTokens := false
	totalTokenSum := 0
	hasTotalTokens := false

	requiredCasesExecuted := 0
	requiredCasesPassed := 0
	optionalCasesExecuted := 0
	optionalCasesPassed := 0

	for _, c := range cases {
		switch c.Status {
		case result.CasePassed:
			m.ExecutedCases++
			m.PassedCases++
			if c.Required {
				requiredCasesExecuted++
				requiredCasesPassed++
			} else {
				optionalCasesExecuted++
				optionalCasesPassed++
			}
		case result.CaseFailed:
			m.ExecutedCases++
			m.FailedCases++
			if c.Required {
				requiredCasesExecuted++
			} else {
				optionalCasesExecuted++
			}
		case result.CaseError:
			m.ExecutedCases++
			m.ErroredCases++
			if c.Error != nil && c.Error.Category == "timeout" {
				m.TimeoutCases++
			}
			if c.Required {
				requiredCasesExecuted++
			} else {
				optionalCasesExecuted++
			}
		case result.CaseSkipped:
			m.SkippedCases++
		case result.CaseNotRun:
			m.NotRunCases++
		}

		for _, a := range c.Assertions {
			m.TotalAssertions++
			if a.Passed {
				m.PassedAssertions++
			} else if a.Required {
				m.FailedRequiredCount++
			} else {
				m.FailedOptionalCount++
			}
		}

		if c.LatencyMs != nil && !math.IsNaN(*c.LatencyMs) && *c.LatencyMs >= 0 {
			latencies = append(latencies, *c.LatencyMs)
		}
		if c.TTFTMs != nil && !math.IsNaN(*c.TTFTMs) && *c.TTFTMs >= 0 {
			ttfts = append(ttfts, *c.TTFTMs)
		}

		if c.Usage != nil {
			if c.Usage.PromptTokens != nil {
				promptTokenSum += *c.Usage.PromptTokens
				hasPromptTokens = true
			}
			if c.Usage.CompletionTokens != nil {
				completionTokenSum += *c.Usage.CompletionTokens
				hasCompletionTokens = true
			}
			if c.Usage.TotalTokens != nil {
				totalTokenSum += *c.Usage.TotalTokens
				hasTotalTokens = true
			}
		}
	}

	// Account for any planned cases missing from the slice as NotRunCases
	accounted := m.ExecutedCases + m.SkippedCases + m.NotRunCases
	if totalPlanned > accounted {
		m.NotRunCases += totalPlanned - accounted
	}

	if m.ExecutedCases > 0 {
		passRate := roundMetric(float64(m.PassedCases) / float64(m.ExecutedCases))
		errRate := roundMetric(float64(m.ErroredCases) / float64(m.ExecutedCases))
		timeoutRate := roundMetric(float64(m.TimeoutCases) / float64(m.ExecutedCases))
		m.PassRate = &passRate
		m.RequestErrorRate = &errRate
		m.TimeoutRate = &timeoutRate
	}

	if requiredCasesExecuted > 0 {
		reqRate := roundMetric(float64(requiredCasesPassed) / float64(requiredCasesExecuted))
		m.RequiredPassRate = &reqRate
	}
	if optionalCasesExecuted > 0 {
		optRate := roundMetric(float64(optionalCasesPassed) / float64(optionalCasesExecuted))
		m.OptionalPassRate = &optRate
	}

	m.Latency = SummarizeLatencies(latencies)
	m.TTFT = SummarizeLatencies(ttfts)

	if hasPromptTokens {
		m.TotalPromptTokens = result.IntPtr(promptTokenSum)
	}
	if hasCompletionTokens {
		m.TotalCompletionTokens = result.IntPtr(completionTokenSum)
	}
	if hasTotalTokens {
		m.TotalTokens = result.IntPtr(totalTokenSum)
	}

	return m
}

// SummarizeLatencies computes min, max, mean, p50, and p95 from actual recorded observations.
// Returns nil if no observations are available.
func SummarizeLatencies(samples []float64) *result.LatencySummary {
	n := len(samples)
	if n == 0 {
		return nil
	}

	sorted := make([]float64, n)
	copy(sorted, samples)
	sort.Float64s(sorted)

	sum := 0.0
	for _, v := range sorted {
		sum += v
	}

	p50 := roundMetric(percentileSorted(sorted, 0.50))
	p95 := roundMetric(percentileSorted(sorted, 0.95))

	return &result.LatencySummary{
		Unit:        "ms",
		SampleCount: n,
		MinMs:       roundMetric(sorted[0]),
		MaxMs:       roundMetric(sorted[n-1]),
		MeanMs:      roundMetric(sum / float64(n)),
		P50Ms:       &p50,
		P95Ms:       &p95,
	}
}

// percentileSorted computes a linear-interpolated percentile on an already-sorted non-empty slice.
func percentileSorted(sorted []float64, p float64) float64 {
	n := len(sorted)
	if n == 1 {
		return sorted[0]
	}
	pos := p * float64(n-1)
	lower := int(math.Floor(pos))
	upper := int(math.Ceil(pos))
	if lower == upper {
		return sorted[lower]
	}
	weight := pos - float64(lower)
	return sorted[lower]*(1.0-weight) + sorted[upper]*weight
}

func roundMetric(v float64) float64 {
	return math.Round(v*1e6) / 1e6
}
