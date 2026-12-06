package evidence

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devenes/llm-release-gate/internal/config"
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
	idDocBytes, err := json.Marshal(idDoc)
	if err != nil {
		t.Fatalf("marshal idDoc: %v", err)
	}
	idDocRaw, err := CanonicalizeJSON(idDocBytes)
	if err != nil {
		t.Fatalf("CanonicalizeJSON idDoc: %v", err)
	}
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

	// Verify BindCandidateToBundleID behavior (populate, idempotent match, conflict).
	cand := &config.CandidateConfig{}
	if err := BindCandidateToBundleID(cand, bundleID); err != nil {
		t.Fatalf("BindCandidateToBundleID failed: %v", err)
	}
	if cand.Metadata.Metadata[MetadataKeyModelBundleID] != bundleID {
		t.Fatalf("expected metadata %q=%s, got %q", MetadataKeyModelBundleID, bundleID, cand.Metadata.Metadata[MetadataKeyModelBundleID])
	}
	if err := BindCandidateToBundleID(cand, bundleID); err != nil {
		t.Fatalf("idempotent BindCandidateToBundleID failed: %v", err)
	}
	otherBundleID := "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if err := BindCandidateToBundleID(cand, otherBundleID); !errors.Is(err, ErrBundleIDConflict) {
		t.Fatalf("expected ErrBundleIDConflict, got %v", err)
	}

	// Verify ResolveAttestationOutputPath handling.
	if got := ResolveAttestationOutputPath("/tmp/out", "/tmp/custom.dsse.json"); got != "/tmp/custom.dsse.json" {
		t.Errorf("unexpected explicit path: %q", got)
	}
	if got := ResolveAttestationOutputPath("/tmp/out/report.json", ""); got != "/tmp/out/report.dsse.json" {
		t.Errorf("unexpected lowercase .json path: %q", got)
	}
	if got := ResolveAttestationOutputPath("/tmp/out/REPORT.JSON", ""); got != "/tmp/out/REPORT.dsse.json" {
		t.Errorf("unexpected uppercase .JSON path: %q", got)
	}
	if got := ResolveAttestationOutputPath("/tmp/out/", ""); got != filepath.Join("/tmp/out", "evaluation.dsse.json") {
		t.Errorf("unexpected directory output path: %q", got)
	}

	// Verify ValidateSigningKeyPEM rejects malformed PEM.
	if err := ValidateSigningKeyPEM([]byte("not-a-pem"), ""); !errors.Is(err, ErrInvalidSigningKey) {
		t.Fatalf("expected ErrInvalidSigningKey for malformed PEM, got %v", err)
	}

	rep := &result.Report{
		SchemaVersion: result.SchemaVersion,
		RunID:         "run-attest-001",
		Timestamp:     "2026-11-04T09:00:00Z",
		ToolVersion:   "0.2.0",
		Suite:         result.SuiteMetadata{Name: "attest-suite", Version: "1.0.0", Digest: "sha256:3333333333333333333333333333333333333333333333333333333333333333"},
		Dataset:       result.DatasetMetadata{Digest: "sha256:4444444444444444444444444444444444444444444444444444444444444444", CaseCount: 1},
		Candidate: result.SubjectIdentity{
			Name:     "cand-attested",
			Provider: "fake",
			Model:    "fake-v1",
			Digest:   "sha256:5555555555555555555555555555555555555555555555555555555555555555",
			Metadata: map[string]string{MetadataKeyModelBundleID: bundleID},
		},
		Execution:       result.ExecutionProfile{Mode: "native", Timeout: "10s", Concurrency: 1, Repetitions: 1},
		Evaluator:       result.EvaluatorIdentity{Name: "llm-release-gate-native", Version: "1.0.0"},
		GateStatus:      result.GatePass,
		EvidenceQuality: result.EvidenceComplete,
		ExitCode:        result.ExitPass,
	}
	reportBytes, err := json.Marshal(rep)
	if err != nil {
		t.Fatalf("marshal report: %v", err)
	}

	// Test Ed25519 DSSE signing & cryptographic verification.
	edPub, edPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519 key: %v", err)
	}
	edPKCS8, err := x509.MarshalPKCS8PrivateKey(edPriv)
	if err != nil {
		t.Fatalf("marshal ed25519 pkcs8: %v", err)
	}
	edPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: edPKCS8})
	if err := ValidateSigningKeyPEM(edPEM, "eval-ed25519"); err != nil {
		t.Fatalf("ValidateSigningKeyPEM ed25519 failed: %v", err)
	}

	dsseBytes, fp, err := SignNativeEvaluationAttestation(reportBytes, rep, bundleID, edPEM, "eval-ed25519", "2026-11-04T09:05:00Z")
	if err != nil {
		t.Fatalf("SignNativeEvaluationAttestation (ed25519) failed: %v", err)
	}
	if !strings.HasPrefix(fp, "sha256:") {
		t.Fatalf("expected sha256 signer fingerprint, got %q", fp)
	}

	var env DSSEEnvelope
	if err := json.Unmarshal(dsseBytes, &env); err != nil {
		t.Fatalf("unmarshal DSSE envelope: %v", err)
	}
	if env.PayloadType != InTotoPayloadType || len(env.Signatures) != 1 || env.Signatures[0].KeyID != "eval-ed25519" {
		t.Fatalf("unexpected DSSE envelope metadata: %+v", env)
	}
	stmtBytes, err := base64.StdEncoding.DecodeString(env.Payload)
	if err != nil {
		t.Fatalf("decode DSSE payload: %v", err)
	}
	sigBytes, err := base64.StdEncoding.DecodeString(env.Signatures[0].Sig)
	if err != nil {
		t.Fatalf("decode DSSE signature: %v", err)
	}
	if !ed25519.Verify(edPub, dssePAE(env.PayloadType, stmtBytes), sigBytes) {
		t.Fatalf("ed25519 DSSE signature verification failed")
	}

	var stmt InTotoStatement
	if err := json.Unmarshal(stmtBytes, &stmt); err != nil {
		t.Fatalf("unmarshal in-toto statement: %v", err)
	}
	if stmt.Type != InTotoStatementV1Type || stmt.PredicateType != EvaluationEvidencePredicateType {
		t.Fatalf("unexpected in-toto statement header: type=%q predicateType=%q", stmt.Type, stmt.PredicateType)
	}
	if len(stmt.Subject) != 1 || stmt.Subject[0].Digest["sha256"] != strings.TrimPrefix(bundleID, "sha256:") {
		t.Fatalf("unexpected in-toto subject: %+v", stmt.Subject)
	}
	var pred EvaluationEvidencePredicate
	if err := json.Unmarshal(stmt.Predicate, &pred); err != nil {
		t.Fatalf("unmarshal predicate: %v", err)
	}
	if pred.ModelBundleID != bundleID || pred.GateStatus != "PASS" || pred.BindingMode != BindingModeNativeEvaluator {
		t.Fatalf("unexpected evaluation predicate: %+v", pred)
	}

	// Test ECDSA P-256 DSSE signing & verification.
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate ecdsa key: %v", err)
	}
	ecDER, err := x509.MarshalECPrivateKey(ecKey)
	if err != nil {
		t.Fatalf("marshal ecdsa key: %v", err)
	}
	ecPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: ecDER})
	ecDSSE, _, err := SignNativeEvaluationAttestation(reportBytes, rep, bundleID, ecPEM, "", "2026-11-04T09:05:00Z")
	if err != nil {
		t.Fatalf("SignNativeEvaluationAttestation (ecdsa) failed: %v", err)
	}
	var ecEnv DSSEEnvelope
	if err := json.Unmarshal(ecDSSE, &ecEnv); err != nil {
		t.Fatalf("unmarshal ecdsa DSSE envelope: %v", err)
	}
	ecStmtBytes, _ := base64.StdEncoding.DecodeString(ecEnv.Payload)
	ecSigBytes, _ := base64.StdEncoding.DecodeString(ecEnv.Signatures[0].Sig)
	ecHash := sha256.Sum256(dssePAE(ecEnv.PayloadType, ecStmtBytes))
	if !ecdsa.VerifyASN1(&ecKey.PublicKey, ecHash[:], ecSigBytes) {
		t.Fatalf("ecdsa P-256 DSSE signature verification failed")
	}

	// Conflicting candidate bundle ID must be rejected during signing.
	if _, _, err := SignNativeEvaluationAttestation(reportBytes, rep, otherBundleID, edPEM, "", ""); !errors.Is(err, ErrBundleIDConflict) {
		t.Fatalf("expected ErrBundleIDConflict on mismatched bundle ID, got %v", err)
	}
}
