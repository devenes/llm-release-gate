package promptfoo

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/devenes/llm-release-gate/internal/config"
	"github.com/devenes/llm-release-gate/internal/metrics"
	"github.com/devenes/llm-release-gate/internal/policy"
	"github.com/devenes/llm-release-gate/internal/result"
)

// AdapterVersion is the version of the Promptfoo ingestion adapter.
const AdapterVersion = "1.0.0"

// SupportedPromptfooVersion is the explicitly supported Promptfoo output schema version.
const SupportedPromptfooVersion = 3

var knownTopLevelFields = map[string]bool{
	"version":   true,
	"timestamp": true,
	"results":   true,
	"evalId":    true,
}

var knownResultsContainerFields = map[string]bool{
	"version":   true,
	"timestamp": true,
	"prompts":   true,
	"providers": true,
	"results":   true,
	"stats":     true,
}

var knownRowFields = map[string]bool{
	"testIdx":       true,
	"promptIdx":     true,
	"success":       true,
	"score":         true,
	"latencyMs":     true,
	"error":         true,
	"vars":          true,
	"provider":      true,
	"response":      true,
	"gradingResult": true,
}

type promptfooExport struct {
	Version   int               `json:"version"`
	EvalID    string            `json:"evalId"`
	Timestamp string            `json:"timestamp"`
	Results   *promptfooResults `json:"results"`
}

type promptfooResults struct {
	Version   int                 `json:"version"`
	Timestamp string              `json:"timestamp"`
	Providers []promptfooProvider `json:"providers"`
	Results   []promptfooRow      `json:"results"`
}

type promptfooProvider struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type promptfooRow struct {
	TestIdx       int                     `json:"testIdx"`
	PromptIdx     int                     `json:"promptIdx"`
	Success       bool                    `json:"success"`
	Score         float64                 `json:"score"`
	LatencyMs     *float64                `json:"latencyMs"`
	Error         string                  `json:"error"`
	Vars          map[string]any          `json:"vars"`
	Provider      *promptfooProvider      `json:"provider"`
	Response      *promptfooResponse      `json:"response"`
	GradingResult *promptfooGradingResult `json:"gradingResult"`
}

type promptfooResponse struct {
	Output     any                  `json:"output"`
	Latency    *float64             `json:"latency"`
	TokenUsage *promptfooTokenUsage `json:"tokenUsage"`
}

type promptfooTokenUsage struct {
	Total      *int `json:"total"`
	Prompt     *int `json:"prompt"`
	Completion *int `json:"completion"`
}

type promptfooGradingResult struct {
	Pass             bool                 `json:"pass"`
	Score            float64              `json:"score"`
	Reason           string               `json:"reason"`
	ComponentResults []promptfooComponent `json:"componentResults"`
}

type promptfooComponent struct {
	Pass      bool             `json:"pass"`
	Score     float64          `json:"score"`
	Reason    string           `json:"reason"`
	Assertion *promptfooAssert `json:"assertion"`
}

type promptfooAssert struct {
	Type string `json:"type"`
}

// IngestFile reads and normalizes a Promptfoo v3 JSON output file into a release-gate Report.
func IngestFile(path string) (*result.Report, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("input path is required")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read Promptfoo input file %q: %w", path, err)
	}
	return IngestBytes(raw, path)
}

