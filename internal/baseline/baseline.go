package baseline

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"

	"github.com/devenes/llm-release-gate/internal/result"
)

// LoadReport reads and validates an existing Report JSON artifact from disk.
func LoadReport(path string) (*result.Report, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read report file %q: %w", path, err)
	}
	var rep result.Report
	if err := json.Unmarshal(raw, &rep); err != nil {
		return nil, fmt.Errorf("invalid JSON in report %q: %w", path, err)
	}
	if err := rep.Validate(); err != nil {
		return nil, fmt.Errorf("report %q failed contract validation: %w", path, err)
	}
	return &rep, nil
}

// Compare checks whether a baseline and candidate report are compatible and computes metric deltas.
func Compare(base, cand *result.Report) *result.ComparisonResult {
	comp := &result.ComparisonResult{
		Status:                result.ComparisonComparable,
		QualityComparable:     true,
		PerformanceComparable: true,
	}

	if base == nil || cand == nil {
		comp.Status = result.ComparisonNotApplicable
		comp.QualityComparable = false
		comp.PerformanceComparable = false
		return comp
	}

	comp.BaselineRunID = base.RunID

	// 1. Check schema versions
	if base.SchemaVersion != result.SchemaVersion {
		comp.IncompatibilityReasons = append(comp.IncompatibilityReasons,
			fmt.Sprintf("baseline schemaVersion %q is not compatible with %q", base.SchemaVersion, result.SchemaVersion))
	}
	if cand.SchemaVersion != result.SchemaVersion {
		comp.IncompatibilityReasons = append(comp.IncompatibilityReasons,
			fmt.Sprintf("candidate schemaVersion %q is not compatible with %q", cand.SchemaVersion, result.SchemaVersion))
	}

	// 2. Check suite identity and version
	if base.Suite.Name != cand.Suite.Name {
		comp.IncompatibilityReasons = append(comp.IncompatibilityReasons,
			fmt.Sprintf("suite name mismatch: baseline %q vs candidate %q", base.Suite.Name, cand.Suite.Name))
	}
	if base.Suite.Version != cand.Suite.Version {
		comp.IncompatibilityReasons = append(comp.IncompatibilityReasons,
			fmt.Sprintf("suite version mismatch: baseline %q vs candidate %q", base.Suite.Version, cand.Suite.Version))
	}

	// 3. Check dataset digest and case count
	if base.Dataset.Digest != cand.Dataset.Digest {
		comp.IncompatibilityReasons = append(comp.IncompatibilityReasons,
			fmt.Sprintf("dataset digest mismatch: baseline %q vs candidate %q", base.Dataset.Digest, cand.Dataset.Digest))
	}
	if base.Dataset.CaseCount != cand.Dataset.CaseCount {
		comp.IncompatibilityReasons = append(comp.IncompatibilityReasons,
			fmt.Sprintf("dataset caseCount mismatch: baseline %d vs candidate %d", base.Dataset.CaseCount, cand.Dataset.CaseCount))
	}

	// 4. Check grader identities and versions
	if !reflect.DeepEqual(base.Graders, cand.Graders) {
		comp.IncompatibilityReasons = append(comp.IncompatibilityReasons,
			"grader identities or versions differ between baseline and candidate")
	}

	// 5. Check result completeness and sample counts
	if base.EvidenceQuality != result.EvidenceComplete {
		comp.IncompatibilityReasons = append(comp.IncompatibilityReasons,
			fmt.Sprintf("baseline evidence quality is %q (must be COMPLETE for valid comparison)", base.EvidenceQuality))
	}
	if cand.Metrics.ExecutedCases == 0 {
		comp.IncompatibilityReasons = append(comp.IncompatibilityReasons,
			"candidate has 0 executed cases")
	}
	if base.Metrics.TotalPlannedCases != cand.Metrics.TotalPlannedCases {
		comp.IncompatibilityReasons = append(comp.IncompatibilityReasons,
			fmt.Sprintf("totalPlannedCases mismatch: baseline %d vs candidate %d", base.Metrics.TotalPlannedCases, cand.Metrics.TotalPlannedCases))
	}
	if base.Metrics.ExecutedCases != cand.Metrics.ExecutedCases {
		comp.IncompatibilityReasons = append(comp.IncompatibilityReasons,
			fmt.Sprintf("executed sample count mismatch: baseline %d vs candidate %d", base.Metrics.ExecutedCases, cand.Metrics.ExecutedCases))
	}

	if len(comp.IncompatibilityReasons) > 0 {
		comp.Status = result.ComparisonNotComparable
		comp.QualityComparable = false
		comp.PerformanceComparable = false
		return comp
	}

	// 6. Check performance comparability conditions
	if base.Execution.Mode != cand.Execution.Mode {
		comp.PerformanceComparable = false
		comp.PerformanceNotes = append(comp.PerformanceNotes,
			fmt.Sprintf("execution mode differs: baseline %q vs candidate %q", base.Execution.Mode, cand.Execution.Mode))
	}
	if base.Execution.Concurrency != cand.Execution.Concurrency {
		comp.PerformanceComparable = false
		comp.PerformanceNotes = append(comp.PerformanceNotes,
			fmt.Sprintf("execution concurrency differs: baseline %d vs candidate %d", base.Execution.Concurrency, cand.Execution.Concurrency))
	}
	if base.Execution.Repetitions != cand.Execution.Repetitions {
		comp.PerformanceComparable = false
		comp.PerformanceNotes = append(comp.PerformanceNotes,
			fmt.Sprintf("execution repetitions differ: baseline %d vs candidate %d", base.Execution.Repetitions, cand.Execution.Repetitions))
	}
	if base.Candidate.Environment != "" && cand.Candidate.Environment != "" && base.Candidate.Environment != cand.Candidate.Environment {
		comp.PerformanceComparable = false
		comp.PerformanceNotes = append(comp.PerformanceNotes,
			fmt.Sprintf("execution environment differs: baseline %q vs candidate %q; latency differences cannot be attributed purely to model changes",
				base.Candidate.Environment, cand.Candidate.Environment))
	}
	if base.Candidate.Endpoint != "" && cand.Candidate.Endpoint != "" && base.Candidate.Endpoint != cand.Candidate.Endpoint {
		comp.PerformanceComparable = false
		comp.PerformanceNotes = append(comp.PerformanceNotes,
			fmt.Sprintf("provider endpoint routing differs: baseline %q vs candidate %q",
				base.Candidate.Endpoint, cand.Candidate.Endpoint))
	}
	if base.Metrics.Latency != nil && cand.Metrics.Latency != nil {
		if base.Metrics.Latency.Unit != cand.Metrics.Latency.Unit {
			comp.PerformanceComparable = false
			comp.PerformanceNotes = append(comp.PerformanceNotes,
				fmt.Sprintf("latency unit mismatch: baseline %q vs candidate %q", base.Metrics.Latency.Unit, cand.Metrics.Latency.Unit))
		}
		if base.Metrics.Latency.SampleCount != cand.Metrics.Latency.SampleCount {
			comp.PerformanceComparable = false
			comp.PerformanceNotes = append(comp.PerformanceNotes,
				fmt.Sprintf("latency sample count mismatch: baseline %d vs candidate %d",
					base.Metrics.Latency.SampleCount, cand.Metrics.Latency.SampleCount))
		}
	}

	// 7. Compute deltas for quality and reliability metrics
	comp.Deltas = append(comp.Deltas,
		computeDelta("passRate", "ratio", true, true, base.Metrics.PassRate, cand.Metrics.PassRate, ""),
		computeDelta("requiredPassRate", "ratio", true, true, base.Metrics.RequiredPassRate, cand.Metrics.RequiredPassRate, ""),
		computeDelta("requestErrorRate", "ratio", false, true, base.Metrics.RequestErrorRate, cand.Metrics.RequestErrorRate, ""),
		computeDelta("timeoutRate", "ratio", false, true, base.Metrics.TimeoutRate, cand.Metrics.TimeoutRate, ""),
	)

	// 8. Compute deltas for latency metrics
	perfNote := ""
	if !comp.PerformanceComparable && len(comp.PerformanceNotes) > 0 {
		perfNote = comp.PerformanceNotes[0]
	}

	var baseMean, candMean, baseP50, candP50, baseP95, candP95 *float64
	if base.Metrics.Latency != nil {
		baseMean = result.Float64Ptr(base.Metrics.Latency.MeanMs)
		baseP50 = base.Metrics.Latency.P50Ms
		baseP95 = base.Metrics.Latency.P95Ms
	}
	if cand.Metrics.Latency != nil {
		candMean = result.Float64Ptr(cand.Metrics.Latency.MeanMs)
		candP50 = cand.Metrics.Latency.P50Ms
		candP95 = cand.Metrics.Latency.P95Ms
	}

	comp.Deltas = append(comp.Deltas,
		computeDelta("latency.meanMs", "ms", false, comp.PerformanceComparable, baseMean, candMean, perfNote),
		computeDelta("latency.p50Ms", "ms", false, comp.PerformanceComparable, baseP50, candP50, perfNote),
		computeDelta("latency.p95Ms", "ms", false, comp.PerformanceComparable, baseP95, candP95, perfNote),
	)

	return comp
}

