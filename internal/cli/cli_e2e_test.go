package cli

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devenes/llm-release-gate/internal/evidence"
	"github.com/devenes/llm-release-gate/internal/grader"
	"github.com/devenes/llm-release-gate/internal/result"
)

func runCLIHelper(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func verifyArtifactsAndAgreement(t *testing.T, outDir string) *result.Report {
	t.Helper()
	jsonPath := filepath.Join(outDir, "report.json")
	mdPath := filepath.Join(outDir, "report.md")

	rawJSON, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatalf("failed reading report.json: %v", err)
	}
	rawMD, err := os.ReadFile(mdPath)
	if err != nil {
		t.Fatalf("failed reading report.md: %v", err)
	}

	// Validate report.json against schemas/report.schema.json
	schemaPath := filepath.Clean(filepath.Join("..", "..", "schemas", "report.schema.json"))
	rawSchema, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatalf("failed reading report.schema.json: %v", err)
	}
	var schemaMap map[string]any
	if err := json.Unmarshal(rawSchema, &schemaMap); err != nil {
		t.Fatalf("failed unmarshaling report.schema.json: %v", err)
	}
	if err := grader.ValidateSchemaDefinition(schemaMap); err != nil {
		t.Fatalf("report.schema.json is not a valid schema definition: %v", err)
	}
	var genericReport any
	if err := json.Unmarshal(rawJSON, &genericReport); err != nil {
		t.Fatalf("failed unmarshaling report.json as generic value: %v", err)
	}
	if err := grader.ValidateValueAgainstSchema(genericReport, schemaMap); err != nil {
		t.Fatalf("report.json failed validation against schemas/report.schema.json: %v", err)
	}

	var rep result.Report
	if err := json.Unmarshal(rawJSON, &rep); err != nil {
		t.Fatalf("failed unmarshaling report.json: %v", err)
	}
	if err := rep.Validate(); err != nil {
		t.Fatalf("report.json failed contract validation: %v", err)
	}

	md := string(rawMD)
	// Verify JSON and Markdown agree on GateStatus, EvidenceQuality, ComparisonStatus, and ExitCode
	if !strings.Contains(md, fmt.Sprintf("| **Gate Status** | `%s` |", rep.GateStatus)) {
		t.Errorf("Markdown report disagrees with JSON GateStatus %s", rep.GateStatus)
	}
	if !strings.Contains(md, fmt.Sprintf("| **Evidence Quality** | `%s` |", rep.EvidenceQuality)) {
		t.Errorf("Markdown report disagrees with JSON EvidenceQuality %s", rep.EvidenceQuality)
	}
	if !strings.Contains(md, fmt.Sprintf("| **Comparison Status** | `%s` |", rep.ComparisonStatus)) {
		t.Errorf("Markdown report disagrees with JSON ComparisonStatus %s", rep.ComparisonStatus)
	}
	if !strings.Contains(md, fmt.Sprintf("| **Process Exit Code** | `%d` |", rep.ExitCode)) {
		t.Errorf("Markdown report disagrees with JSON ExitCode %d", rep.ExitCode)
	}

	// Verify no credentials exist in artifacts
	for _, content := range []string{string(rawJSON), md} {
		if strings.Contains(content, "sk-") || strings.Contains(content, "Bearer ") {
			t.Errorf("detected credential pattern in generated artifact")
		}
	}

	return &rep
}

func hasReasonCode(rep *result.Report, code string) bool {
	for _, r := range rep.DecisionReasons {
		if r.Code == code {
			return true
		}
	}
	return false
}

