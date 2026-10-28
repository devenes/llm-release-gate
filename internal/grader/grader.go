package grader

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/devenes/llm-release-gate/internal/result"
)

// Version is the deterministic grader engine version.
const Version = "1.0.0"

// Supported deterministic grader types.
const (
	TypeExactMatch       = "exact-match"
	TypeContains         = "contains"
	TypeRequiredContent  = "required-content"
	TypeNotContains      = "not-contains"
	TypeForbiddenContent = "forbidden-content"
	TypeJSONValid        = "json-valid"
	TypeJSONSchema       = "json-schema"
)

var multiSpaceRegex = regexp.MustCompile(`\s+`)

// AssertionSpec defines a single deterministic check configured on a dataset case.
type AssertionSpec struct {
	ID       string         `json:"id" yaml:"id"`
	Type     string         `json:"type" yaml:"type"`
	Required bool           `json:"required" yaml:"required"`
	Config   map[string]any `json:"config,omitempty" yaml:"config,omitempty"`
}

// CanonicalType normalizes supported aliases to their canonical grader type name.
func CanonicalType(t string) (string, bool) {
	switch t {
	case TypeExactMatch:
		return TypeExactMatch, true
	case TypeContains, TypeRequiredContent:
		return TypeContains, true
	case TypeNotContains, TypeForbiddenContent:
		return TypeNotContains, true
	case TypeJSONValid:
		return TypeJSONValid, true
	case TypeJSONSchema:
		return TypeJSONSchema, true
	default:
		return "", false
	}
}

// Identity returns the GraderIdentity for a valid grader type.
func Identity(t string) result.GraderIdentity {
	canon, ok := CanonicalType(t)
	if !ok {
		canon = t
	}
	return result.GraderIdentity{
		Type:    canon,
		Version: Version,
	}
}

// CollectIdentities returns a deterministically sorted, deduplicated slice of grader identities.
func CollectIdentities(types []string) []result.GraderIdentity {
	seen := make(map[string]bool)
	var out []result.GraderIdentity
	for _, t := range types {
		id := Identity(t)
		if !seen[id.Type] {
			seen[id.Type] = true
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Type < out[j].Type
	})
	return out
}

// ValidateAssertion validates an AssertionSpec before any model request is made.
func ValidateAssertion(spec AssertionSpec) error {
	if strings.TrimSpace(spec.ID) == "" {
		return fmt.Errorf("assertion id is required")
	}
	canon, ok := CanonicalType(spec.Type)
	if !ok {
		return fmt.Errorf("assertion %q: unknown or unsupported grader type %q", spec.ID, spec.Type)
	}

	switch canon {
	case TypeExactMatch:
		return validateExactMatchConfig(spec.ID, spec.Config)
	case TypeContains:
		return validateContainsConfig(spec.ID, spec.Config)
	case TypeNotContains:
		return validateNotContainsConfig(spec.ID, spec.Config)
	case TypeJSONValid:
		return validateJSONValidConfig(spec.ID, spec.Config)
	case TypeJSONSchema:
		return validateJSONSchemaConfig(spec.ID, spec.Config)
	default:
		return fmt.Errorf("assertion %q: unsupported grader type %q", spec.ID, spec.Type)
	}
}

// Evaluate executes a validated AssertionSpec against the candidate output string.
func Evaluate(spec AssertionSpec, output string) result.AssertionResult {
	canon, _ := CanonicalType(spec.Type)
	res := result.AssertionResult{
		ID:            spec.ID,
		Type:          canon,
		GraderVersion: Version,
		Required:      spec.Required,
	}

	var passed bool
	var reason string

	switch canon {
	case TypeExactMatch:
		passed, reason = evalExactMatch(spec.Config, output)
	case TypeContains:
		passed, reason = evalContains(spec.Config, output)
	case TypeNotContains:
		passed, reason = evalNotContains(spec.Config, output)
	case TypeJSONValid:
		passed, reason = evalJSONValid(spec.Config, output)
	case TypeJSONSchema:
		passed, reason = evalJSONSchema(spec.Config, output)
	default:
		passed = false
		reason = fmt.Sprintf("unsupported grader type %q", spec.Type)
	}

	res.Passed = passed
	if passed {
		res.Score = 1.0
	} else {
		res.Score = 0.0
	}
	res.Reason = reason
	return res
}

func validateExactMatchConfig(id string, cfg map[string]any) error {
	if len(cfg) == 0 {
		return fmt.Errorf("assertion %q (exact-match): config with 'expected' string is required", id)
	}
	allowed := map[string]bool{
		"expected":           true,
		"caseSensitive":      true,
		"trimWhitespace":     true,
		"collapseWhitespace": true,
	}
	if err := checkAllowedKeys(id, cfg, allowed); err != nil {
		return err
	}
	exp, ok := cfg["expected"].(string)
	if !ok || exp == "" {
		return fmt.Errorf("assertion %q (exact-match): config.expected must be a non-empty string", id)
	}
	return checkBoolKeys(id, cfg, "caseSensitive", "trimWhitespace", "collapseWhitespace")
}

