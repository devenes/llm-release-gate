package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadSuiteValidation(t *testing.T) {
	tmpDir := t.TempDir()
	datasetPath := filepath.Join(tmpDir, "cases.jsonl")
	if err := os.WriteFile(datasetPath, []byte(`{"id":"c1","input":{"messages":[{"role":"user","content":"hi"}]},"assertions":[{"id":"a1","type":"json-valid","required":true}]}`+"\n"), 0o600); err != nil {
		t.Fatalf("failed to write dummy dataset: %v", err)
	}

	validYAML := `apiVersion: llm-release-gate/v1
kind: EvaluationSuite
metadata:
  name: customer-assistant
  version: "1.0.0"
dataset:
  path: ./cases.jsonl
execution:
  timeout: 15s
  concurrency: 1
  repetitions: 1
  warmupRequests: 0
policy:
  requireAllCases: true
  onIncomplete: block
  onInsufficientSamples: block
  minPassRate: 1.0
artifacts:
  includeRawOutputs: false
`
	suitePath := filepath.Join(tmpDir, "suite.yaml")
	if err := os.WriteFile(suitePath, []byte(validYAML), 0o600); err != nil {
		t.Fatalf("failed to write suite: %v", err)
	}

	suite, err := LoadSuite(suitePath)
	if err != nil {
		t.Fatalf("expected valid suite to load, got: %v", err)
	}
	if !strings.HasPrefix(suite.Digest, "sha256:") {
		t.Errorf("expected sha256 digest, got %q", suite.Digest)
	}

	invalidCases := []struct {
		name    string
		content string
		wantErr string
	}{
		{
			name:    "unknown field rejected",
			content: validYAML + "\nunknownSetting: true\n",
			wantErr: "field unknownSetting not found",
		},
		{
			name:    "unsupported apiVersion",
			content: strings.ReplaceAll(validYAML, "llm-release-gate/v1", "v2"),
			wantErr: "unsupported apiVersion",
		},
		{
			name:    "unsupported concurrency > 1",
			content: strings.ReplaceAll(validYAML, "concurrency: 1", "concurrency: 4"),
			wantErr: "execution.concurrency must be 1",
		},
		{
			name:    "invalid timeout",
			content: strings.ReplaceAll(validYAML, "timeout: 15s", "timeout: -5s"),
			wantErr: "execution.timeout",
		},
		{
			name:    "invalid minPassRate > 1",
			content: strings.ReplaceAll(validYAML, "minPassRate: 1.0", "minPassRate: 1.5"),
			wantErr: "policy.minPassRate",
		},
		{
			name:    "invalid onIncomplete pass",
			content: strings.ReplaceAll(validYAML, "onIncomplete: block", "onIncomplete: pass"),
			wantErr: "policy.onIncomplete",
		},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(tmpDir, tc.name+".yaml")
			if err := os.WriteFile(p, []byte(tc.content), 0o600); err != nil {
				t.Fatalf("write failed: %v", err)
			}
			_, err := LoadSuite(p)
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("expected error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestLoadCandidateAndSecretRedaction(t *testing.T) {
	tmpDir := t.TempDir()

	validCandidate := `apiVersion: llm-release-gate/v1
kind: CandidateConfig
metadata:
  name: candidate-v1
  version: "1.0.0"
provider:
  type: openai-compatible
  model: gpt-4o-mini
  endpoint: http://127.0.0.1:8080/v1/chat/completions
  apiKeyEnv: TEST_OPENAI_API_KEY
`
	candPath := filepath.Join(tmpDir, "candidate.yaml")
	if err := os.WriteFile(candPath, []byte(validCandidate), 0o600); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	if _, err := LoadCandidate(candPath); err != nil {
		t.Fatalf("expected valid candidate to load, got %v", err)
	}

	leakedKeyCandidate := strings.ReplaceAll(validCandidate, "TEST_OPENAI_API_KEY", "sk-proj-1234567890abcdef")
	leakedPath := filepath.Join(tmpDir, "leaked.yaml")
	if err := os.WriteFile(leakedPath, []byte(leakedKeyCandidate), 0o600); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	if _, err := LoadCandidate(leakedPath); err == nil {
		t.Fatalf("expected literal secret in apiKeyEnv to fail validation")
	}

	redacted := RedactSecrets("Authorization: Bearer my-secret-token-value and sk-1234567890abcdef", "custom-secret-val")
	if strings.Contains(redacted, "my-secret-token-value") || strings.Contains(redacted, "sk-1234567890abcdef") {
		t.Errorf("expected secrets to be redacted, got %q", redacted)
	}

	missingKeyEnvCand := `
apiVersion: llm-release-gate/v1
kind: CandidateConfig
metadata:
  name: require-key-missing-env
provider:
  type: openai-compatible
  model: test-model
  endpoint: https://example.com/v1/chat/completions
  requireApiKey: true
`
	missingKeyEnvPath := filepath.Join(tmpDir, "missing-key-env.yaml")
	if err := os.WriteFile(missingKeyEnvPath, []byte(missingKeyEnvCand), 0o600); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	if _, err := LoadCandidate(missingKeyEnvPath); err == nil {
		t.Fatalf("expected requireApiKey: true without apiKeyEnv to fail validation")
	}
}