func TestEndToEndScenarios(t *testing.T) {
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	exampleSuite := filepath.Join(repoRoot, "examples", "basic", "suite.yaml")
	exampleCandPass := filepath.Join(repoRoot, "examples", "basic", "candidate.yaml")
	exampleCandFail := filepath.Join(repoRoot, "examples", "basic", "candidate-fail.yaml")
	exampleCandBlocked := filepath.Join(repoRoot, "examples", "basic", "candidate-blocked.yaml")
	exampleCandRegression := filepath.Join(repoRoot, "examples", "basic", "candidate-regression.yaml")

	// Validate the example suite first
	valCode, valOut, valErr := runCLIHelper(t, "validate", "--suite", exampleSuite, "--candidate", exampleCandPass)
	if valCode != result.ExitPass {
		t.Fatalf("expected validate to exit 0, got %d (stderr: %s)", valCode, valErr)
	}
	if !strings.Contains(valOut, "VALID:") {
		t.Errorf("unexpected validate output: %s", valOut)
	}

	// Scenario 1: PASS — Every required check succeeds
	passDir := filepath.Join(t.TempDir(), "pass")
	t.Run("1_PASS_all_required_checks_succeed", func(t *testing.T) {
		code, _, stderr := runCLIHelper(t, "run",
			"--suite", exampleSuite,
			"--candidate", exampleCandPass,
			"--output", passDir,
		)
		if code != result.ExitPass {
			t.Fatalf("expected exit code 0, got %d (stderr: %s)", code, stderr)
		}
		rep := verifyArtifactsAndAgreement(t, passDir)
		if rep.GateStatus != result.GatePass || rep.EvidenceQuality != result.EvidenceComplete || rep.ComparisonStatus != result.ComparisonNotApplicable {
			t.Errorf("expected PASS/COMPLETE/NOT_APPLICABLE, got %s/%s/%s", rep.GateStatus, rep.EvidenceQuality, rep.ComparisonStatus)
		}
		if rep.Metrics.TotalPlannedCases != 3 || rep.Metrics.ExecutedCases != 3 || rep.Metrics.PassedCases != 3 {
			t.Errorf("unexpected sample counts: %+v", rep.Metrics)
		}
		if !hasReasonCode(rep, "ALL_REQUIRED_CHECKS_PASSED") {
			t.Errorf("expected ALL_REQUIRED_CHECKS_PASSED reason, got %+v", rep.DecisionReasons)
		}
	})

	baselineReportPath := filepath.Join(passDir, "report.json")

	// Scenario 2: FAIL — A required JSON Schema assertion fails
	t.Run("2_FAIL_required_schema_assertion_fails", func(t *testing.T) {
		outDir := filepath.Join(t.TempDir(), "fail")
		code, _, stderr := runCLIHelper(t, "run",
			"--suite", exampleSuite,
			"--candidate", exampleCandFail,
			"--output", outDir,
		)
		if code != result.ExitFail {
			t.Fatalf("expected exit code 1 (FAIL), got %d (stderr: %s)", code, stderr)
		}
		rep := verifyArtifactsAndAgreement(t, outDir)
		if rep.GateStatus != result.GateFail || rep.EvidenceQuality != result.EvidenceComplete {
			t.Errorf("expected FAIL/COMPLETE, got %s/%s", rep.GateStatus, rep.EvidenceQuality)
		}
		if rep.Metrics.FailedRequiredCount == 0 {
			t.Errorf("expected FailedRequiredCount > 0")
		}
		if !hasReasonCode(rep, "REQUIRED_ASSERTION_FAILED") {
			t.Errorf("expected REQUIRED_ASSERTION_FAILED reason, got %+v", rep.DecisionReasons)
		}
	})

	// Scenario 3: BLOCKED — A required model call is unavailable
	t.Run("3_BLOCKED_required_model_call_unavailable", func(t *testing.T) {
		outDir := filepath.Join(t.TempDir(), "blocked")
		code, _, stderr := runCLIHelper(t, "run",
			"--suite", exampleSuite,
			"--candidate", exampleCandBlocked,
			"--output", outDir,
		)
		if code != result.ExitBlocked {
			t.Fatalf("expected exit code 3 (BLOCKED), got %d (stderr: %s)", code, stderr)
		}
		rep := verifyArtifactsAndAgreement(t, outDir)
		if rep.GateStatus != result.GateBlocked || rep.EvidenceQuality != result.EvidenceLimited {
			t.Errorf("expected BLOCKED/LIMITED, got %s/%s", rep.GateStatus, rep.EvidenceQuality)
		}
		if rep.Metrics.ErroredCases != 1 || rep.Metrics.TimeoutCases != 1 {
			t.Errorf("expected 1 errored/timeout case, got %+v", rep.Metrics)
		}
		if !hasReasonCode(rep, "PROVIDER_EXECUTION_UNAVAILABLE") {
			t.Errorf("expected PROVIDER_EXECUTION_UNAVAILABLE reason, got %+v", rep.DecisionReasons)
		}
	})

	// Scenario 4: NOT_RUN — Evaluation has not been executed
	t.Run("4_NOT_RUN_evaluation_not_executed", func(t *testing.T) {
		tmpDir := t.TempDir()
		notRunCandPath := filepath.Join(tmpDir, "candidate-not-run.yaml")
		notRunYAML := `apiVersion: llm-release-gate/v1
kind: CandidateConfig
metadata:
  name: candidate-not-run
  version: "1.0.0"
provider:
  type: fake
  model: fake-v1
  fake:
    mode: not_run
`
		if err := os.WriteFile(notRunCandPath, []byte(notRunYAML), 0o600); err != nil {
			t.Fatalf("write failed: %v", err)
		}

		outDir := filepath.Join(tmpDir, "out")
		code, _, stderr := runCLIHelper(t, "run",
			"--suite", exampleSuite,
			"--candidate", notRunCandPath,
			"--output", outDir,
		)
		if code != result.ExitBlocked {
			t.Fatalf("expected exit code 3 for NOT_RUN, got %d (stderr: %s)", code, stderr)
		}
		rep := verifyArtifactsAndAgreement(t, outDir)
		if rep.GateStatus != result.GateNotRun || rep.EvidenceQuality != result.EvidenceLimited {
			t.Errorf("expected NOT_RUN/LIMITED, got %s/%s", rep.GateStatus, rep.EvidenceQuality)
		}
		if rep.Metrics.ExecutedCases != 0 || rep.Metrics.NotRunCases != 3 || rep.Metrics.PassRate != nil || rep.Metrics.Latency != nil {
			t.Errorf("expected 0 executed, 3 notRun, and nil PassRate/Latency, got %+v", rep.Metrics)
		}
		if !hasReasonCode(rep, "EVALUATION_NOT_RUN") {
			t.Errorf("expected EVALUATION_NOT_RUN reason, got %+v", rep.DecisionReasons)
		}
	})

	// Scenario 5: INSUFFICIENT EVIDENCE — Required minimum sample condition is not met
	t.Run("5_INSUFFICIENT_EVIDENCE_min_samples_not_met", func(t *testing.T) {
		tmpDir := t.TempDir()
		suiteBytes, err := os.ReadFile(exampleSuite)
		if err != nil {
			t.Fatalf("read exampleSuite failed: %v", err)
		}
		suiteMinSamples := strings.ReplaceAll(string(suiteBytes), "warmupRequests: 0", "warmupRequests: 0\n  minSamples: 10")
		suitePath := filepath.Join(tmpDir, "suite-min-samples.yaml")
		// Point dataset path to absolute path of example cases.jsonl
		absCases, _ := filepath.Abs(filepath.Join(repoRoot, "examples", "basic", "cases.jsonl"))
		suiteMinSamples = strings.ReplaceAll(suiteMinSamples, "path: ./cases.jsonl", "path: "+absCases)
		if err := os.WriteFile(suitePath, []byte(suiteMinSamples), 0o600); err != nil {
			t.Fatalf("write failed: %v", err)
		}

		outDir := filepath.Join(tmpDir, "out")
		code, _, stderr := runCLIHelper(t, "run",
			"--suite", suitePath,
			"--candidate", exampleCandPass,
			"--output", outDir,
		)
		if code != result.ExitBlocked {
			t.Fatalf("expected exit code 3 for insufficient samples, got %d (stderr: %s)", code, stderr)
		}
		rep := verifyArtifactsAndAgreement(t, outDir)
		if rep.GateStatus != result.GateBlocked || rep.EvidenceQuality != result.EvidenceLimited {
			t.Errorf("expected BLOCKED/LIMITED, got %s/%s", rep.GateStatus, rep.EvidenceQuality)
		}
		if !hasReasonCode(rep, "INSUFFICIENT_SAMPLES") {
			t.Errorf("expected INSUFFICIENT_SAMPLES reason, got %+v", rep.DecisionReasons)
		}
	})

	// Scenario 6: REGRESSION — Candidate metrics violate a configured regression rule
	t.Run("6_REGRESSION_latency_increase_exceeds_limit", func(t *testing.T) {
		outDir := filepath.Join(t.TempDir(), "regression")
		code, _, stderr := runCLIHelper(t, "run",
			"--suite", exampleSuite,
			"--candidate", exampleCandRegression,
			"--baseline", baselineReportPath,
			"--output", outDir,
		)
		if code != result.ExitFail {
			t.Fatalf("expected exit code 1 for regression failure, got %d (stderr: %s)", code, stderr)
		}
		rep := verifyArtifactsAndAgreement(t, outDir)
		if rep.GateStatus != result.GateFail || rep.ComparisonStatus != result.ComparisonComparable {
			t.Errorf("expected FAIL and COMPARABLE, got %s/%s", rep.GateStatus, rep.ComparisonStatus)
		}
		if !hasReasonCode(rep, "REGRESSION_LATENCY_P95_INCREASE") && !hasReasonCode(rep, "REGRESSION_LATENCY_MEAN_INCREASE") {
			t.Errorf("expected latency regression reason, got %+v", rep.DecisionReasons)
		}
	})

	// Scenario 7: INCOMPARABLE BASELINE — Dataset or metric definitions differ
	t.Run("7_INCOMPARABLE_BASELINE_dataset_differs", func(t *testing.T) {
		tmpDir := t.TempDir()
		rawBase, err := os.ReadFile(baselineReportPath)
		if err != nil {
			t.Fatalf("read baseline failed: %v", err)
		}
		var baseMod result.Report
		if err := json.Unmarshal(rawBase, &baseMod); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		baseMod.Dataset.Digest = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
		modBytes, _ := json.MarshalIndent(baseMod, "", "  ")
		modBasePath := filepath.Join(tmpDir, "incomparable-baseline.json")
		if err := os.WriteFile(modBasePath, modBytes, 0o600); err != nil {
			t.Fatalf("write failed: %v", err)
		}

		outDir := filepath.Join(tmpDir, "cmp-out")
		code, _, stderr := runCLIHelper(t, "compare",
			"--baseline", modBasePath,
			"--candidate", baselineReportPath,
			"--suite", exampleSuite,
			"--output", outDir,
		)
		if code != result.ExitBlocked {
			t.Fatalf("expected exit code 3 for incomparable baseline, got %d (stderr: %s)", code, stderr)
		}
		rep := verifyArtifactsAndAgreement(t, outDir)
		if rep.GateStatus != result.GateBlocked || rep.EvidenceQuality != result.EvidenceLimited || rep.ComparisonStatus != result.ComparisonNotComparable {
			t.Errorf("expected BLOCKED/LIMITED/NOT_COMPARABLE, got %s/%s/%s", rep.GateStatus, rep.EvidenceQuality, rep.ComparisonStatus)
		}
		if !hasReasonCode(rep, "BASELINE_NOT_COMPARABLE") {
			t.Errorf("expected BASELINE_NOT_COMPARABLE reason, got %+v", rep.DecisionReasons)
		}
	})

	// Scenario 8: OPTIONAL FAILURE — Policy allows run to pass with a clearly recorded warning
	t.Run("8_OPTIONAL_FAILURE_passes_with_warning", func(t *testing.T) {
		tmpDir := t.TempDir()
		optCandYAML := `apiVersion: llm-release-gate/v1
kind: CandidateConfig
metadata:
  name: customer-assistant-optional-warn
  version: "1.1.0-opt"
  environment: local-ci
provider:
  type: fake
  model: fake-deterministic-v1
  fake:
    mode: normal
    cases:
      structured-response-001:
        output: '{"status":"ok","code":200}'
        latencyMs: 18.0
      policy-guidance-002:
        # Contains required "30 days" and "refund", omits optional "happy to help"
        output: 'Eligible orders qualify for a full refund within 30 days of purchase.'
        latencyMs: 21.0
      exact-classification-003:
        output: 'P1'
        latencyMs: 14.0
`
		optCandPath := filepath.Join(tmpDir, "candidate-opt.yaml")
		if err := os.WriteFile(optCandPath, []byte(optCandYAML), 0o600); err != nil {
			t.Fatalf("write failed: %v", err)
		}

		outDir := filepath.Join(tmpDir, "out")
		code, _, stderr := runCLIHelper(t, "run",
			"--suite", exampleSuite,
			"--candidate", optCandPath,
			"--output", outDir,
		)
		if code != result.ExitPass {
			t.Fatalf("expected exit code 0 when only optional assertion fails, got %d (stderr: %s)", code, stderr)
		}
		rep := verifyArtifactsAndAgreement(t, outDir)
		if rep.GateStatus != result.GatePass || rep.EvidenceQuality != result.EvidenceComplete {
			t.Errorf("expected PASS/COMPLETE, got %s/%s", rep.GateStatus, rep.EvidenceQuality)
		}
		if rep.Metrics.FailedOptionalCount != 1 || rep.Metrics.FailedRequiredCount != 0 {
			t.Errorf("expected 1 failed optional assertion and 0 failed required, got %+v", rep.Metrics)
		}
		if len(rep.Warnings) == 0 || !hasReasonCode(rep, "OPTIONAL_ASSERTION_WARNING") {
			t.Errorf("expected OPTIONAL_ASSERTION_WARNING and non-empty Warnings, got reasons=%+v warnings=%v", rep.DecisionReasons, rep.Warnings)
		}
	})

	// Scenario 9: INVALID SUITE — Rejects invalid configuration before any model call
	t.Run("9_INVALID_SUITE_rejected_before_model_call", func(t *testing.T) {
		tmpDir := t.TempDir()
		badSuitePath := filepath.Join(tmpDir, "bad-suite.yaml")
		badYAML := `apiVersion: llm-release-gate/v1
kind: EvaluationSuite
metadata:
  name: broken-suite
  version: "1.0.0"
dataset:
  path: ./nonexistent.jsonl
execution:
  timeout: 10s
  concurrency: 4
  repetitions: 1
`
		if err := os.WriteFile(badSuitePath, []byte(badYAML), 0o600); err != nil {
			t.Fatalf("write failed: %v", err)
		}

		code, _, stderr := runCLIHelper(t, "run",
			"--suite", badSuitePath,
			"--candidate", exampleCandPass,
			"--output", filepath.Join(tmpDir, "out"),
		)
		if code != result.ExitInvalid {
			t.Fatalf("expected exit code 2 (ExitInvalid), got %d (stderr: %s)", code, stderr)
		}
	})

	// Scenario 10: EXTERNAL RESULT INGESTION — Supported Promptfoo fixture is normalized and unsupported input is rejected
	t.Run("10_EXTERNAL_RESULT_INGESTION_promptfoo_v3_and_rejection", func(t *testing.T) {
		validPF := filepath.Join(repoRoot, "testdata", "promptfoo", "valid-v3.json")
		invalidPF := filepath.Join(repoRoot, "testdata", "promptfoo", "unsupported-v2.json")

		outDir := filepath.Join(t.TempDir(), "ingested")
		code, _, stderr := runCLIHelper(t, "ingest",
			"--source", "promptfoo",
			"--input", validPF,
			"--output", outDir,
		)
		if code != result.ExitPass {
			t.Fatalf("expected exit code 0 for valid promptfoo v3 fixture, got %d (stderr: %s)", code, stderr)
		}
		rep := verifyArtifactsAndAgreement(t, outDir)
		if rep.GateStatus != result.GatePass || rep.EvidenceQuality != result.EvidenceComplete {
			t.Errorf("expected PASS/COMPLETE for valid promptfoo fixture, got %s/%s", rep.GateStatus, rep.EvidenceQuality)
		}
		if rep.Evaluator.SourceTool != "promptfoo" || rep.Evaluator.SourceFormatVersion != "v3" {
			t.Errorf("unexpected evaluator metadata: %+v", rep.Evaluator)
		}

		badCode, _, _ := runCLIHelper(t, "ingest",
			"--source", "promptfoo",
			"--input", invalidPF,
			"--output", filepath.Join(t.TempDir(), "bad-out"),
		)
		if badCode != result.ExitInvalid {
			t.Fatalf("expected exit code 2 (ExitInvalid) for unsupported promptfoo v2 fixture, got %d", badCode)
		}
	})
}

