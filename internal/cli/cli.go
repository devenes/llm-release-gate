package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
		return runVersion(cmdArgs, stdout, stderr)
	case "help", "--help", "-h":
		if len(cmdArgs) > 0 {
			return printSubcommandHelp(cmdArgs[0], stdout, stderr)
		}
		printUsage(stdout)
		return result.ExitPass
	default:
		_, _ = fmt.Fprintf(stderr, "error: unknown command %q\n\n", cmd)
		printUsage(stderr)
		return result.ExitInvalid
	}
}

func runVersion(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	jsonOut := fs.Bool("json", false, "Output version and build metadata as JSON")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printVersionHelp(stdout)
			return result.ExitPass
		}
		_, _ = fmt.Fprintf(stderr, "error: %v\n\n", err)
		printVersionHelp(stderr)
		return result.ExitInvalid
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "error: unexpected positional arguments: %v\n", fs.Args())
		return result.ExitInvalid
	}

	meta := result.GetBuildMetadata()
	if *jsonOut {
		raw, err := json.MarshalIndent(meta, "", "  ")
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "internal error marshaling version metadata: %v\n", err)
			return result.ExitInternal
		}
		_, _ = fmt.Fprintln(stdout, string(raw))
		return result.ExitPass
	}

	_, _ = fmt.Fprint(stdout, meta.FormatVersionMultiline())
	return result.ExitPass
}

