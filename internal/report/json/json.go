package jsonreport

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/devenes/llm-release-gate/internal/config"
	"github.com/devenes/llm-release-gate/internal/result"
)

// Render serializes a validated Report into formatted JSON bytes.
func Render(rep *result.Report) ([]byte, error) {
	if err := rep.Validate(); err != nil {
		return nil, fmt.Errorf("cannot render invalid report: %w", err)
	}
	raw, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("failed to marshal JSON report: %w", err)
	}
	raw = append(raw, '\n')
	if config.ContainsSecretPattern(string(raw)) {
		return nil, fmt.Errorf("security violation: rendered JSON report contains a detected secret pattern")
	}
	return raw, nil
}

// Write serializes and writes a Report to the given file path.
func Write(path string, rep *result.Report) ([]byte, error) {
	raw, err := Render(rep)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("failed to create report directory: %w", err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return nil, fmt.Errorf("failed to write JSON report %q: %w", path, err)
	}
	return raw, nil
}
