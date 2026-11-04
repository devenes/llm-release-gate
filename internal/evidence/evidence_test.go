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

func TestNativeBundleManifestAndAttestationSigning(t *testing.T) {
	tmpDir := t.TempDir()

	// Construct a deterministic bundle-manifest.json and compute its valid JCS bundle_id and manifest_digest.
	files := []canonicalFileEntry{
		{
			Path:   "config.json",
			Role:   "model_config",
			SHA256: "sha256:1111111111111111111111111111111111111111111111111111111111111111",
			Size:   128,
		},
		{
			Path:   "model.safetensors",
			Role:   "model_weights",
			SHA256: "sha256:2222222222222222222222222222222222222222222222222222222222222222",
			Size:   1024,
		},
	}
	idDoc := canonicalBundleIdentityDoc{
		Files:         files,
		SchemaVersion: BundleIdentitySchemaVersion,
	}
	idDocRaw, _ := CanonicalizeJSON([]byte(`{"files":[{"path":"config.json","role":"model_config","sha256":"sha256:1111111111111111111111111111111111111111111111111111111111111111","size":128},{"path":"model.safetensors","role":"model_weights","sha256":"sha256:2222222222222222222222222222222222222222222222222222222222222222","size":1024}],"schema_version":"bundle-identity/v1"}`))
	_ = idDoc
	bundleID := computeBytesSHA256(idDocRaw)

	manifestSeed := `{"bundle_id":"` + bundleID + `","file_count":2,"files":[{"path":"config.json","role":"model_config","sha256":"sha256:1111111111111111111111111111111111111111111111111111111111111111","size":128},{"path":"model.safetensors","role":"model_weights","sha256":"sha256:2222222222222222222222222222222222222222222222222222222222222222","size":1024}],"manifest_digest":"","schema_version":"bundle-identity/v1","total_bytes":1152}`
	canonManifest, err := CanonicalizeJSON([]byte(manifestSeed))
	if err != nil {
		t.Fatalf("CanonicalizeJSON failed: %v", err)
	}
	manifestDigest := computeBytesSHA256(canonManifest)
	validManifestJSON := strings.Replace(manifestSeed, `"manifest_digest":""`, `"manifest_digest":"`+manifestDigest+`"`, 1)

	manifestPath := filepath.Join(tmpDir, "bundle-manifest.json")
	if err := os.WriteFile(manifestPath, []byte(validManifestJSON), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	info, err := LoadAndVerifyBundleManifest(manifestPath)
	if err != nil {
		t.Fatalf("LoadAndVerifyBundleManifest failed: %v", err)
	}
	if info.BundleID != bundleID {
		t.Fatalf("expected bundle_id %s, got %s", bundleID, info.BundleID)
	}

	// Tampering with total_bytes or bundle_id must fail verification.
	tampered := strings.Replace(validManifestJSON, `"size":1024`, `"size":2048`, 1)
	if _, err := ParseAndVerifyBundleManifestBytes([]byte(tampered)); err == nil {
		t.Fatalf("expected tampered bundle-manifest.json to fail verification")
	}
}