// IngestBytes parses and normalizes Promptfoo v3 JSON bytes into a release-gate Report.
func IngestBytes(raw []byte, sourcePath string) (*result.Report, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, fmt.Errorf("promptfoo input is empty")
	}

	var rawMap map[string]any
	if err := json.Unmarshal(raw, &rawMap); err != nil {
		return nil, fmt.Errorf("invalid JSON in promptfoo input: %w", err)
	}

	var exp promptfooExport
	if err := json.Unmarshal(raw, &exp); err != nil {
		return nil, fmt.Errorf("unsupported promptfoo JSON structure: %w", err)
	}

	version := exp.Version
	if version == 0 && exp.Results != nil {
		version = exp.Results.Version
	}
	if version != SupportedPromptfooVersion {
		return nil, fmt.Errorf("unsupported promptfoo schema version %d (only version %d is supported)", version, SupportedPromptfooVersion)
	}
	if exp.Results == nil {
		return nil, fmt.Errorf("missing required 'results' object in promptfoo v3 output")
	}
	if len(exp.Results.Results) == 0 {
		return nil, fmt.Errorf("promptfoo 'results.results' array is empty or missing; refusing to produce an empty report")
	}

	unmapped := detectUnmappedFields(rawMap)

	providerID := "promptfoo-provider"
	modelName := "promptfoo-model"
	if len(exp.Results.Providers) > 0 && exp.Results.Providers[0].ID != "" {
		providerID = exp.Results.Providers[0].ID
		modelName = exp.Results.Providers[0].ID
		if exp.Results.Providers[0].Label != "" {
			modelName = exp.Results.Providers[0].Label
		}
	}

	graderSet := make(map[string]bool)
	cases := make([]result.CaseResult, 0, len(exp.Results.Results))

	for idx, row := range exp.Results.Results {
		caseID := fmt.Sprintf("promptfoo-case-%03d", idx+1)
		if idVal, ok := row.Vars["id"].(string); ok && strings.TrimSpace(idVal) != "" {
			caseID = strings.TrimSpace(idVal)
		}

		if row.Provider != nil && row.Provider.ID != "" && providerID == "promptfoo-provider" {
			providerID = row.Provider.ID
			modelName = row.Provider.ID
		}

		lat := row.LatencyMs
		if lat == nil && row.Response != nil && row.Response.Latency != nil {
			lat = row.Response.Latency
		}

		var usage *result.TokenUsage
		if row.Response != nil && row.Response.TokenUsage != nil {
			tu := row.Response.TokenUsage
			if tu.Prompt != nil || tu.Completion != nil || tu.Total != nil {
				usage = &result.TokenUsage{
					PromptTokens:     tu.Prompt,
					CompletionTokens: tu.Completion,
					TotalTokens:      tu.Total,
				}
			}
		}

		cr := result.CaseResult{
			ID:         caseID,
			Repetition: 1,
			Required:   true,
			LatencyMs:  lat,
			Usage:      usage,
			Assertions: []result.AssertionResult{},
		}

		if row.GradingResult == nil {
			if row.Error != "" {
				cr.Status = result.CaseError
				cr.Error = &result.ExecutionError{
					Category:  "provider_error",
					Message:   config.RedactSecrets(row.Error),
					Retryable: false,
				}
			} else {
				cr.Status = result.CaseNotRun
			}
			cases = append(cases, cr)
			continue
		}

		if len(row.GradingResult.ComponentResults) > 0 {
			for cIdx, comp := range row.GradingResult.ComponentResults {
				aType := "promptfoo-assertion"
				if comp.Assertion != nil && comp.Assertion.Type != "" {
					aType = "promptfoo:" + comp.Assertion.Type
				}
				graderSet[aType] = true
				cr.Assertions = append(cr.Assertions, result.AssertionResult{
					ID:            fmt.Sprintf("assert-%d", cIdx+1),
					Type:          aType,
					GraderVersion: "promptfoo-v3",
					Required:      true,
					Passed:        comp.Pass,
					Score:         comp.Score,
					Reason:        config.RedactSecrets(comp.Reason),
				})
			}
		} else {
			aType := "promptfoo:overall"
			graderSet[aType] = true
			cr.Assertions = append(cr.Assertions, result.AssertionResult{
				ID:            "assert-1",
				Type:          aType,
				GraderVersion: "promptfoo-v3",
				Required:      true,
				Passed:        row.GradingResult.Pass && row.Success,
				Score:         row.GradingResult.Score,
				Reason:        config.RedactSecrets(row.GradingResult.Reason),
			})
		}

		if row.GradingResult.Pass && row.Success {
			cr.Status = result.CasePassed
		} else {
			cr.Status = result.CaseFailed
		}
		cases = append(cases, cr)
	}

	var graders []result.GraderIdentity
	for g := range graderSet {
		graders = append(graders, result.GraderIdentity{
			Type:    g,
			Version: "promptfoo-v3",
		})
	}
	sort.Slice(graders, func(i, j int) bool {
		return graders[i].Type < graders[j].Type
	})

	digest := config.ComputeNormalizedSHA256(raw)
	agg := metrics.Aggregate(cases, len(cases))

	ts := exp.Timestamp
	if ts == "" && exp.Results != nil {
		ts = exp.Results.Timestamp
	}
	if ts == "" {
		ts = time.Now().UTC().Format(time.RFC3339)
	}

	runID := exp.EvalID
	if runID == "" {
		runID = "promptfoo-" + digest[7:19]
	}

	reqAll := true
	allowOpt := true
	minPass := 1.0
	syntheticSuite := &config.EvaluationSuite{
		Metadata: config.SuiteMetadata{
			Name:    "promptfoo-ingested-suite",
			Version: "v3",
		},
		Execution: config.ExecutionConfig{
			Timeout:     "external",
			Concurrency: 1,
			Repetitions: 1,
		},
		Policy: config.PolicyConfig{
			RequireAllCases:       &reqAll,
			OnIncomplete:          config.ActionBlock,
			OnInsufficientSamples: config.ActionBlock,
			AllowOptionalFailures: &allowOpt,
			MinPassRate:           &minPass,
		},
	}

	execProfile := result.ExecutionProfile{
		Mode:        "ingested",
		Timeout:     "external",
		Concurrency: 1,
		Repetitions: 1,
	}

	outcome := policy.Evaluate(syntheticSuite, execProfile, agg, nil)
	if len(unmapped) > 0 {
		outcome.Warnings = append(outcome.Warnings,
			fmt.Sprintf("promptfoo input contained %d unmapped field(s) preserved in evaluator.unmappedFields: %s",
				len(unmapped), strings.Join(unmapped, ", ")))
	}

	rep := &result.Report{
		SchemaVersion: result.SchemaVersion,
		RunID:         runID,
		Timestamp:     ts,
		ToolVersion:   result.ToolVersion,
		Suite: result.SuiteMetadata{
			Name:    "promptfoo-ingested-suite",
			Version: "v3",
			Path:    sourcePath,
			Digest:  digest,
		},
		Dataset: result.DatasetMetadata{
			Path:      sourcePath,
			Digest:    digest,
			CaseCount: len(cases),
		},
		Graders: graders,
		Candidate: result.SubjectIdentity{
			Name:     modelName,
			Provider: providerID,
			Model:    modelName,
			Digest:   digest,
		},
		Execution: execProfile,
		Evaluator: result.EvaluatorIdentity{
			Name:                "promptfoo-adapter",
			Version:             AdapterVersion,
			SourceTool:          "promptfoo",
			SourceFormatVersion: "v3",
			UnmappedFields:      unmapped,
		},
		Cases:            cases,
		Metrics:          agg,
		GateStatus:       outcome.GateStatus,
		EvidenceQuality:  outcome.EvidenceQuality,
		ComparisonStatus: outcome.ComparisonStatus,
		ExitCode:         outcome.ExitCode,
		DecisionReasons:  outcome.Reasons,
		Warnings:         outcome.Warnings,
	}

	if err := rep.Validate(); err != nil {
		return nil, fmt.Errorf("ingested report failed internal contract validation: %w", err)
	}
	return rep, nil
}

func detectUnmappedFields(rawMap map[string]any) []string {
	seen := make(map[string]bool)

	for k := range rawMap {
		if !knownTopLevelFields[k] {
			seen[k] = true
		}
	}

	if resObj, ok := rawMap["results"].(map[string]any); ok {
		for k := range resObj {
			if !knownResultsContainerFields[k] {
				seen["results."+k] = true
			}
		}
		if rows, ok := resObj["results"].([]any); ok {
			for _, item := range rows {
				if rowMap, ok := item.(map[string]any); ok {
					for k := range rowMap {
						if !knownRowFields[k] {
							seen["results.results[]."+k] = true
						}
					}
				}
			}
		}
	}

	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
