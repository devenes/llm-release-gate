package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/devenes/llm-release-gate/internal/baseline"
	"github.com/devenes/llm-release-gate/internal/config"
	"github.com/devenes/llm-release-gate/internal/dataset"
	"github.com/devenes/llm-release-gate/internal/evaluation"
	"github.com/devenes/llm-release-gate/internal/evaluator/promptfoo"
	"github.com/devenes/llm-release-gate/internal/evidence"
	"github.com/devenes/llm-release-gate/internal/policy"
	"github.com/devenes/llm-release-gate/internal/result"
)

// Run executes the CLI command with the provided arguments and writers, returning the process exit code.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return result.ExitInvalid
	}

	cmd := args[0]
	cmdArgs := args[1:]

	switch cmd {
	case "validate":
		return runValidate(cmdArgs, stdout, stderr)
	case "run":
		return runEvaluate(ctx, cmdArgs, stdout, stderr)
	case "compare":
		return runCompare(cmdArgs, stdout, stderr)
	case "ingest":
		return runIngest(cmdArgs, stdout, stderr)
	case "version", "--version", "-v":
		_, _ = fmt.Fprintf(stdout, "llm-release-gate version %s (schema %s)\n", result.ToolVersion, result.SchemaVersion)
		return result.ExitPass
	case "help", "--help", "-h":
		printUsage(stdout)
		return result.ExitPass
	default:
		_, _ = fmt.Fprintf(stderr, "error: unknown command %q\n\n", cmd)
		printUsage(stderr)
		return result.ExitInvalid
	}
}

func runValidate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	suitePath := fs.String("suite", "", "Path to evaluation suite YAML file (required)")
	candidatePath := fs.String("candidate", "", "Optional path to candidate YAML file")
	baselinePath := fs.String("baseline", "", "Optional path to baseline report JSON file")

	if err := fs.Parse(args); err != nil {
		return result.ExitInvalid
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "error: unexpected positional arguments: %v\n", fs.Args())
		return result.ExitInvalid
	}
	if strings.TrimSpace(*suitePath) == "" {
		_, _ = fmt.Fprintln(stderr, "error: --suite is required")
		return result.ExitInvalid
	}

	suite, err := config.LoadSuite(*suitePath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "validation error: %v\n", err)
		return result.ExitInvalid
	}

	ds, err := dataset.Load(suite.ResolvedDatasetPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "validation error: %v\n", err)
		return result.ExitInvalid
	}

	if strings.TrimSpace(*candidatePath) != "" {
		if _, err := config.LoadCandidate(*candidatePath); err != nil {
			_, _ = fmt.Fprintf(stderr, "validation error: %v\n", err)
			return result.ExitInvalid
		}
	}

	if strings.TrimSpace(*baselinePath) != "" {
		if _, err := baseline.LoadReport(*baselinePath); err != nil {
			_, _ = fmt.Fprintf(stderr, "validation error: %v\n", err)
			return result.ExitInvalid
		}
	}

	_, _ = fmt.Fprintf(stdout, "VALID: suite=%q version=%q (%s) dataset=%q (%d cases, %s)\n",
		suite.Metadata.Name, suite.Metadata.Version, suite.Digest,
		ds.Path, len(ds.Cases), ds.Digest)
	return result.ExitPass
}

func runEvaluate(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	suitePath := fs.String("suite", "", "Path to evaluation suite YAML file (required)")
	candidatePath := fs.String("candidate", "", "Path to candidate configuration YAML file (required)")
	baselinePath := fs.String("baseline", "", "Optional path to baseline report JSON file")
	outputPath := fs.String("output", "", "Output directory or JSON file path for generated artifacts (required)")

	if err := fs.Parse(args); err != nil {
		return result.ExitInvalid
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "error: unexpected positional arguments: %v\n", fs.Args())
		return result.ExitInvalid
	}
	if strings.TrimSpace(*suitePath) == "" || strings.TrimSpace(*candidatePath) == "" || strings.TrimSpace(*outputPath) == "" {
		_, _ = fmt.Fprintln(stderr, "error: --suite, --candidate, and --output are required")
		return result.ExitInvalid
	}

	// Validate configuration and dataset before making any model requests
	suite, err := config.LoadSuite(*suitePath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "configuration error: %v\n", err)
		return result.ExitInvalid
	}

	ds, err := dataset.Load(suite.ResolvedDatasetPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "dataset error: %v\n", err)
		return result.ExitInvalid
	}

	cand, err := config.LoadCandidate(*candidatePath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "candidate configuration error: %v\n", err)
		return result.ExitInvalid
	}

	var baseRep *result.Report
	if strings.TrimSpace(*baselinePath) != "" {
		baseRep, err = baseline.LoadReport(*baselinePath)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "baseline error: %v\n", err)
			return result.ExitInvalid
		}
	}

	rep, err := evaluation.Execute(ctx, evaluation.RunParams{
		Suite:          suite,
		Dataset:        ds,
		Candidate:      cand,
		BaselineReport: baseRep,
	})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "internal evaluation error: %v\n", err)
		return result.ExitInternal
	}

	paths, err := evidence.WriteBundle(*outputPath, rep)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "artifact error: %v\n", err)
		return result.ExitInternal
	}

	_, _ = fmt.Fprintf(stdout, "GATE_STATUS=%s EVIDENCE=%s COMPARISON=%s EXIT_CODE=%d JSON=%s MARKDOWN=%s\n",
		rep.GateStatus, rep.EvidenceQuality, rep.ComparisonStatus, rep.ExitCode, paths.JSONPath, paths.MarkdownPath)
	return rep.ExitCode
}