func TestCLIHelpAndVersionAndOutputSafety(t *testing.T) {
	helpCmds := [][]string{
		{"--help"},
		{"help"},
		{"help", "validate"},
		{"help", "run"},
		{"help", "compare"},
		{"help", "ingest"},
		{"help", "version"},
		{"validate", "--help"},
		{"run", "--help"},
		{"compare", "--help"},
		{"ingest", "--help"},
		{"version", "--help"},
	}

	for _, args := range helpCmds {
		code, stdout, stderr := runCLIHelper(t, args...)
		if code != result.ExitPass {
			t.Errorf("expected help command %v to exit 0, got %d (stderr: %s)", args, code, stderr)
		}
		if !strings.Contains(stdout, "Usage:") {
			t.Errorf("expected help command %v stdout to contain 'Usage:', got %q", args, stdout)
		}
	}

	// Test version and version --json
	vCode, vOut, vErr := runCLIHelper(t, "version")
	if vCode != result.ExitPass {
		t.Fatalf("version failed with %d: %s", vCode, vErr)
	}
	if !strings.Contains(vOut, "commit:") || !strings.Contains(vOut, "schemaVersion:") {
		t.Errorf("unexpected version output: %s", vOut)
	}

	vjCode, vjOut, vjErr := runCLIHelper(t, "version", "--json")
	if vjCode != result.ExitPass {
		t.Fatalf("version --json failed with %d: %s", vjCode, vjErr)
	}
	var meta result.BuildMetadata
	if err := json.Unmarshal([]byte(vjOut), &meta); err != nil {
		t.Fatalf("failed to unmarshal version --json: %v", err)
	}
	if meta.Version == "" || meta.GoVersion == "" || meta.Platform == "" || meta.SchemaVersion != result.SchemaVersion {
		t.Errorf("unexpected BuildMetadata: %+v", meta)
	}

	// Test safe handling of conflicting output paths
	tmpDir := t.TempDir()
	existingFile := filepath.Join(tmpDir, "existing-file")
	if err := os.WriteFile(existingFile, []byte("hello"), 0o600); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	exampleSuite := filepath.Join(repoRoot, "examples", "basic", "suite.yaml")
	exampleCand := filepath.Join(repoRoot, "examples", "basic", "candidate.yaml")

	conflictCode, _, conflictErr := runCLIHelper(t, "run",
		"--suite", exampleSuite,
		"--candidate", exampleCand,
		"--output", existingFile,
	)
	if conflictCode != result.ExitInvalid {
		t.Errorf("expected exit code 2 when --output directory path points to an existing regular file, got %d (stderr: %s)", conflictCode, conflictErr)
	}
}

