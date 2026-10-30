package evidence

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/devenes/llm-release-gate/internal/config"
	jsonreport "github.com/devenes/llm-release-gate/internal/report/json"
	"github.com/devenes/llm-release-gate/internal/report/markdown"
	"github.com/devenes/llm-release-gate/internal/result"
)

// BundlePaths holds the written file paths for generated report artifacts.
type BundlePaths struct {
	JSONPath     string
	MarkdownPath string
}

// ValidateOutputPath verifies that outputPath is non-empty and does not conflict with
// existing file/directory types before an evaluation is executed.
func ValidateOutputPath(outputPath string) error {
	clean := strings.TrimSpace(outputPath)
	if clean == "" {
		return fmt.Errorf("output path is required")
	}

	if strings.HasSuffix(strings.ToLower(clean), ".json") {
		if info, err := os.Stat(clean); err == nil && info.IsDir() {
			return fmt.Errorf("output path %q ends with .json but is an existing directory", clean)
		}
		mdPath := strings.TrimSuffix(clean, filepath.Ext(clean)) + ".md"
		if info, err := os.Stat(mdPath); err == nil && info.IsDir() {
			return fmt.Errorf("companion Markdown output path %q is an existing directory", mdPath)
		}
		parent := filepath.Dir(clean)
		if info, err := os.Stat(parent); err == nil && !info.IsDir() {
			return fmt.Errorf("parent of output path %q (%q) is an existing file, not a directory", clean, parent)
		}
		return nil
	}

	if info, err := os.Stat(clean); err == nil && !info.IsDir() {
		return fmt.Errorf("output directory path %q is an existing regular file (specify a directory path or a file ending in .json)", clean)
	}
	return nil
}

// WriteBundle writes both the JSON and Markdown report artifacts to outputPath.
// If outputPath ends with ".json", it writes the JSON file at outputPath and the Markdown file alongside it with ".md".
// Otherwise, outputPath is treated as an artifact directory where "report.json" and "report.md" are written.
func WriteBundle(outputPath string, rep *result.Report) (*BundlePaths, error) {
	if err := ValidateOutputPath(outputPath); err != nil {
		return nil, err
	}

	var jsonPath, mdPath string
	if strings.HasSuffix(strings.ToLower(outputPath), ".json") {
		jsonPath = outputPath
		mdPath = strings.TrimSuffix(outputPath, filepath.Ext(outputPath)) + ".md"
	} else {
		if err := os.MkdirAll(outputPath, 0o755); err != nil {
			return nil, fmt.Errorf("failed to create output directory %q: %w", outputPath, err)
		}
		jsonPath = filepath.Join(outputPath, "report.json")
		mdPath = filepath.Join(outputPath, "report.md")
	}

	// Render Markdown first so we can record its SHA-256 in the JSON report's Artifacts list
	mdBytes, err := markdown.Write(mdPath, rep)
	if err != nil {
		return nil, err
	}

	rep.Artifacts = []result.ArtifactReference{
		{
			Name:   filepath.Base(mdPath),
			Role:   "markdown-report",
			Path:   mdPath,
			SHA256: config.ComputeNormalizedSHA256(mdBytes),
		},
	}

	if _, err := jsonreport.Write(jsonPath, rep); err != nil {
		return nil, err
	}

	return &BundlePaths{
		JSONPath:     jsonPath,
		MarkdownPath: mdPath,
	}, nil
}