func runValidate(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	suitePath := fs.String("suite", "", "Path to evaluation suite YAML file (required)")
	candidatePath := fs.String("candidate", "", "Optional path to candidate YAML file")
	baselinePath := fs.String("baseline", "", "Optional path to baseline report JSON file")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printValidateHelp(stdout)
			return result.ExitPass
		}
		_, _ = fmt.Fprintf(stderr, "error: %v\n\n", err)
		printValidateHelp(stderr)
		return result.ExitInvalid
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "error: unexpected positional arguments: %v\n", fs.Args())
		return result.ExitInvalid
	}
	if strings.TrimSpace(*suitePath) == "" {
		_, _ = fmt.Fprintln(stderr, "error: --suite is required (run 'llm-release-gate validate --help' for usage)")
		return result.ExitInvalid
	}

	suite, err := config.LoadSuite(*suitePath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "validation error: %s\n", config.RedactSecrets(err.Error()))
		return result.ExitInvalid
	}

	ds, err := dataset.Load(suite.ResolvedDatasetPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "validation error: %s\n", config.RedactSecrets(err.Error()))
		return result.ExitInvalid
	}

	if strings.TrimSpace(*candidatePath) != "" {
		if _, err := config.LoadCandidate(*candidatePath); err != nil {
			_, _ = fmt.Fprintf(stderr, "validation error: %s\n", config.RedactSecrets(err.Error()))
			return result.ExitInvalid
		}
	}

	if strings.TrimSpace(*baselinePath) != "" {
		if _, err := baseline.LoadReport(*baselinePath); err != nil {
			_, _ = fmt.Fprintf(stderr, "validation error: %s\n", config.RedactSecrets(err.Error()))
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
	fs.SetOutput(io.Discard)
	suitePath := fs.String("suite", "", "Path to evaluation suite YAML file (required)")
	candidatePath := fs.String("candidate", "", "Path to candidate configuration YAML file (required)")
	baselinePath := fs.String("baseline", "", "Optional path to baseline report JSON file")
	bundleManifestPath := fs.String("bundle-manifest", "", "Optional path to bundle-manifest.json (bundle-identity/v1) for native artifact binding")
	signingKeyPath := fs.String("signing-key", "", "Optional path to evaluator PEM private key for native DSSE attestation signing")
	signingKeyID := fs.String("signing-key-id", "", "Optional evaluator key ID for native DSSE attestation signing")
	attestationOutputPath := fs.String("attestation-output", "", "Optional output path for signed DSSE evaluation attestation")
	outputPath := fs.String("output", "", "Output directory or JSON file path for generated artifacts (required)")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printRunHelp(stdout)
			return result.ExitPass
		}
		_, _ = fmt.Fprintf(stderr, "error: %v\n\n", err)
		printRunHelp(stderr)
		return result.ExitInvalid
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "error: unexpected positional arguments: %v\n", fs.Args())
		return result.ExitInvalid
	}
	if strings.TrimSpace(*suitePath) == "" || strings.TrimSpace(*candidatePath) == "" || strings.TrimSpace(*outputPath) == "" {
		_, _ = fmt.Fprintln(stderr, "error: --suite, --candidate, and --output are required (run 'llm-release-gate run --help' for usage)")
		return result.ExitInvalid
	}

	if err := evidence.ValidateOutputPath(*outputPath); err != nil {
		_, _ = fmt.Fprintf(stderr, "output path error: %v\n", err)
		return result.ExitInvalid
	}

	// Validate configuration and dataset before making any model requests
	suite, err := config.LoadSuite(*suitePath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "configuration error: %s\n", config.RedactSecrets(err.Error()))
		return result.ExitInvalid
	}

	ds, err := dataset.Load(suite.ResolvedDatasetPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "dataset error: %s\n", config.RedactSecrets(err.Error()))
		return result.ExitInvalid
	}

	cand, err := config.LoadCandidate(*candidatePath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "candidate configuration error: %s\n", config.RedactSecrets(err.Error()))
		return result.ExitInvalid
	}

	var boundBundleID string
	if strings.TrimSpace(*bundleManifestPath) != "" {
		bmInfo, bmErr := evidence.LoadAndVerifyBundleManifest(*bundleManifestPath)
		if bmErr != nil {
			_, _ = fmt.Fprintf(stderr, "bundle manifest error: %s\n", config.RedactSecrets(bmErr.Error()))
			return result.ExitInvalid
		}
		if bErr := evidence.BindCandidateToBundleID(cand, bmInfo.BundleID); bErr != nil {
			_, _ = fmt.Fprintf(stderr, "bundle binding error: %s\n", config.RedactSecrets(bErr.Error()))
			return result.ExitInvalid
		}
		boundBundleID = bmInfo.BundleID
	} else if cand.Metadata.Metadata != nil {
		boundBundleID = strings.TrimSpace(cand.Metadata.Metadata[evidence.MetadataKeyModelBundleID])
	}

	var privKeyPEM []byte
	if strings.TrimSpace(*signingKeyPath) != "" {
		if boundBundleID == "" {
			_, _ = fmt.Fprintln(stderr, "error: --signing-key requires --bundle-manifest or candidate.metadata.model_bundle_id for native artifact binding")
			return result.ExitInvalid
		}
		if err := evidence.ValidateSHA256Digest(boundBundleID); err != nil {
			_, _ = fmt.Fprintf(stderr, "bundle binding error: %v\n", err)
			return result.ExitInvalid
		}
		privKeyPEM, err = os.ReadFile(strings.TrimSpace(*signingKeyPath))
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "signing key error: %s\n", config.RedactSecrets(err.Error()))
			return result.ExitInvalid
		}
		if err := evidence.ValidateSigningKeyPEM(privKeyPEM, *signingKeyID); err != nil {
			_, _ = fmt.Fprintf(stderr, "signing key error: %s\n", config.RedactSecrets(err.Error()))
			return result.ExitInvalid
		}
	}

	var baseRep *result.Report
	if strings.TrimSpace(*baselinePath) != "" {
		baseRep, err = baseline.LoadReport(*baselinePath)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "baseline error: %s\n", config.RedactSecrets(err.Error()))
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
		_, _ = fmt.Fprintf(stderr, "internal evaluation error: %s\n", config.RedactSecrets(err.Error()))
		return result.ExitInternal
	}

	paths, err := evidence.WriteBundle(*outputPath, rep)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "artifact error: %s\n", config.RedactSecrets(err.Error()))
		return result.ExitInternal
	}

	if len(privKeyPEM) > 0 {
		repBytes, rErr := os.ReadFile(paths.JSONPath)
		if rErr != nil {
			_, _ = fmt.Fprintf(stderr, "artifact error reading generated report: %s\n", config.RedactSecrets(rErr.Error()))
			return result.ExitInternal
		}
		dsseBytes, _, sErr := evidence.SignNativeEvaluationAttestation(repBytes, rep, boundBundleID, privKeyPEM, *signingKeyID, "")
		if sErr != nil {
			_, _ = fmt.Fprintf(stderr, "attestation signing error: %s\n", config.RedactSecrets(sErr.Error()))
			return result.ExitInvalid
		}
		attPath := evidence.ResolveAttestationOutputPath(*outputPath, *attestationOutputPath)
		if err := os.MkdirAll(filepath.Dir(attPath), 0o755); err != nil {
			_, _ = fmt.Fprintf(stderr, "attestation mkdir error: %s\n", config.RedactSecrets(err.Error()))
			return result.ExitInternal
		}
		if err := os.WriteFile(attPath, dsseBytes, 0o600); err != nil {
			_, _ = fmt.Fprintf(stderr, "attestation write error: %s\n", config.RedactSecrets(err.Error()))
			return result.ExitInternal
		}
	}

	printOutcomeSummary(stdout, "EVALUATION", rep, paths)
	return rep.ExitCode
}