func evalExactMatch(cfg map[string]any, output string) (bool, string) {
	expected, _ := cfg["expected"].(string)
	caseSensitive := boolDefault(cfg, "caseSensitive", true)
	trimWS := boolDefault(cfg, "trimWhitespace", true)
	collapseWS := boolDefault(cfg, "collapseWhitespace", false)

	normOut := normalizeText(output, caseSensitive, trimWS, collapseWS)
	normExp := normalizeText(expected, caseSensitive, trimWS, collapseWS)

	if normOut == normExp {
		return true, "output matched expected value exactly"
	}
	return false, fmt.Sprintf("exact match failed: output did not match expected value %q", truncateSafe(expected, 64))
}

func validateContainsConfig(id string, cfg map[string]any) error {
	if len(cfg) == 0 {
		return fmt.Errorf("assertion %q (contains): config with 'expected' or 'values' is required", id)
	}
	allowed := map[string]bool{
		"expected":           true,
		"values":             true,
		"matchAny":           true,
		"caseSensitive":      true,
		"trimWhitespace":     true,
		"collapseWhitespace": true,
	}
	if err := checkAllowedKeys(id, cfg, allowed); err != nil {
		return err
	}
	terms, err := extractSearchTerms(cfg, "expected", "values")
	if err != nil || len(terms) == 0 {
		return fmt.Errorf("assertion %q (contains): must specify non-empty 'expected' string or 'values' string array", id)
	}
	return checkBoolKeys(id, cfg, "matchAny", "caseSensitive", "trimWhitespace", "collapseWhitespace")
}

func evalContains(cfg map[string]any, output string) (bool, string) {
	terms, _ := extractSearchTerms(cfg, "expected", "values")
	matchAny := boolDefault(cfg, "matchAny", false)
	caseSensitive := boolDefault(cfg, "caseSensitive", true)
	trimWS := boolDefault(cfg, "trimWhitespace", false)
	collapseWS := boolDefault(cfg, "collapseWhitespace", false)

	normOut := normalizeText(output, caseSensitive, trimWS, collapseWS)
	var missing []string
	matchedCount := 0

	for _, term := range terms {
		normTerm := normalizeText(term, caseSensitive, trimWS, collapseWS)
		if strings.Contains(normOut, normTerm) {
			matchedCount++
		} else {
			missing = append(missing, fmt.Sprintf("%q", truncateSafe(term, 48)))
		}
	}

	if matchAny {
		if matchedCount > 0 {
			return true, fmt.Sprintf("output contained at least one required value (%d/%d matched)", matchedCount, len(terms))
		}
		return false, fmt.Sprintf("output did not contain any of the required values: %s", strings.Join(missing, ", "))
	}

	if len(missing) == 0 {
		return true, fmt.Sprintf("output contained all required values (%d/%d)", len(terms), len(terms))
	}
	return false, fmt.Sprintf("output missing required content: %s", strings.Join(missing, ", "))
}

func validateNotContainsConfig(id string, cfg map[string]any) error {
	if len(cfg) == 0 {
		return fmt.Errorf("assertion %q (not-contains): config with 'forbidden' or 'values' is required", id)
	}
	allowed := map[string]bool{
		"forbidden":          true,
		"values":             true,
		"caseSensitive":      true,
		"trimWhitespace":     true,
		"collapseWhitespace": true,
	}
	if err := checkAllowedKeys(id, cfg, allowed); err != nil {
		return err
	}
	terms, err := extractSearchTerms(cfg, "forbidden", "values")
	if err != nil || len(terms) == 0 {
		return fmt.Errorf("assertion %q (not-contains): must specify non-empty 'forbidden' string or 'values' string array", id)
	}
	return checkBoolKeys(id, cfg, "caseSensitive", "trimWhitespace", "collapseWhitespace")
}

func evalNotContains(cfg map[string]any, output string) (bool, string) {
	terms, _ := extractSearchTerms(cfg, "forbidden", "values")
	caseSensitive := boolDefault(cfg, "caseSensitive", true)
	trimWS := boolDefault(cfg, "trimWhitespace", false)
	collapseWS := boolDefault(cfg, "collapseWhitespace", false)

	normOut := normalizeText(output, caseSensitive, trimWS, collapseWS)
	var found []string
	for _, term := range terms {
		normTerm := normalizeText(term, caseSensitive, trimWS, collapseWS)
		if strings.Contains(normOut, normTerm) {
			found = append(found, fmt.Sprintf("%q", truncateSafe(term, 48)))
		}
	}

	if len(found) == 0 {
		return true, "output did not contain any forbidden content"
	}
	return false, fmt.Sprintf("output contained forbidden content: %s", strings.Join(found, ", "))
}

func validateJSONValidConfig(id string, cfg map[string]any) error {
	if len(cfg) == 0 {
		return nil
	}
	allowed := map[string]bool{
		"allowMarkdownCodeBlock": true,
	}
	if err := checkAllowedKeys(id, cfg, allowed); err != nil {
		return err
	}
	return checkBoolKeys(id, cfg, "allowMarkdownCodeBlock")
}

