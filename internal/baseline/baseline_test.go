package baseline

import (
	"testing"

	"github.com/devenes/llm-release-gate/internal/result"
)

func makeSampleReport(runID, model, env, dsDigest string, passRate, errRate, meanLat, p95Lat float64) *result.Report {
	return &result.Report{
		SchemaVersion: result.SchemaVersion,
		RunID:         runID,
		Timestamp:     "2026-10-29T00:00:00Z",
		ToolVersion:   result.ToolVersion,
		Suite: result.SuiteMetadata{
			Name:    "assistant-suite",
			Version: "1.0.0",
			Digest:  "sha256:suite123",
		},
		Dataset: result.DatasetMetadata{
			Digest:    dsDigest,
			CaseCount: 4,
		},
		Graders: []result.GraderIdentity{
			{Type: "json-valid", Version: "1.0.0"},
		},
		Candidate: result.SubjectIdentity{
			Name:        model,
			Provider:    "fake",
			Model:       model,
			Environment: env,
		},
		Execution: result.ExecutionProfile{
			Mode:        "native",
			Timeout:     "10s",
			Concurrency: 1,
			Repetitions: 1,
		},
		Metrics: result.AggregateMetrics{
			TotalPlannedCases: 4,
			ExecutedCases:     4,
			PassRate:          result.Float64Ptr(passRate),
			RequiredPassRate:  result.Float64Ptr(passRate),
			RequestErrorRate:  result.Float64Ptr(errRate),
			TimeoutRate:       result.Float64Ptr(0.0),
			Latency: &result.LatencySummary{
				Unit:        "ms",
				SampleCount: 4,
				MinMs:       10.0,
				MaxMs:       p95Lat,
				MeanMs:      meanLat,
				P50Ms:       result.Float64Ptr(meanLat),
				P95Ms:       result.Float64Ptr(p95Lat),
			},
		},
		GateStatus:       result.GatePass,
		EvidenceQuality:  result.EvidenceComplete,
		ComparisonStatus: result.ComparisonNotApplicable,
		ExitCode:         result.ExitPass,
	}
}

func TestCompareCompatibleAndZeroBaseline(t *testing.T) {
	base := makeSampleReport("base-1", "model-v1", "ci-local", "sha256:ds1", 1.0, 0.0, 20.0, 40.0)
	cand := makeSampleReport("cand-1", "model-v2", "ci-local", "sha256:ds1", 0.75, 0.25, 25.0, 50.0)

	comp := Compare(base, cand)
	if comp.Status != result.ComparisonComparable {
		t.Fatalf("expected COMPARABLE, got %s (%v)", comp.Status, comp.IncompatibilityReasons)
	}
	if !comp.QualityComparable || !comp.PerformanceComparable {
		t.Fatalf("expected both quality and performance comparable")
	}

	deltaMap := make(map[string]result.MetricDelta)
	for _, d := range comp.Deltas {
		deltaMap[d.Metric] = d
	}

	// passRate: 0.75 - 1.0 = -0.25
	pr := deltaMap["passRate"]
	if pr.AbsoluteDelta == nil || *pr.AbsoluteDelta != -0.25 {
		t.Errorf("expected passRate AbsoluteDelta=-0.25, got %v", pr.AbsoluteDelta)
	}

	// requestErrorRate: baseline is 0.0, candidate is 0.25 -> AbsoluteDelta=0.25, RelativeDeltaPercent=nil
	er := deltaMap["requestErrorRate"]
	if er.AbsoluteDelta == nil || *er.AbsoluteDelta != 0.25 {
		t.Errorf("expected requestErrorRate AbsoluteDelta=0.25, got %v", er.AbsoluteDelta)
	}
	if er.RelativeDeltaPercent != nil {
		t.Errorf("expected nil RelativeDeltaPercent when baseline is 0 and candidate > 0, got %v", *er.RelativeDeltaPercent)
	}

	// latency.p95Ms: (50 - 40) / 40 * 100 = +25%
	p95 := deltaMap["latency.p95Ms"]
	if p95.RelativeDeltaPercent == nil || *p95.RelativeDeltaPercent != 25.0 {
		t.Errorf("expected latency.p95Ms RelativeDeltaPercent=25.0, got %v", p95.RelativeDeltaPercent)
	}
}

func TestCompareIncomparableDataset(t *testing.T) {
	base := makeSampleReport("base-1", "model-v1", "ci-local", "sha256:ds1", 1.0, 0.0, 20.0, 40.0)
	cand := makeSampleReport("cand-1", "model-v2", "ci-local", "sha256:ds-different", 1.0, 0.0, 20.0, 40.0)

	comp := Compare(base, cand)
	if comp.Status != result.ComparisonNotComparable {
		t.Fatalf("expected NOT_COMPARABLE when dataset digest differs, got %s", comp.Status)
	}
	if len(comp.IncompatibilityReasons) == 0 {
		t.Errorf("expected incompatibility reason to be recorded")
	}
}

func TestCompareDifferentEnvironmentDisablesPerformanceComparability(t *testing.T) {
	base := makeSampleReport("base-1", "model-v1", "prod-us-east", "sha256:ds1", 1.0, 0.0, 20.0, 40.0)
	cand := makeSampleReport("cand-1", "model-v2", "ci-laptop", "sha256:ds1", 1.0, 0.0, 60.0, 120.0)

	comp := Compare(base, cand)
	if comp.Status != result.ComparisonComparable {
		t.Fatalf("expected quality comparison to remain COMPARABLE, got %s", comp.Status)
	}
	if !comp.QualityComparable {
		t.Errorf("expected QualityComparable=true")
	}
	if comp.PerformanceComparable {
		t.Errorf("expected PerformanceComparable=false when environment differs")
	}
	for _, d := range comp.Deltas {
		if d.Metric == "latency.p95Ms" && d.Comparable {
			t.Errorf("expected latency.p95Ms delta to be marked Comparable=false when environments differ")
		}
	}
}