func runCompare(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("compare", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	baselinePath := fs.String("baseline", "", "Path to baseline report JSON file (required)")
	candidatePath := fs.String("candidate", "", "Path to candidate report JSON file (required)")
	suitePath := fs.String("suite", "", "Optional path to evaluation suite YAML file for regression thresholds")
	outputPath := fs.String("output", "", "Output directory or JSON file path for comparison artifacts (required)")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printCompareHelp(stdout)
			return result.ExitPass
		}
		_, _ = fmt.Fprintf(stderr, "error: %v\n\n", err)
		printCompareHelp(stderr)
		return result.ExitInvalid
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "error: unexpected positional arguments: %v\n", fs.Args())
		return result.ExitInvalid
	}
	if strings.TrimSpace(*baselinePath) == "" || strings.TrimSpace(*candidatePath) == "" || strings.TrimSpace(*outputPath) == "" {
		_, _ = fmt.Fprintln(stderr, "error: --baseline, --candidate, and --output are required (run 'llm-release-gate compare --help' for usage)")
		return result.ExitInvalid
	}

	if err := evidence.ValidateOutputPath(*outputPath); err != nil {
		_, _ = fmt.Fprintf(stderr, "output path error: %v\n", err)
		return result.ExitInvalid
	}

	baseRep, err := baseline.LoadReport(*baselinePath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "baseline validation error: %s\n", config.RedactSecrets(err.Error()))
		return result.ExitInvalid
	}

	candRep, err := baseline.LoadReport(*candidatePath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "candidate validation error: %s\n", config.RedactSecrets(err.Error()))
		return result.ExitInvalid
	}

	var suite *config.EvaluationSuite
	if strings.TrimSpace(*suitePath) != "" {
		suite, err = config.LoadSuite(*suitePath)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "suite configuration error: %s\n", config.RedactSecrets(err.Error()))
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
		_, _ = fmt.Fprintf(stderr, "artifact error: %s\n", config.RedactSecrets(err.Error()))
		return result.ExitInternal
	}

	printOutcomeSummary(stdout, "COMPARISON", &outRep, paths)
	return outRep.ExitCode
}

