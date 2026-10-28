package promptfoo

import (
	"strings"
	"testing"

	"github.com/devenes/llm-release-gate/internal/result"
)

func TestIngestPromptfooSuccessAndUnmappedFields(t *testing.T) {
	sample := `{
  "version": 3,
  "evalId": "eval-pf-001",
  "timestamp": "2026-10-29T01:00:00Z",
  "shareableUrl": "https://app.promptfoo.dev/eval/123",
  "results": {
    "version": 3,
    "providers": [{"id": "openai:gpt-4o-mini", "label": "gpt-4o-mini-candidate"}],
    "table": {"head": [], "body": []},
    "results": [
      {
        "testIdx": 0,
        "promptIdx": 0,
        "success": true,
        "score": 1.0,
        "cost": 0.00012,
        "vars": {"id": "pf-case-1"},
        "response": {
          "output": "{\"status\":\"ok\"}",
          "latency": 120.5,
          "tokenUsage": {"total": 40, "prompt": 25, "completion": 15}
        },
        "gradingResult": {
          "pass": true,
          "score": 1.0,
          "reason": "All assertions passed",
          "componentResults": [
            {
              "pass": true,
              "score": 1.0,
              "reason": "Valid JSON object",
              "assertion": {"type": "is-json"}
            }
          ]
        }
      }
    ]
  }
}`

	rep, err := IngestBytes([]byte(sample), "promptfoo-results.json")
	if err != nil {
		t.Fatalf("expected valid promptfoo v3 payload to ingest, got: %v", err)
	}
	if rep.GateStatus != result.GatePass || rep.EvidenceQuality != result.EvidenceComplete || rep.ExitCode != result.ExitPass {
		t.Errorf("expected PASS/COMPLETE/0, got %s/%s/%d", rep.GateStatus, rep.EvidenceQuality, rep.ExitCode)
	}
	if rep.Evaluator.SourceTool != "promptfoo" || rep.Evaluator.SourceFormatVersion != "v3" {
		t.Errorf("unexpected evaluator metadata: %+v", rep.Evaluator)
	}
	if len(rep.Evaluator.UnmappedFields) != 3 {
		t.Errorf("expected 3 unmapped fields (results.results[].cost, results.table, shareableUrl), got %v", rep.Evaluator.UnmappedFields)
	}
	if rep.Metrics.Latency == nil || rep.Metrics.Latency.MeanMs != 120.5 {
		t.Errorf("expected latency MeanMs=120.5, got %+v", rep.Metrics.Latency)
	}
}

func TestIngestPromptfooIncompleteAndRejected(t *testing.T) {
	incompleteSample := `{
  "version": 3,
  "results": {
    "version": 3,
    "results": [
      {
        "testIdx": 0,
        "success": false,
        "error": "API error with key sk-secret-leak-1234567890",
        "gradingResult": null
      }
    ]
  }
}`

	rep, err := IngestBytes([]byte(incompleteSample), "incomplete.json")
	if err != nil {
		t.Fatalf("expected incomplete row to ingest into BLOCKED report, got error: %v", err)
	}
	if rep.GateStatus != result.GateBlocked || rep.EvidenceQuality != result.EvidenceLimited || rep.ExitCode != result.ExitBlocked {
		t.Errorf("expected BLOCKED/LIMITED/3 when gradingResult is null due to error, got %s/%s/%d", rep.GateStatus, rep.EvidenceQuality, rep.ExitCode)
	}
	if strings.Contains(rep.Cases[0].Error.Message, "sk-secret-leak-1234567890") {
		t.Errorf("secret leaked in ingested error message: %s", rep.Cases[0].Error.Message)
	}

	rejectCases := []struct {
		name string
		body string
	}{
		{"unsupported version 2", `{"version": 2, "results": {"results": [{"success": true}]}}`},
		{"empty results array", `{"version": 3, "results": {"version": 3, "results": []}}`},
		{"missing results container", `{"version": 3}`},
		{"malformed JSON", `{broken`},
	}

	for _, tc := range rejectCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := IngestBytes([]byte(tc.body), "bad.json"); err == nil {
				t.Errorf("expected rejection error for %s, got nil", tc.name)
			}
		})
	}
}
