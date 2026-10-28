package evaluation

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"time"

	"github.com/devenes/llm-release-gate/internal/baseline"
	"github.com/devenes/llm-release-gate/internal/config"
	"github.com/devenes/llm-release-gate/internal/dataset"
	"github.com/devenes/llm-release-gate/internal/evaluator/native"
	"github.com/devenes/llm-release-gate/internal/metrics"
	"github.com/devenes/llm-release-gate/internal/policy"
	"github.com/devenes/llm-release-gate/internal/provider"
	"github.com/devenes/llm-release-gate/internal/provider/fake"
	"github.com/devenes/llm-release-gate/internal/provider/openaicompat"
	"github.com/devenes/llm-release-gate/internal/result"
)

// RunParams holds inputs for a full evaluation and release-gate run.
type RunParams struct {
	Suite          *config.EvaluationSuite
	Dataset        *dataset.Dataset
	Candidate      *config.CandidateConfig
	BaselineReport *result.Report
	CustomProvider provider.Provider
	HTTPClient     *http.Client
	RunID          string
	Now            time.Time
}

// Execute runs the evaluation suite against the candidate, compares with an optional baseline,
// evaluates the release policy, and produces a validated Report.
func Execute(ctx context.Context, params RunParams) (*result.Report, error) {
	if params.Suite == nil {
		return nil, fmt.Errorf("suite configuration is required")
	}
	if params.Dataset == nil {
		return nil, fmt.Errorf("dataset is required")
	}
	if params.Candidate == nil {
		return nil, fmt.Errorf("candidate configuration is required")
	}

	prov := params.CustomProvider
	execMode := "native"
	if prov == nil {
		switch params.Candidate.Provider.Type {
		case config.ProviderFake:
			fp := fake.New(params.Candidate.Provider)
			if fp.Mode() == "not_run" {
				execMode = "not_run"
			}
			prov = fp
		case config.ProviderOpenAICompatible:
			prov = openaicompat.New(params.Candidate.Provider, params.HTTPClient)
		default:
			return nil, fmt.Errorf("unsupported provider type %q", params.Candidate.Provider.Type)
		}
	}

	reps := params.Suite.Execution.Repetitions
	if reps < 1 {
		reps = 1
	}

	cases := native.Run(ctx, prov, params.Dataset, native.Options{
		Timeout:           params.Suite.ParsedTimeout,
		Repetitions:       reps,
		WarmupRequests:    params.Suite.Execution.WarmupRequests,
		IncludeRawOutputs: params.Suite.Artifacts.IncludeRawOutputs,
	})

	totalPlanned := len(params.Dataset.Cases) * reps
	agg := metrics.Aggregate(cases, totalPlanned)

	runID := params.RunID
	if runID == "" {
		runID = generateRunID()
	}
	now := params.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	execProfile := result.ExecutionProfile{
		Mode:           execMode,
		Timeout:        params.Suite.Execution.Timeout,
		Concurrency:    params.Suite.Execution.Concurrency,
		Repetitions:    reps,
		WarmupRequests: params.Suite.Execution.WarmupRequests,
		Environment:    params.Candidate.Metadata.Environment,
	}

	rep := &result.Report{
		SchemaVersion: result.SchemaVersion,
		RunID:         runID,
		Timestamp:     now.UTC().Format(time.RFC3339),
		ToolVersion:   result.ToolVersion,
		Suite: result.SuiteMetadata{
			Name:    params.Suite.Metadata.Name,
			Version: params.Suite.Metadata.Version,
			Path:    params.Suite.SourcePath,
			Digest:  params.Suite.Digest,
		},
		Dataset: result.DatasetMetadata{
			Path:      params.Dataset.Path,
			Digest:    params.Dataset.Digest,
			CaseCount: len(params.Dataset.Cases),
		},
		Graders: params.Dataset.Graders,
		Candidate: result.SubjectIdentity{
			Name:        params.Candidate.Metadata.Name,
			Version:     params.Candidate.Metadata.Version,
			Provider:    params.Candidate.Provider.Type,
			Model:       params.Candidate.Provider.Model,
			Endpoint:    params.Candidate.Provider.Endpoint,
			Environment: params.Candidate.Metadata.Environment,
			Digest:      params.Candidate.Digest,
			Metadata:    params.Candidate.Metadata.Metadata,
		},
		Execution: execProfile,
		Evaluator: result.EvaluatorIdentity{
			Name:    "llm-release-gate-native",
			Version: native.Version,
		},
		Cases:            cases,
		Metrics:          agg,
		ComparisonStatus: result.ComparisonNotApplicable,
	}

	var comp *result.Report
	if params.BaselineReport != nil {
		comp = params.BaselineReport
		rep.Baseline = &comp.Candidate
		rep.Comparison = baseline.Compare(comp, rep)
		rep.ComparisonStatus = rep.Comparison.Status
	}

	outcome := policy.Evaluate(params.Suite, execProfile, agg, rep.Comparison)
	rep.GateStatus = outcome.GateStatus
	rep.EvidenceQuality = outcome.EvidenceQuality
	rep.ComparisonStatus = outcome.ComparisonStatus
	rep.ExitCode = outcome.ExitCode
	rep.DecisionReasons = outcome.Reasons
	rep.Warnings = outcome.Warnings

	if err := rep.Validate(); err != nil {
		return nil, fmt.Errorf("generated report failed internal contract validation: %w", err)
	}

	return rep, nil
}

func generateRunID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("run-%d", time.Now().UTC().UnixNano())
	}
	return "run-" + hex.EncodeToString(b[:])
}
