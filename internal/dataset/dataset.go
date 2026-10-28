package dataset

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/devenes/llm-release-gate/internal/config"
	"github.com/devenes/llm-release-gate/internal/grader"
	"github.com/devenes/llm-release-gate/internal/result"
)

var validMessageRoles = map[string]bool{
	"system":    true,
	"user":      true,
	"assistant": true,
	"developer": true,
}

// Dataset represents a loaded and validated JSONL evaluation dataset.
type Dataset struct {
	Path    string                  `json:"path"`
	Digest  string                  `json:"digest"`
	Cases   []TestCase              `json:"cases"`
	Graders []result.GraderIdentity `json:"graders"`
}

// TestCase represents a single evaluation case loaded from a JSONL line.
type TestCase struct {
	ID         string                 `json:"id"`
	LineNumber int                    `json:"-"`
	Required   bool                   `json:"required"`
	Input      CaseInput              `json:"input"`
	Assertions []grader.AssertionSpec `json:"assertions"`
	Tags       []string               `json:"tags,omitempty"`
	Metadata   map[string]any         `json:"metadata,omitempty"`
}

// CaseInput holds the prompt messages sent to the model provider.
type CaseInput struct {
	Messages []Message `json:"messages"`
}

// Message is a single chat message with role and content.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type rawTestCase struct {
	ID         string             `json:"id"`
	Required   *bool              `json:"required,omitempty"`
	Input      CaseInput          `json:"input"`
	Assertions []rawAssertionSpec `json:"assertions"`
	Tags       []string           `json:"tags,omitempty"`
	Metadata   map[string]any     `json:"metadata,omitempty"`
}

type rawAssertionSpec struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Required *bool          `json:"required,omitempty"`
	Config   map[string]any `json:"config,omitempty"`
}

// Load reads, parses, and validates a JSONL dataset file.
func Load(path string) (*Dataset, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("dataset path is required")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read dataset file %q: %w", path, err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, fmt.Errorf("dataset file %q is empty", path)
	}

	digest := config.ComputeNormalizedSHA256(raw)
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	// Allow up to 4 MB per JSONL line
	buf := make([]byte, 0, 64*1024)
	scanner.Buffer(buf, 4*1024*1024)

	seenIDs := make(map[string]int)
	var cases []TestCase
	var graderTypes []string
	lineNum := 0

	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		dec := json.NewDecoder(strings.NewReader(line))
		dec.DisallowUnknownFields()

		var rawCase rawTestCase
		if err := dec.Decode(&rawCase); err != nil {
			return nil, fmt.Errorf("dataset %q line %d: invalid JSONL record: %w", path, lineNum, err)
		}
		if dec.More() {
			return nil, fmt.Errorf("dataset %q line %d: multiple JSON objects on a single line are not allowed", path, lineNum)
		}

		caseID := strings.TrimSpace(rawCase.ID)
		if caseID == "" {
			return nil, fmt.Errorf("dataset %q line %d: case 'id' is required", path, lineNum)
		}
		if prevLine, exists := seenIDs[caseID]; exists {
			return nil, fmt.Errorf("dataset %q line %d: duplicate case id %q (first defined on line %d)", path, lineNum, caseID, prevLine)
		}
		seenIDs[caseID] = lineNum

		if len(rawCase.Input.Messages) == 0 {
			return nil, fmt.Errorf("dataset %q line %d (case %q): input.messages must contain at least one message", path, lineNum, caseID)
		}
		for msgIdx, msg := range rawCase.Input.Messages {
			if !validMessageRoles[msg.Role] {
				return nil, fmt.Errorf("dataset %q line %d (case %q): input.messages[%d].role %q is invalid (expected user, system, assistant, or developer)", path, lineNum, caseID, msgIdx, msg.Role)
			}
			if strings.TrimSpace(msg.Content) == "" {
				return nil, fmt.Errorf("dataset %q line %d (case %q): input.messages[%d].content cannot be empty", path, lineNum, caseID, msgIdx)
			}
			if config.ContainsSecretPattern(msg.Content) {
				return nil, fmt.Errorf("dataset %q line %d (case %q): input.messages[%d].content appears to contain a literal credential", path, lineNum, caseID, msgIdx)
			}
		}

		if len(rawCase.Assertions) == 0 {
			return nil, fmt.Errorf("dataset %q line %d (case %q): at least one assertion is required", path, lineNum, caseID)
		}

		seenAssertions := make(map[string]bool, len(rawCase.Assertions))
		assertions := make([]grader.AssertionSpec, 0, len(rawCase.Assertions))
		for _, ra := range rawCase.Assertions {
			req := true
			if ra.Required != nil {
				req = *ra.Required
			}
			spec := grader.AssertionSpec{
				ID:       strings.TrimSpace(ra.ID),
				Type:     strings.TrimSpace(ra.Type),
				Required: req,
				Config:   ra.Config,
			}
			if err := grader.ValidateAssertion(spec); err != nil {
				return nil, fmt.Errorf("dataset %q line %d (case %q): %w", path, lineNum, caseID, err)
			}
			if seenAssertions[spec.ID] {
				return nil, fmt.Errorf("dataset %q line %d (case %q): duplicate assertion id %q", path, lineNum, caseID, spec.ID)
			}
			seenAssertions[spec.ID] = true
			assertions = append(assertions, spec)
			graderTypes = append(graderTypes, spec.Type)
		}

		caseReq := true
		if rawCase.Required != nil {
			caseReq = *rawCase.Required
		}

		cases = append(cases, TestCase{
			ID:         caseID,
			LineNumber: lineNum,
			Required:   caseReq,
			Input:      rawCase.Input,
			Assertions: assertions,
			Tags:       rawCase.Tags,
			Metadata:   rawCase.Metadata,
		})
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("error scanning dataset %q: %w", path, err)
	}
	if len(cases) == 0 {
		return nil, fmt.Errorf("dataset %q contains no test cases", path)
	}

	return &Dataset{
		Path:    path,
		Digest:  digest,
		Cases:   cases,
		Graders: grader.CollectIdentities(graderTypes),
	}, nil
}