func runIngest(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ingest", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	source := fs.String("source", "", "External evaluator source name (supported: promptfoo)")
	inputPath := fs.String("input", "", "Path to external evaluator JSON output file (required)")
	outputPath := fs.String("output", "", "Output directory or JSON file path for normalized report (required)")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printIngestHelp(stdout)
			return result.ExitPass
		}
		_, _ = fmt.Fprintf(stderr, "error: %v\n\n", err)
		printIngestHelp(stderr)
		return result.ExitInvalid
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "error: unexpected positional arguments: %v\n", fs.Args())
		return result.ExitInvalid
	}
	if strings.TrimSpace(*source) == "" || strings.TrimSpace(*inputPath) == "" || strings.TrimSpace(*outputPath) == "" {
		_, _ = fmt.Fprintln(stderr, "error: --source, --input, and --output are required (run 'llm-release-gate ingest --help' for usage)")
		return result.ExitInvalid
	}
	if *source != "promptfoo" {
		_, _ = fmt.Fprintf(stderr, "error: unsupported ingestion source %q (only \"promptfoo\" is supported)\n", *source)
		return result.ExitInvalid
	}

	if err := evidence.ValidateOutputPath(*outputPath); err != nil {
		_, _ = fmt.Fprintf(stderr, "output path error: %v\n", err)
		return result.ExitInvalid
	}

	rep, err := promptfoo.IngestFile(*inputPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "ingestion validation error: %s\n", config.RedactSecrets(err.Error()))
		return result.ExitInvalid
	}

	paths, err := evidence.WriteBundle(*outputPath, rep)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "artifact error: %s\n", config.RedactSecrets(err.Error()))
		return result.ExitInternal
	}

	_, _ = fmt.Fprintf(stdout, "INGESTED_SOURCE=%s GATE_STATUS=%s EVIDENCE=%s EXIT_CODE=%d JSON=%s MARKDOWN=%s\n",
		*source, rep.GateStatus, rep.EvidenceQuality, rep.ExitCode, paths.JSONPath, paths.MarkdownPath)
	printDecisionReasonsSummary(stdout, rep)
	return rep.ExitCode
}

func printOutcomeSummary(w io.Writer, mode string, rep *result.Report, paths *evidence.BundlePaths) {
	_, _ = fmt.Fprintf(w, "MODE=%s GATE_STATUS=%s EVIDENCE=%s COMPARISON=%s EXIT_CODE=%d JSON=%s MARKDOWN=%s\n",
		mode, rep.GateStatus, rep.EvidenceQuality, rep.ComparisonStatus, rep.ExitCode, paths.JSONPath, paths.MarkdownPath)
	printDecisionReasonsSummary(w, rep)
}

func printDecisionReasonsSummary(w io.Writer, rep *result.Report) {
	for _, r := range rep.DecisionReasons {
		_, _ = fmt.Fprintf(w, "  [%s/%s] %s: %s\n", strings.ToUpper(r.Severity), r.Category, r.Code, r.Message)
	}
}

func printSubcommandHelp(sub string, stdout, stderr io.Writer) int {
	switch sub {
	case "validate":
		printValidateHelp(stdout)
		return result.ExitPass
	case "run":
		printRunHelp(stdout)
		return result.ExitPass
	case "compare":
		printCompareHelp(stdout)
		return result.ExitPass
	case "ingest":
		printIngestHelp(stdout)
		return result.ExitPass
	case "version":
		printVersionHelp(stdout)
		return result.ExitPass
	default:
		_, _ = fmt.Fprintf(stderr, "error: unknown help topic %q\n\n", sub)
		printUsage(stderr)
		return result.ExitInvalid
	}
}

func printUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, `llm-release-gate — Go-native release qualification CLI for LLM workloads

Usage:
  llm-release-gate <command> [flags]

Commands:
  validate   Validate suite YAML, dataset JSONL, deterministic graders, and optional baseline/candidate
  run        Execute an evaluation suite against a candidate, compare with baseline, and apply release policy
  compare    Compare an existing candidate report against a baseline report offline (no model calls)
  ingest     Normalize external evaluation results into a release-gate report (supported: --source promptfoo)
  version    Display application version, git commit, build metadata, and report schema version
  help       Display help for any command (e.g. 'llm-release-gate help run')

Exit Codes:
  0   PASS            Release gate passed with COMPLETE required evidence
  1   FAIL            Release gate failed (required assertion, threshold, or regression violation)
  2   INVALID_INPUT   Invalid CLI flags, YAML/JSONL configuration, or unsupported schema
  3   BLOCKED         Incomplete/limited evidence, NOT_RUN, or incomparable baseline
  4   INTERNAL_ERROR  Unexpected internal or filesystem error`)
}