func computeDelta(name, unit string, higherIsBetter, comparable bool, baseVal, candVal *float64, incompNote string) result.MetricDelta {
	d := result.MetricDelta{
		Metric:         name,
		Unit:           unit,
		HigherIsBetter: higherIsBetter,
		Comparable:     comparable,
		BaselineValue:  baseVal,
		CandidateValue: candVal,
	}

	if baseVal == nil || candVal == nil {
		d.Comparable = false
		d.Note = "metric unavailable in baseline or candidate"
		return d
	}

	if !comparable {
		d.Note = incompNote
		if d.Note == "" {
			d.Note = "execution conditions are not comparable for this metric"
		}
		return d
	}

	abs := round6(*candVal - *baseVal)
	d.AbsoluteDelta = &abs

	if *baseVal == 0 {
		if *candVal == 0 {
			zero := 0.0
			d.RelativeDeltaPercent = &zero
			d.Note = "baseline and candidate are both 0"
		} else {
			d.Note = "baseline is 0; relative percentage delta is undefined"
		}
		return d
	}

	rel := round6(((*candVal - *baseVal) / *baseVal) * 100.0)
	d.RelativeDeltaPercent = &rel
	return d
}

func round6(v float64) float64 {
	return math.Round(v*1e6) / 1e6
}
