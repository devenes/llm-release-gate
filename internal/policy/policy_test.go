package policy

import (
	"testing"

	"github.com/devenes/llm-release-gate/internal/config"
	"github.com/devenes/llm-release-gate/internal/result"
)

func baseSuite() *config.EvaluationSuite {
	reqAll := true
	allowOpt := true
	minPass := 1.0
	reqComp := true
	return &config.EvaluationSuite{
		Execution: config.ExecutionConfig{
			Timeout:     "10s",
			Concurrency: 1,
			Repetitions: 1,
		},
		Policy: config.PolicyConfig{
			RequireAllCases:       &reqAll,
			OnIncomplete:          config.ActionBlock,
			OnInsufficientSamples: config.ActionBlock,
			AllowOptionalFailures: &allowOpt,
			MinPassRate:           &minPass,
			Regression: config.RegressionPolicy{
				RequireComparableBaseline: &reqComp,
				OnIncomparableBaseline:    config.ActionBlock,
			},
		},
	}
}

func TestPolicyScenarios(t *testing.T) {
	exec := result.ExecutionProfile{Mode: "native", Timeout: "10s", Concurrency: 1, Repetitions: 1}

	t.Run("PASS when all required checks succeed", func(t *testing.T) {
		s := baseSuite()
		agg := result.AggregateMetrics{
			TotalPlannedCases: 3,
			ExecutedCases:     3,
			PassedCases:       3,
			PassRate:          result.Float64Ptr(1.0),
			RequiredPassRate:  result.Float64Ptr(1.0),
			RequestErrorRate:  result.Float64Ptr(0.0),
		}
		out := Evaluate(s, exec, agg, nil)
		if out.GateStatus != result.GatePass || out.EvidenceQuality != result.EvidenceComplete || out.ExitCode != result.ExitPass {
			t.Errorf("expected PASS/COMPLETE/0, got %s/%s/%d", out.GateStatus, out.EvidenceQuality, out.ExitCode)
		}
	})

	t.Run("FAIL when required assertion fails", func(t *testing.T) {
		s := baseSuite()
		agg := result.AggregateMetrics{
			TotalPlannedCases:   3,
			ExecutedCases:       3,
			PassedCases:         2,
			FailedCases:         1,
			FailedRequiredCount: 1,
			PassRate:            result.Float64Ptr(0.666667),
			RequiredPassRate:    result.Float64Ptr(0.666667),
		}
		out := Evaluate(s, exec, agg, nil)
		if out.GateStatus != result.GateFail || out.ExitCode != result.ExitFail {
			t.Errorf("expected FAIL/1, got %s/%d", out.GateStatus, out.ExitCode)
		}
	})

	t.Run("BLOCKED when required model call errors", func(t *testing.T) {
		s := baseSuite()
		agg := result.AggregateMetrics{
			TotalPlannedCases: 3,
			ExecutedCases:     3,
			PassedCases:       2,
			ErroredCases:      1,
			PassRate:          result.Float64Ptr(0.666667),
			RequiredPassRate:  result.Float64Ptr(0.666667),
			RequestErrorRate:  result.Float64Ptr(0.333333),
		}
		out := Evaluate(s, exec, agg, nil)
		if out.GateStatus != result.GateBlocked || out.EvidenceQuality != result.EvidenceLimited || out.ExitCode != result.ExitBlocked {
			t.Errorf("expected BLOCKED/LIMITED/3, got %s/%s/%d", out.GateStatus, out.EvidenceQuality, out.ExitCode)
		}
	})

	t.Run("NOT_RUN when mode is not_run", func(t *testing.T) {
		s := baseSuite()
		agg := result.AggregateMetrics{
			TotalPlannedCases: 3,
			ExecutedCases:     0,
			NotRunCases:       3,
		}
		out := Evaluate(s, result.ExecutionProfile{Mode: "not_run"}, agg, nil)
		if out.GateStatus != result.GateNotRun || out.EvidenceQuality != result.EvidenceLimited || out.ExitCode != result.ExitBlocked {
			t.Errorf("expected NOT_RUN/LIMITED/3, got %s/%s/%d", out.GateStatus, out.EvidenceQuality, out.ExitCode)
		}
	})

	t.Run("BLOCKED on insufficient samples", func(t *testing.T) {
		s := baseSuite()
		minS := 5
		s.Execution.MinSamples = &minS
		agg := result.AggregateMetrics{
			TotalPlannedCases: 3,
			ExecutedCases:     3,
			PassedCases:       3,
			PassRate:          result.Float64Ptr(1.0),
			RequiredPassRate:  result.Float64Ptr(1.0),
		}
		out := Evaluate(s, exec, agg, nil)
		if out.GateStatus != result.GateBlocked || out.EvidenceQuality != result.EvidenceLimited || out.ExitCode != result.ExitBlocked {
			t.Errorf("expected BLOCKED/LIMITED/3 on insufficient samples, got %s/%s/%d", out.GateStatus, out.EvidenceQuality, out.ExitCode)
		}
	})

	t.Run("PASS with warning on optional assertion failure", func(t *testing.T) {
		s := baseSuite()
		agg := result.AggregateMetrics{
			TotalPlannedCases:   2,
			ExecutedCases:       2,
			PassedCases:         2,
			FailedOptionalCount: 1,
			PassRate:            result.Float64Ptr(1.0),
			RequiredPassRate:    result.Float64Ptr(1.0),
		}
		out := Evaluate(s, exec, agg, nil)
		if out.GateStatus != result.GatePass || len(out.Warnings) == 0 || out.ExitCode != result.ExitPass {
			t.Errorf("expected PASS with warning and exit 0, got %s, warnings=%v, exit=%d", out.GateStatus, out.Warnings, out.ExitCode)
		}
	})
}