func evalJSONValid(cfg map[string]any, output string) (bool, string) {
	allowCodeBlock := boolDefault(cfg, "allowMarkdownCodeBlock", false)
	candidate := extractJSONCandidate(output, allowCodeBlock)
	if candidate == "" {
		return false, "invalid JSON: output is empty"
	}
	var parsed any
	if err := json.Unmarshal([]byte(candidate), &parsed); err != nil {
		return false, fmt.Sprintf("invalid JSON syntax: %v", err)
	}
	return true, "output is valid JSON"
}

func validateJSONSchemaConfig(id string, cfg map[string]any) error {
	if len(cfg) == 0 {
		return fmt.Errorf("assertion %q (json-schema): config.schema is required", id)
	}
	allowed := map[string]bool{
		"schema":                 true,
		"allowMarkdownCodeBlock": true,
	}
	if err := checkAllowedKeys(id, cfg, allowed); err != nil {
		return err
	}
	if err := checkBoolKeys(id, cfg, "allowMarkdownCodeBlock"); err != nil {
		return err
	}
	rawSchema, exists := cfg["schema"]
	if !exists {
		return fmt.Errorf("assertion %q (json-schema): config.schema is required", id)
	}
	schemaMap, ok := toStringMap(rawSchema)
	if !ok {
		return fmt.Errorf("assertion %q (json-schema): config.schema must be a JSON Schema object", id)
	}
	if err := ValidateSchemaDefinition(schemaMap); err != nil {
		return fmt.Errorf("assertion %q (json-schema): invalid JSON Schema definition: %w", id, err)
	}
	return nil
}

func evalJSONSchema(cfg map[string]any, output string) (bool, string) {
	allowCodeBlock := boolDefault(cfg, "allowMarkdownCodeBlock", false)
	candidate := extractJSONCandidate(output, allowCodeBlock)
	if candidate == "" {
		return false, "JSON Schema validation failed: output is empty"
	}
	var parsed any
	if err := json.Unmarshal([]byte(candidate), &parsed); err != nil {
		return false, fmt.Sprintf("JSON Schema validation failed: output is not valid JSON: %v", err)
	}
	schemaMap, ok := toStringMap(cfg["schema"])
	if !ok {
		return false, "JSON Schema validation failed: missing schema object"
	}
	if err := ValidateValueAgainstSchema(parsed, schemaMap); err != nil {
		return false, fmt.Sprintf("JSON Schema validation failed: %v", err)
	}
	return true, "output conforms to JSON Schema"
}

func extractJSONCandidate(output string, allowCodeBlock bool) string {
	trimmed := strings.TrimSpace(output)
	if !allowCodeBlock {
		return trimmed
	}
	if strings.HasPrefix(trimmed, "```") {
		lines := strings.Split(trimmed, "\n")
		if len(lines) >= 3 && strings.HasSuffix(strings.TrimSpace(lines[len(lines)-1]), "```") {
			return strings.TrimSpace(strings.Join(lines[1:len(lines)-1], "\n"))
		}
	}
	return trimmed
}

func normalizeText(s string, caseSensitive, trimWS, collapseWS bool) string {
	out := s
	if trimWS {
		out = strings.TrimSpace(out)
	}
	if collapseWS {
		out = multiSpaceRegex.ReplaceAllString(out, " ")
	}
	if !caseSensitive {
		out = strings.ToLower(out)
	}
	return out
}

func extractSearchTerms(cfg map[string]any, singleKey, multiKey string) ([]string, error) {
	var terms []string
	if singleRaw, hasSingle := cfg[singleKey]; hasSingle {
		str, ok := singleRaw.(string)
		if !ok || str == "" {
			return nil, fmt.Errorf("%s must be a non-empty string", singleKey)
		}
		terms = append(terms, str)
	}
	if multiRaw, hasMulti := cfg[multiKey]; hasMulti {
		slice, err := toStringSlice(multiRaw)
		if err != nil || len(slice) == 0 {
			return nil, fmt.Errorf("%s must be a non-empty array of strings", multiKey)
		}
		for _, item := range slice {
			if item == "" {
				return nil, fmt.Errorf("%s cannot contain empty strings", multiKey)
			}
			terms = append(terms, item)
		}
	}
	return terms, nil
}

func checkAllowedKeys(id string, cfg map[string]any, allowed map[string]bool) error {
	for k := range cfg {
		if !allowed[k] {
			return fmt.Errorf("assertion %q: unknown or unsupported config field %q", id, k)
		}
	}
	return nil
}

func checkBoolKeys(id string, cfg map[string]any, keys ...string) error {
	for _, k := range keys {
		if v, exists := cfg[k]; exists {
			if _, ok := v.(bool); !ok {
				return fmt.Errorf("assertion %q: config.%s must be a boolean", id, k)
			}
		}
	}
	return nil
}

func boolDefault(cfg map[string]any, key string, def bool) bool {
	if cfg == nil {
		return def
	}
	if v, exists := cfg[key]; exists {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return def
}

func truncateSafe(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "..."
}