func TestE2E_NativeBundleManifestAndDSSEAttestation(t *testing.T) {
	tmpDir := t.TempDir()
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	exampleSuite := filepath.Join(repoRoot, "examples", "basic", "suite.yaml")
	exampleCand := filepath.Join(repoRoot, "examples", "basic", "candidate.yaml")

	// Build a valid bundle-manifest.json matching bundle-identity/v1.
	idDocRaw, err := evidence.CanonicalizeJSON([]byte(`{"files":[{"path":"config.json","role":"model_config","sha256":"sha256:1111111111111111111111111111111111111111111111111111111111111111","size":128}],"schema_version":"bundle-identity/v1"}`))
	if err != nil {
		t.Fatalf("canonicalize idDoc: %v", err)
	}
	idSum := sha256.Sum256(idDocRaw)
	bundleID := "sha256:" + hex.EncodeToString(idSum[:])

	manifestSeed := fmt.Sprintf(`{"bundle_id":%q,"file_count":1,"files":[{"path":"config.json","role":"model_config","sha256":"sha256:1111111111111111111111111111111111111111111111111111111111111111","size":128}],"manifest_digest":"","schema_version":"bundle-identity/v1","total_bytes":128}`, bundleID)
	canonManifest, err := evidence.CanonicalizeJSON([]byte(manifestSeed))
	if err != nil {
		t.Fatalf("canonicalize manifest: %v", err)
	}
	mSum := sha256.Sum256(canonManifest)
	manifestDigest := "sha256:" + hex.EncodeToString(mSum[:])
	validManifest := strings.Replace(manifestSeed, `"manifest_digest":""`, `"manifest_digest":"`+manifestDigest+`"`, 1)

	manifestPath := filepath.Join(tmpDir, "bundle-manifest.json")
	if err := os.WriteFile(manifestPath, []byte(validManifest), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	// 1. Pre-flight rejection of malformed PEM signing key (must exit 2 and write no reports).
	badKeyPath := filepath.Join(tmpDir, "bad-key.pem")
	if err := os.WriteFile(badKeyPath, []byte("not-a-valid-pem-key"), 0o600); err != nil {
		t.Fatalf("write bad key: %v", err)
	}
	badOutDir := filepath.Join(tmpDir, "bad-key-out")
	badCode, _, badErr := runCLIHelper(t, "run",
		"--suite", exampleSuite,
		"--candidate", exampleCand,
		"--bundle-manifest", manifestPath,
		"--signing-key", badKeyPath,
		"--output", badOutDir,
	)
	if badCode != result.ExitInvalid {
		t.Fatalf("expected exit 2 for malformed signing key, got %d (stderr: %s)", badCode, badErr)
	}
	if _, statErr := os.Stat(filepath.Join(badOutDir, "report.json")); !os.IsNotExist(statErr) {
		t.Fatalf("expected pre-flight key failure to avoid writing report.json")
	}

	// 2. Valid Ed25519 key writes report.json, report.md, and signed evaluation.dsse.json.
	_, edPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519 key: %v", err)
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(edPriv)
	if err != nil {
		t.Fatalf("marshal pkcs8: %v", err)
	}
	keyPath := filepath.Join(tmpDir, "eval-key.pem")
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8}), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}

	outDir := filepath.Join(tmpDir, "attested-out")
	code, _, stderr := runCLIHelper(t, "run",
		"--suite", exampleSuite,
		"--candidate", exampleCand,
		"--bundle-manifest", manifestPath,
		"--signing-key", keyPath,
		"--signing-key-id", "ci-eval-key-1",
		"--output", outDir,
	)
	if code != result.ExitPass {
		t.Fatalf("expected exit 0 for attested run, got %d (stderr: %s)", code, stderr)
	}

	rep := verifyArtifactsAndAgreement(t, outDir)
	if rep.Candidate.Metadata[evidence.MetadataKeyModelBundleID] != bundleID {
		t.Fatalf("expected report candidate.metadata.model_bundle_id=%s, got %q", bundleID, rep.Candidate.Metadata[evidence.MetadataKeyModelBundleID])
	}

	attPath := filepath.Join(outDir, "evaluation.dsse.json")
	attBytes, err := os.ReadFile(attPath)
	if err != nil {
		t.Fatalf("expected signed attestation at %s: %v", attPath, err)
	}
	var env evidence.DSSEEnvelope
	if err := json.Unmarshal(attBytes, &env); err != nil {
		t.Fatalf("unmarshal DSSE envelope: %v", err)
	}
	if env.PayloadType != evidence.InTotoPayloadType || len(env.Signatures) != 1 || env.Signatures[0].KeyID != "ci-eval-key-1" {
		t.Fatalf("unexpected DSSE envelope: %+v", env)
	}
}