func printValidateHelp(w io.Writer) {
	_, _ = fmt.Fprintln(w, `Usage:
  llm-release-gate validate --suite <suite.yaml> [--candidate <candidate.yaml>] [--baseline <report.json>]

Description:
  Validates suite configuration, dataset JSONL records, grader definitions, JSON Schema syntax,
  and optional candidate/baseline files without invoking any model endpoint.

Flags:
  --suite <path>       Path to EvaluationSuite YAML file (required)
  --candidate <path>   Optional path to CandidateConfig YAML file
  --baseline <path>    Optional path to baseline Report JSON file

Example:
  llm-release-gate validate \
    --suite examples/basic/suite.yaml \
    --candidate examples/basic/candidate.yaml \
    --baseline examples/basic/baselines/approved.json`)
}

func printRunHelp(w io.Writer) {
	_, _ = fmt.Fprintln(w, `Usage:
  llm-release-gate run --suite <suite.yaml> --candidate <candidate.yaml> [--baseline <report.json>] [--bundle-manifest <bundle-manifest.json>] [--signing-key <key.pem>] [--signing-key-id <id>] [--attestation-output <file.dsse.json>] --output <dir|file.json>

Description:
  Validates inputs, executes the evaluation dataset against the configured candidate provider,
  grades assertions deterministically, compares against an optional baseline report, evaluates
  the release policy, and writes JSON, Markdown, and optional signed DSSE evidence artifacts.

Flags:
  --suite <path>               Path to EvaluationSuite YAML file (required)
  --candidate <path>           Path to CandidateConfig YAML file (required)
  --baseline <path>            Optional path to approved baseline Report JSON file
  --bundle-manifest <path>     Optional path to bundle-manifest.json (bundle-identity/v1) for native model binding
  --signing-key <path>         Optional path to evaluator PEM private key for native DSSE attestation signing
  --signing-key-id <id>        Optional evaluator key ID for native DSSE attestation signing
  --attestation-output <path>  Optional output path for signed DSSE evaluation attestation
  --output <path>              Output directory or .json file path for generated artifacts (required)

Example:
  llm-release-gate run \
    --suite examples/basic/suite.yaml \
    --candidate examples/basic/candidate.yaml \
    --baseline examples/basic/baselines/approved.json \
    --output artifacts/evaluation/`)
}

func printCompareHelp(w io.Writer) {
	_, _ = fmt.Fprintln(w, `Usage:
  llm-release-gate compare --baseline <report.json> --candidate <report.json> [--suite <suite.yaml>] --output <dir|file.json>

Description:
  Reads existing baseline and candidate JSON reports without invoking any model, verifies
  suite/dataset/grader/execution compatibility, computes quality and latency deltas, applies
  release policy thresholds, and writes comparison JSON and Markdown reports.

Flags:
  --baseline <path>    Path to baseline Report JSON file (required)
  --candidate <path>   Path to candidate Report JSON file (required)
  --suite <path>       Optional path to EvaluationSuite YAML file for regression policy rules
  --output <path>      Output directory or .json file path for comparison artifacts (required)

Example:
  llm-release-gate compare \
    --baseline examples/basic/baselines/approved.json \
    --candidate artifacts/evaluation/report.json \
    --suite examples/basic/suite.yaml \
    --output artifacts/comparison/`)
}

func printIngestHelp(w io.Writer) {
	_, _ = fmt.Fprintln(w, `Usage:
  llm-release-gate ingest --source promptfoo --input <results.json> --output <dir|file.json>

Description:
  Normalizes external evaluation output (Promptfoo v3 JSON schema) into the versioned
  llm-release-gate.report/v1 contract, preserving source provenance and recording unmapped fields.

Flags:
  --source <name>      External evaluator source identifier (supported: "promptfoo") (required)
  --input <path>       Path to external evaluator JSON output file (required)
  --output <path>      Output directory or .json file path for normalized artifacts (required)

Example:
  llm-release-gate ingest \
    --source promptfoo \
    --input testdata/promptfoo/valid-v3.json \
    --output artifacts/promptfoo-normalized/`)
}

func printVersionHelp(w io.Writer) {
	_, _ = fmt.Fprintln(w, `Usage:
  llm-release-gate version [--json]

Description:
  Prints the application version, build type (development vs release-candidate/release),
  git commit SHA, build date, Go toolchain version, target platform, and report schema version.

Flags:
  --json               Format version and build provenance metadata as JSON`)
}
