package evidence

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devenes/llm-release-gate/internal/result"
)

func TestWriteBundleAndMarkdownAgreement(t *testing.T) {
	tmpDir := t.TempDir()

	rep := &result.Report{
		SchemaVersion: result.SchemaVersion,
		RunID:         "run-bundle-001",
		Timestamp:     "2026-10-29T00:00:00Z",
		ToolVersion:   result.ToolVersion,
		Suite: result.SuiteMetadata{
			Name:    "bundle-suite",
			Version: "1.0.0",
			Digest:  "sha256:111",
		},
		Dataset: result.DatasetMetadata{
			Digest:    "sha256:222",
			CaseCount: 2,
		},
		Candidate: result.SubjectIdentity{
			Name:     "cand-v1",
			Provider: "fake",
			Model:    "fake-v1",
		},
		Execution: result.ExecutionProfile{
			Mode:        "native",
			Timeout:     "10s",
			Concurrency: 1,
			Repetitions: 1,
		},
		Evaluator: result.EvaluatorIdentity{
			Name:    "llm-release-gate-native",
			Version: "1.0.0",
		},
		Metrics: result.AggregateMetrics{
			TotalPlannedCases: 2,
			ExecutedCases:     2,
			PassedCases:       2,
			PassRate:          result.Float64Ptr(1.0),
			Latency:           nil, // unavailable latency
		},
		GateStatus:       result.GatePass,
		EvidenceQuality:  result.EvidenceComplete,
		ComparisonStatus: result.ComparisonNotApplicable,
		ExitCode:         result.ExitPass,
		DecisionReasons: []result.DecisionReason{
			{
				Code:     "ALL_REQUIRED_CHECKS_PASSED",
				Category: "policy",
				Severity: "info",
				Message:  "all checks passed",
			},
		},
	}

	paths, err := WriteBundle(tmpDir, rep)
	if err != nil {
		t.Fatalf("WriteBundle failed: %v", err)
	}

	jsonBytes, err := os.ReadFile(paths.JSONPath)
	if err != nil {
		t.Fatalf("read JSON failed: %v", err)
	}
	mdBytes, err := os.ReadFile(paths.MarkdownPath)
	if err != nil {
		t.Fatalf("read Markdown failed: %v", err)
	}

	mdStr := string(mdBytes)
	if !strings.Contains(mdStr, "| **Gate Status** | `PASS` |") {
		t.Errorf("Markdown does not contain Gate Status PASS")
	}
	if !strings.Contains(mdStr, "| **Evidence Quality** | `COMPLETE` |") {
		t.Errorf("Markdown does not contain Evidence Quality COMPLETE")
	}
	if !strings.Contains(mdStr, "`N/A (unavailable)`") {
		t.Errorf("Markdown should distinguish unavailable latency as N/A (unavailable)")
	}
	if !strings.Contains(string(jsonBytes), `"latency": null`) {
		t.Errorf("JSON should serialize missing latency as null")
	}

	// Verify secret detection prevents writing leaked credentials
	repLeaked := *rep
	repLeaked.DecisionReasons = []result.DecisionReason{
		{
			Code:     "LEAK",
			Category: "execution",
			Severity: "error",
			Message:  "failed with sk-live-secret999888777",
		},
	}
	if _, err := WriteBundle(filepath.Join(tmpDir, "leaked"), &repLeaked); err == nil {
		t.Fatalf("expected WriteBundle to reject report containing secret pattern")
	}
}
