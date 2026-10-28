package dataset

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadDataset(t *testing.T) {
	tmpDir := t.TempDir()

	validLine1 := `{"id":"case-001","input":{"messages":[{"role":"user","content":"Return JSON status"}]},"assertions":[{"id":"valid-json","type":"json-valid","required":true},{"id":"schema","type":"json-schema","required":true,"config":{"schema":{"type":"object","required":["status"],"properties":{"status":{"type":"string"}},"additionalProperties":false}}}],"tags":["structured"]}`
	validLine2 := `{"id":"case-002","input":{"messages":[{"role":"user","content":"Explain policy"}]},"assertions":[{"id":"has-refund","type":"contains","required":true,"config":{"expected":"refund"}},{"id":"no-pii","type":"not-contains","required":false,"config":{"forbidden":"SSN"}}]}`

	validPath := filepath.Join(tmpDir, "valid.jsonl")
	if err := os.WriteFile(validPath, []byte(validLine1+"\n"+validLine2+"\n"), 0o600); err != nil {
		t.Fatalf("write failed: %v", err)
	}

	ds, err := Load(validPath)
	if err != nil {
		t.Fatalf("expected valid dataset to load, got: %v", err)
	}
	if len(ds.Cases) != 2 {
		t.Errorf("expected 2 cases, got %d", len(ds.Cases))
	}
	if !strings.HasPrefix(ds.Digest, "sha256:") {
		t.Errorf("expected sha256 digest, got %q", ds.Digest)
	}
	if len(ds.Graders) != 4 {
		t.Errorf("expected 4 unique grader identities, got %d", len(ds.Graders))
	}

	tests := []struct {
		name    string
		content string
		wantErr string
	}{
		{
			name:    "duplicate case id on line 2",
			content: validLine1 + "\n" + validLine1 + "\n",
			wantErr: `line 2: duplicate case id "case-001" (first defined on line 1)`,
		},
		{
			name:    "invalid JSON on line 2",
			content: validLine1 + "\n" + `{broken-json` + "\n",
			wantErr: "line 2: invalid JSONL record",
		},
		{
			name:    "unknown grader type on line 1",
			content: `{"id":"c1","input":{"messages":[{"role":"user","content":"hi"}]},"assertions":[{"id":"a1","type":"unknown-grader","required":true}]}`,
			wantErr: `line 1 (case "c1"): assertion "a1": unknown or unsupported grader type "unknown-grader"`,
		},
		{
			name:    "invalid JSON schema definition",
			content: `{"id":"c1","input":{"messages":[{"role":"user","content":"hi"}]},"assertions":[{"id":"a1","type":"json-schema","required":true,"config":{"schema":{"type":"not-a-type"}}}]}`,
			wantErr: `invalid JSON Schema definition`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(tmpDir, tc.name+".jsonl")
			if err := os.WriteFile(p, []byte(tc.content), 0o600); err != nil {
				t.Fatalf("write failed: %v", err)
			}
			_, err := Load(p)
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("expected error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}