func runCompare(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("compare", flag.ContinueOnError)
	fs.SetOutput(stderr)
	baselinePath := fs.String("baseline", "", "Path to baseline report JSON file (required)")
	candidatePath := fs.String("candidate", "", "Path to candidate report JSON file (required)")
	suitePath := fs.String("suite", "", "Optional path to evaluation suite YAML file for regression thresholds")
	outputPath := fs.String("output", "", "Output directory or JSON file path for comparison artifacts (required)")

	if err := fs.Parse(args); err != nil {
		return result.ExitInvalid
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "error: unexpected positional arguments: %v\n", fs.Args())
		return result.ExitInvalid
	}
	if strings.TrimSpace(*baselinePath) == "" || strings.TrimSpace(*candidatePath) == "" || strings.TrimSpace(*outputPath) == "" {
		_, _ = fmt.Fprintln(stderr, "error: --baseline, --candidate, and --output are required")
		return result.ExitInvalid
	}

	baseRep, err := baseline.LoadReport(*baselinePath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "baseline validation error: %v\n", err)
		return result.ExitInvalid
	}

	candRep, err := baseline.LoadReport(*candidatePath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "candidate validation error: %v\n", err)
		return result.ExitInvalid
	}

	var suite *config.EvaluationSuite
	if strings.TrimSpace(*suitePath) != "" {
		suite, err = config.LoadSuite(*suitePath)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "suite configuration error: %v\n", err)
			return result.ExitInvalid
		}
	} else {
		reqAll := true
		allowOpt := true
		minPass := 1.0
		reqComp := true
		maxDrop := 0.0
		maxErrInc := 0.0
		suite = &config.EvaluationSuite{
			Metadata: config.SuiteMetadata{
				Name:    candRep.Suite.Name,
				Version: candRep.Suite.Version,
			},
			Execution: config.ExecutionConfig{
				Timeout:     candRep.Execution.Timeout,
				Concurrency: candRep.Execution.Concurrency,
				Repetitions: candRep.Execution.Repetitions,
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
					MaxPassRateDrop:           &maxDrop,
					MaxErrorRateIncrease:      &maxErrInc,
				},
			},
		}
	}

	comp := baseline.Compare(baseRep, candRep)
	outcome := policy.Evaluate(suite, candRep.Execution, candRep.Metrics, comp)

	outRep := *candRep
	outRep.RunID = "cmp-" + candRep.RunID
	outRep.Timestamp = time.Now().UTC().Format(time.RFC3339)
	outRep.Baseline = &baseRep.Candidate
	outRep.Comparison = comp
	outRep.ComparisonStatus = comp.Status
	outRep.GateStatus = outcome.GateStatus
	outRep.EvidenceQuality = outcome.EvidenceQuality
	outRep.ExitCode = outcome.ExitCode
	outRep.DecisionReasons = outcome.Reasons
	outRep.Warnings = outcome.Warnings

	paths, err := evidence.WriteBundle(*outputPath, &outRep)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "artifact error: %v\n", err)
		return result.ExitInternal
	}

	_, _ = fmt.Fprintf(stdout, "GATE_STATUS=%s EVIDENCE=%s COMPARISON=%s EXIT_CODE=%d JSON=%s MARKDOWN=%s\n",
		outRep.GateStatus, outRep.EvidenceQuality, outRep.ComparisonStatus, outRep.ExitCode, paths.JSONPath, paths.MarkdownPath)
	return outRep.ExitCode
}

func runIngest(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ingest", flag.ContinueOnError)
	fs.SetOutput(stderr)
	source := fs.String("source", "", "External evaluator source name (supported: promptfoo)")
	inputPath := fs.String("input", "", "Path to external evaluator JSON output file (required)")
	outputPath := fs.String("output", "", "Output directory or JSON file path for normalized report (required)")

	if err := fs.Parse(args); err != nil {
		return result.ExitInvalid
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "error: unexpected positional arguments: %v\n", fs.Args())
		return result.ExitInvalid
	}
	if strings.TrimSpace(*source) == "" || strings.TrimSpace(*inputPath) == "" || strings.TrimSpace(*outputPath) == "" {
		_, _ = fmt.Fprintln(stderr, "error: --source, --input, and --output are required")
		return result.ExitInvalid
	}
	if *source != "promptfoo" {
		_, _ = fmt.Fprintf(stderr, "error: unsupported ingestion source %q (only \"promptfoo\" is supported)\n", *source)
		return result.ExitInvalid
	}

	rep, err := promptfoo.IngestFile(*inputPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "ingestion validation error: %v\n", err)
		return result.ExitInvalid
	}

	paths, err := evidence.WriteBundle(*outputPath, rep)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "artifact error: %v\n", err)
		return result.ExitInternal
	}

	_, _ = fmt.Fprintf(stdout, "INGESTED_SOURCE=%s GATE_STATUS=%s EVIDENCE=%s EXIT_CODE=%d JSON=%s MARKDOWN=%s\n",
		*source, rep.GateStatus, rep.EvidenceQuality, rep.ExitCode, paths.JSONPath, paths.MarkdownPath)
	return rep.ExitCode
}

func printUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, `Usage: llm-release-gate <command> [flags]

Commands:
  validate   Validate suite configuration, dataset JSONL, graders, and optional baseline
  run        Execute an evaluation suite, compare against an optional baseline, and apply release policy
  compare    Compare an existing candidate report against a baseline report without calling a model
  ingest     Normalize external evaluation results (supported: --source promptfoo)
  version    Print tool and schema versions`)
}
