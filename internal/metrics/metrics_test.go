package metrics

import (
	"testing"

	"github.com/devenes/llm-release-gate/internal/result"
)

func TestAggregateMetrics(t *testing.T) {
	cases := []result.CaseResult{
		{
			ID:        "c1",
			Status:    result.CasePassed,
			Required:  true,
			LatencyMs: result.Float64Ptr(10.0),
			Usage: &result.TokenUsage{
				PromptTokens:     result.IntPtr(20),
				CompletionTokens: result.IntPtr(10),
				TotalTokens:      result.IntPtr(30),
			},
			Assertions: []result.AssertionResult{
				{ID: "a1", Required: true, Passed: true, Score: 1.0},
			},
		},
		{
			ID:        "c2",
			Status:    result.CaseFailed,
			Required:  true,
			LatencyMs: result.Float64Ptr(30.0),
			Assertions: []result.AssertionResult{
				{ID: "a1", Required: true, Passed: false, Score: 0.0},
			},
		},
		{
			ID:        "c3",
			Status:    result.CaseError,
			Required:  true,
			LatencyMs: nil,
			Error: &result.ExecutionError{
				Category: "timeout",
				Message:  "request timed out",
			},
		},
		{
			ID:       "c4",
			Status:   result.CaseNotRun,
			Required: true,
		},
	}

	agg := Aggregate(cases, 4)

	if agg.TotalPlannedCases != 4 {
		t.Errorf("expected TotalPlannedCases=4, got %d", agg.TotalPlannedCases)
	}
	if agg.ExecutedCases != 3 {
		t.Errorf("expected ExecutedCases=3, got %d", agg.ExecutedCases)
	}
	if agg.PassedCases != 1 || agg.FailedCases != 1 || agg.ErroredCases != 1 || agg.TimeoutCases != 1 || agg.NotRunCases != 1 {
		t.Errorf("unexpected case counts: %+v", agg)
	}
	if agg.PassRate == nil || *agg.PassRate != 0.333333 {
		t.Errorf("expected PassRate=0.333333, got %v", agg.PassRate)
	}
	if agg.RequestErrorRate == nil || *agg.RequestErrorRate != 0.333333 {
		t.Errorf("expected RequestErrorRate=0.333333, got %v", agg.RequestErrorRate)
	}
	if agg.TimeoutRate == nil || *agg.TimeoutRate != 0.333333 {
		t.Errorf("expected TimeoutRate=0.333333, got %v", agg.TimeoutRate)
	}
	if agg.Latency == nil {
		t.Fatalf("expected non-nil Latency summary")
	}
	if agg.Latency.SampleCount != 2 || agg.Latency.MinMs != 10.0 || agg.Latency.MaxMs != 30.0 || agg.Latency.MeanMs != 20.0 {
		t.Errorf("unexpected latency summary: %+v", agg.Latency)
	}
	if agg.TTFT != nil {
		t.Errorf("expected TTFT to be nil when no TTFT observations exist")
	}
	if agg.TotalTokens == nil || *agg.TotalTokens != 30 {
		t.Errorf("expected TotalTokens=30, got %v", agg.TotalTokens)
	}
}

func TestAggregateEmptyNotRun(t *testing.T) {
	agg := Aggregate(nil, 5)
	if agg.TotalPlannedCases != 5 || agg.ExecutedCases != 0 || agg.NotRunCases != 5 {
		t.Errorf("unexpected counts for empty run: %+v", agg)
	}
	if agg.PassRate != nil || agg.Latency != nil || agg.RequestErrorRate != nil {
		t.Errorf("expected nil rates and latency when ExecutedCases == 0")
	}
}
