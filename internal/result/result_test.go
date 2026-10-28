package result

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestExitCodeForDecision(t *testing.T) {
	tests := []struct {
		name     string
		status   GateStatus
		evidence EvidenceQuality
		want     int
	}{
		{"PASS with COMPLETE", GatePass, EvidenceComplete, ExitPass},
		{"PASS with LIMITED is blocked", GatePass, EvidenceLimited, ExitBlocked},
		{"FAIL with COMPLETE", GateFail, EvidenceComplete, ExitFail},
		{"FAIL with LIMITED", GateFail, EvidenceLimited, ExitFail},
		{"BLOCKED with LIMITED", GateBlocked, EvidenceLimited, ExitBlocked},
		{"NOT_RUN with LIMITED", GateNotRun, EvidenceLimited, ExitBlocked},
		{"Unknown status", GateStatus("UNKNOWN"), EvidenceComplete, ExitInternal},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ExitCodeForDecision(tc.status, tc.evidence)
			if got != tc.want {
				t.Errorf("ExitCodeForDecision(%q, %q) = %d, want %d", tc.status, tc.evidence, got, tc.want)
			}
		})
	}
}

func TestReportValidate(t *testing.T) {
	validReport := func() *Report {
		return &Report{
			SchemaVersion: SchemaVersion,
			RunID:         "run-001",
			Timestamp:     "2026-10-29T00:00:00Z",
			ToolVersion:   ToolVersion,
			Suite: SuiteMetadata{
				Name:    "test-suite",
				Version: "1.0.0",
				Digest:  "sha256:abc",
			},
			Dataset: DatasetMetadata{
				Digest:    "sha256:def",
				CaseCount: 1,
			},
			Candidate: SubjectIdentity{
				Name:     "cand-1",
				Provider: "fake",
				Model:    "fake-v1",
			},
			GateStatus:       GatePass,
			EvidenceQuality:  EvidenceComplete,
			ComparisonStatus: ComparisonNotApplicable,
			ExitCode:         ExitPass,
		}
	}

	if err := validReport().Validate(); err != nil {
		t.Fatalf("expected valid report to pass, got %v", err)
	}

	rPassLimited := validReport()
	rPassLimited.EvidenceQuality = EvidenceLimited
	if err := rPassLimited.Validate(); err == nil {
		t.Fatalf("expected PASS with LIMITED evidence to fail validation")
	}

	rWrongSchema := validReport()
	rWrongSchema.SchemaVersion = "wrong/v0"
	if err := rWrongSchema.Validate(); err == nil {
		t.Fatalf("expected wrong schemaVersion to fail validation")
	}

	rWrongExit := validReport()
	rWrongExit.ExitCode = ExitFail
	if err := rWrongExit.Validate(); err == nil {
		t.Fatalf("expected mismatched exit code to fail validation")
	}
}

func TestMissingMetricsSerializeAsNullNotZero(t *testing.T) {
	m := AggregateMetrics{
		TotalPlannedCases: 3,
		ExecutedCases:     0,
		PassRate:          nil,
		Latency:           nil,
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	s := string(raw)
	if !strings.Contains(s, `"passRate":null`) {
		t.Errorf("expected passRate:null in serialized JSON, got %s", s)
	}
	if !strings.Contains(s, `"latency":null`) {
		t.Errorf("expected latency:null in serialized JSON, got %s", s)
	}

	zero := 0.0
	mWithZero := AggregateMetrics{
		TotalPlannedCases: 3,
		ExecutedCases:     3,
		PassRate:          &zero,
	}
	rawZero, err := json.Marshal(mWithZero)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	if !strings.Contains(string(rawZero), `"passRate":0`) {
		t.Errorf("expected numeric zero passRate:0 when explicitly set, got %s", string(rawZero))
	}
}
