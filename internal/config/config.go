package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// SupportedAPIVersion is the required apiVersion for v1 configuration files.
const SupportedAPIVersion = "llm-release-gate/v1"

// Supported configuration kinds.
const (
	KindEvaluationSuite = "EvaluationSuite"
	KindCandidateConfig = "CandidateConfig"
)

// Supported provider types.
const (
	ProviderFake             = "fake"
	ProviderOpenAICompatible = "openai-compatible"
)

// Supported policy failure actions when evidence is incomplete or incompatible.
const (
	ActionBlock = "block"
	ActionFail  = "fail"
)

var envVarNameRegex = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// SecretPatterns matches common credential prefixes or patterns that must never appear in configs, logs, or reports.
var secretValuePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\bsk-[a-z0-9_\-]{8,}`),
	regexp.MustCompile(`(?i)\bgh[pousr]_[a-z0-9]{12,}`),
	regexp.MustCompile(`(?i)Bearer\s+[A-Za-z0-9\-._~+/]+=*`),
}

// EvaluationSuite represents the parsed and validated suite YAML file.
type EvaluationSuite struct {
	APIVersion string          `yaml:"apiVersion"`
	Kind       string          `yaml:"kind"`
	Metadata   SuiteMetadata   `yaml:"metadata"`
	Dataset    DatasetConfig   `yaml:"dataset"`
	Execution  ExecutionConfig `yaml:"execution"`
	Policy     PolicyConfig    `yaml:"policy"`
	Artifacts  ArtifactsConfig `yaml:"artifacts"`

	// Computed metadata populated during LoadSuite
	SourcePath          string        `yaml:"-"`
	Digest              string        `yaml:"-"`
	ResolvedDatasetPath string        `yaml:"-"`
	ParsedTimeout       time.Duration `yaml:"-"`
}

// SuiteMetadata contains the suite identity.
type SuiteMetadata struct {
	Name        string `yaml:"name"`
	Version     string `yaml:"version"`
	Description string `yaml:"description,omitempty"`
}

// DatasetConfig points to the JSONL dataset file.
type DatasetConfig struct {
	Path string `yaml:"path"`
}

// ExecutionConfig defines timeout, concurrency, and sampling parameters.
type ExecutionConfig struct {
	Timeout        string `yaml:"timeout"`
	Concurrency    int    `yaml:"concurrency"`
	Repetitions    int    `yaml:"repetitions"`
	WarmupRequests int    `yaml:"warmupRequests"`
	MinSamples     *int   `yaml:"minSamples,omitempty"`
}

// PolicyConfig defines the release-gate qualification rules.
type PolicyConfig struct {
	RequireAllCases       *bool            `yaml:"requireAllCases,omitempty"`
	OnIncomplete          string           `yaml:"onIncomplete,omitempty"`
	OnInsufficientSamples string           `yaml:"onInsufficientSamples,omitempty"`
	AllowOptionalFailures *bool            `yaml:"allowOptionalFailures,omitempty"`
	MinPassRate           *float64         `yaml:"minPassRate,omitempty"`
	MaxErrorRate          *float64         `yaml:"maxErrorRate,omitempty"`
	MaxTimeoutRate        *float64         `yaml:"maxTimeoutRate,omitempty"`
	MaxLatencyP95Ms       *float64         `yaml:"maxLatencyP95Ms,omitempty"`
	MaxLatencyMeanMs      *float64         `yaml:"maxLatencyMeanMs,omitempty"`
	Regression            RegressionPolicy `yaml:"regression,omitempty"`
}

// RegressionPolicy defines baseline comparison thresholds.
type RegressionPolicy struct {
	RequireComparableBaseline     *bool    `yaml:"requireComparableBaseline,omitempty"`
	OnIncomparableBaseline        string   `yaml:"onIncomparableBaseline,omitempty"`
	RequirePerformanceComparable  *bool    `yaml:"requirePerformanceComparable,omitempty"`
	MaxPassRateDrop               *float64 `yaml:"maxPassRateDrop,omitempty"`
	MaxErrorRateIncrease          *float64 `yaml:"maxErrorRateIncrease,omitempty"`
	MaxLatencyP95IncreasePercent  *float64 `yaml:"maxLatencyP95IncreasePercent,omitempty"`
	MaxLatencyMeanIncreasePercent *float64 `yaml:"maxLatencyMeanIncreasePercent,omitempty"`
}

// ArtifactsConfig controls report privacy and output options.
type ArtifactsConfig struct {
	IncludeRawOutputs bool `yaml:"includeRawOutputs"`
}

// CandidateConfig represents the target model/prompt/provider configuration under evaluation.
type CandidateConfig struct {
	APIVersion string            `yaml:"apiVersion"`
	Kind       string            `yaml:"kind"`
	Metadata   CandidateMetadata `yaml:"metadata"`
	Provider   ProviderConfig    `yaml:"provider"`

	// Computed metadata populated during LoadCandidate
	SourcePath string `yaml:"-"`
	Digest     string `yaml:"-"`
}

// CandidateMetadata identifies the candidate release artifact.
type CandidateMetadata struct {
	Name        string            `yaml:"name"`
	Version     string            `yaml:"version,omitempty"`
	Environment string            `yaml:"environment,omitempty"`
	Metadata    map[string]string `yaml:"metadata,omitempty"`
}

// ProviderConfig specifies the model endpoint or deterministic test provider.
type ProviderConfig struct {
	Type             string              `yaml:"type"`
	Model            string              `yaml:"model"`
	Endpoint         string              `yaml:"endpoint,omitempty"`
	APIKeyEnv        string              `yaml:"apiKeyEnv,omitempty"`
	RequireAPIKey    bool                `yaml:"requireApiKey,omitempty"`
	MaxResponseBytes int64               `yaml:"maxResponseBytes,omitempty"`
	Temperature      *float64            `yaml:"temperature,omitempty"`
	MaxTokens        *int                `yaml:"maxTokens,omitempty"`
	SystemPrompt     string              `yaml:"systemPrompt,omitempty"`
	Fake             *FakeProviderConfig `yaml:"fake,omitempty"`
}

// FakeProviderConfig configures deterministic offline behavior for testing.
type FakeProviderConfig struct {
	Mode             string                    `yaml:"mode,omitempty"` // "normal" (default), "not_run"
	DefaultResponse  string                    `yaml:"defaultResponse,omitempty"`
	DefaultLatencyMs float64                   `yaml:"defaultLatencyMs,omitempty"`
	Cases            map[string]FakeCaseConfig `yaml:"cases,omitempty"`
}

// FakeCaseConfig configures the deterministic response for a specific dataset case ID.
type FakeCaseConfig struct {
	Output           string   `yaml:"output,omitempty"`
	LatencyMs        *float64 `yaml:"latencyMs,omitempty"`
	TTFTMs           *float64 `yaml:"ttftMs,omitempty"`
	PromptTokens     *int     `yaml:"promptTokens,omitempty"`
	CompletionTokens *int     `yaml:"completionTokens,omitempty"`
	TotalTokens      *int     `yaml:"totalTokens,omitempty"`
	ErrorCategory    string   `yaml:"errorCategory,omitempty"`
	ErrorMessage     string   `yaml:"errorMessage,omitempty"`
	StatusCode       int      `yaml:"statusCode,omitempty"`
	Skip             bool     `yaml:"skip,omitempty"`
	NotRun           bool     `yaml:"notRun,omitempty"`
}

// ComputeNormalizedSHA256 computes a deterministic SHA-256 digest ("sha256:<hex>")
// over LF-normalized file bytes.
func ComputeNormalizedSHA256(raw []byte) string {
	normalized := bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	sum := sha256.Sum256(normalized)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// LoadSuite reads, parses, and validates an EvaluationSuite YAML file.
func LoadSuite(path string) (*EvaluationSuite, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("suite path is required")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read suite file %q: %w", path, err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, fmt.Errorf("suite file %q is empty", path)
	}

	var suite EvaluationSuite
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&suite); err != nil {
		return nil, fmt.Errorf("invalid YAML in suite %q: %w", path, err)
	}

	suite.SourcePath = path
	suite.Digest = ComputeNormalizedSHA256(raw)

	if err := suite.Validate(); err != nil {
		return nil, fmt.Errorf("suite %q validation failed: %w", path, err)
	}

	baseDir := filepath.Dir(path)
	if filepath.IsAbs(suite.Dataset.Path) {
		suite.ResolvedDatasetPath = suite.Dataset.Path
	} else {
		suite.ResolvedDatasetPath = filepath.Clean(filepath.Join(baseDir, suite.Dataset.Path))
	}

	info, err := os.Stat(suite.ResolvedDatasetPath)
	if err != nil {
		return nil, fmt.Errorf("suite %q dataset path %q is not accessible: %w", path, suite.ResolvedDatasetPath, err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("suite %q dataset path %q is a directory, expected a JSONL file", path, suite.ResolvedDatasetPath)
	}

	return &suite, nil
}

// Validate checks all fields and policy constraints of an EvaluationSuite.
func (s *EvaluationSuite) Validate() error {
	if s.APIVersion != SupportedAPIVersion {
		return fmt.Errorf("unsupported apiVersion %q (expected %q)", s.APIVersion, SupportedAPIVersion)
	}
	if s.Kind != KindEvaluationSuite {
		return fmt.Errorf("unsupported kind %q (expected %q)", s.Kind, KindEvaluationSuite)
	}
	if strings.TrimSpace(s.Metadata.Name) == "" {
		return fmt.Errorf("metadata.name is required")
	}
	if strings.TrimSpace(s.Metadata.Version) == "" {
		return fmt.Errorf("metadata.version is required")
	}
	if strings.TrimSpace(s.Dataset.Path) == "" {
		return fmt.Errorf("dataset.path is required")
	}

	// Execution validation
	if strings.TrimSpace(s.Execution.Timeout) == "" {
		return fmt.Errorf("execution.timeout is required (e.g. 30s)")
	}
	dur, err := time.ParseDuration(s.Execution.Timeout)
	if err != nil || dur <= 0 {
		return fmt.Errorf("execution.timeout %q must be a positive duration", s.Execution.Timeout)
	}
	s.ParsedTimeout = dur

	if s.Execution.Concurrency != 1 {
		return fmt.Errorf("execution.concurrency must be 1 (got %d; values != 1 are rejected in deterministic v1 execution)", s.Execution.Concurrency)
	}
	if s.Execution.Repetitions < 1 || s.Execution.Repetitions > 100 {
		return fmt.Errorf("execution.repetitions must be between 1 and 100 (got %d)", s.Execution.Repetitions)
	}
	if s.Execution.WarmupRequests < 0 || s.Execution.WarmupRequests > 20 {
		return fmt.Errorf("execution.warmupRequests must be between 0 and 20 (got %d)", s.Execution.WarmupRequests)
	}
	if s.Execution.MinSamples != nil && *s.Execution.MinSamples < 1 {
		return fmt.Errorf("execution.minSamples must be >= 1 when specified (got %d)", *s.Execution.MinSamples)
	}

	// Apply defaults and validate Policy
	if s.Policy.RequireAllCases == nil {
		def := true
		s.Policy.RequireAllCases = &def
	}
	if s.Policy.AllowOptionalFailures == nil {
		def := true
		s.Policy.AllowOptionalFailures = &def
	}
	if s.Policy.OnIncomplete == "" {
		s.Policy.OnIncomplete = ActionBlock
	}
	if s.Policy.OnIncomplete != ActionBlock && s.Policy.OnIncomplete != ActionFail {
		return fmt.Errorf("policy.onIncomplete must be %q or %q (got %q)", ActionBlock, ActionFail, s.Policy.OnIncomplete)
	}

	if s.Policy.OnInsufficientSamples == "" {
		s.Policy.OnInsufficientSamples = ActionBlock
	}
	if s.Policy.OnInsufficientSamples != ActionBlock && s.Policy.OnInsufficientSamples != ActionFail {
		return fmt.Errorf("policy.onInsufficientSamples must be %q or %q (got %q)", ActionBlock, ActionFail, s.Policy.OnInsufficientSamples)
	}

	if s.Policy.MinPassRate == nil {
		def := 1.0
		s.Policy.MinPassRate = &def
	}
	if *s.Policy.MinPassRate < 0.0 || *s.Policy.MinPassRate > 1.0 {
		return fmt.Errorf("policy.minPassRate must be in range [0.0, 1.0] (got %v)", *s.Policy.MinPassRate)
	}

	if s.Policy.MaxErrorRate != nil && (*s.Policy.MaxErrorRate < 0.0 || *s.Policy.MaxErrorRate > 1.0) {
		return fmt.Errorf("policy.maxErrorRate must be in range [0.0, 1.0] (got %v)", *s.Policy.MaxErrorRate)
	}
	if s.Policy.MaxTimeoutRate != nil && (*s.Policy.MaxTimeoutRate < 0.0 || *s.Policy.MaxTimeoutRate > 1.0) {
		return fmt.Errorf("policy.maxTimeoutRate must be in range [0.0, 1.0] (got %v)", *s.Policy.MaxTimeoutRate)
	}
	if s.Policy.MaxLatencyP95Ms != nil && *s.Policy.MaxLatencyP95Ms <= 0 {
		return fmt.Errorf("policy.maxLatencyP95Ms must be > 0 (got %v)", *s.Policy.MaxLatencyP95Ms)
	}
	if s.Policy.MaxLatencyMeanMs != nil && *s.Policy.MaxLatencyMeanMs <= 0 {
		return fmt.Errorf("policy.maxLatencyMeanMs must be > 0 (got %v)", *s.Policy.MaxLatencyMeanMs)
	}

	// Regression policy validation
	if s.Policy.Regression.RequireComparableBaseline == nil {
		def := true
		s.Policy.Regression.RequireComparableBaseline = &def
	}
	if s.Policy.Regression.OnIncomparableBaseline == "" {
		s.Policy.Regression.OnIncomparableBaseline = ActionBlock
	}
	if s.Policy.Regression.OnIncomparableBaseline != ActionBlock && s.Policy.Regression.OnIncomparableBaseline != ActionFail {
		return fmt.Errorf("policy.regression.onIncomparableBaseline must be %q or %q (got %q)", ActionBlock, ActionFail, s.Policy.Regression.OnIncomparableBaseline)
	}
	if s.Policy.Regression.MaxPassRateDrop != nil && (*s.Policy.Regression.MaxPassRateDrop < 0.0 || *s.Policy.Regression.MaxPassRateDrop > 1.0) {
		return fmt.Errorf("policy.regression.maxPassRateDrop must be in range [0.0, 1.0] (got %v)", *s.Policy.Regression.MaxPassRateDrop)
	}
	if s.Policy.Regression.MaxErrorRateIncrease != nil && (*s.Policy.Regression.MaxErrorRateIncrease < 0.0 || *s.Policy.Regression.MaxErrorRateIncrease > 1.0) {
		return fmt.Errorf("policy.regression.maxErrorRateIncrease must be in range [0.0, 1.0] (got %v)", *s.Policy.Regression.MaxErrorRateIncrease)
	}
	if s.Policy.Regression.MaxLatencyP95IncreasePercent != nil && *s.Policy.Regression.MaxLatencyP95IncreasePercent < 0.0 {
		return fmt.Errorf("policy.regression.maxLatencyP95IncreasePercent must be >= 0 (got %v)", *s.Policy.Regression.MaxLatencyP95IncreasePercent)
	}
	if s.Policy.Regression.MaxLatencyMeanIncreasePercent != nil && *s.Policy.Regression.MaxLatencyMeanIncreasePercent < 0.0 {
		return fmt.Errorf("policy.regression.maxLatencyMeanIncreasePercent must be >= 0 (got %v)", *s.Policy.Regression.MaxLatencyMeanIncreasePercent)
	}

	return nil
}

// LoadCandidate reads, parses, and validates a CandidateConfig YAML file.
func LoadCandidate(path string) (*CandidateConfig, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("candidate path is required")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read candidate file %q: %w", path, err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, fmt.Errorf("candidate file %q is empty", path)
	}

	var cand CandidateConfig
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&cand); err != nil {
		return nil, fmt.Errorf("invalid YAML in candidate %q: %w", path, err)
	}

	cand.SourcePath = path
	cand.Digest = ComputeNormalizedSHA256(raw)

	if err := cand.Validate(); err != nil {
		return nil, fmt.Errorf("candidate %q validation failed: %w", path, err)
	}
	return &cand, nil
}

// Validate checks all fields and security invariants of a CandidateConfig.
func (c *CandidateConfig) Validate() error {
	if c.APIVersion != SupportedAPIVersion {
		return fmt.Errorf("unsupported apiVersion %q (expected %q)", c.APIVersion, SupportedAPIVersion)
	}
	if c.Kind != KindCandidateConfig {
		return fmt.Errorf("unsupported kind %q (expected %q)", c.Kind, KindCandidateConfig)
	}
	if strings.TrimSpace(c.Metadata.Name) == "" {
		return fmt.Errorf("metadata.name is required")
	}
	if strings.TrimSpace(c.Provider.Model) == "" {
		return fmt.Errorf("provider.model is required")
	}

	for k, v := range c.Metadata.Metadata {
		if ContainsSecretPattern(v) {
			return fmt.Errorf("metadata.metadata[%q] appears to contain a raw secret value; never place credentials in configuration files", k)
		}
	}

	switch c.Provider.Type {
	case ProviderFake:
		if c.Provider.Endpoint != "" {
			return fmt.Errorf("provider.endpoint cannot be set when provider.type is %q", ProviderFake)
		}
		if c.Provider.Fake != nil {
			mode := c.Provider.Fake.Mode
			if mode != "" && mode != "normal" && mode != "not_run" {
				return fmt.Errorf("provider.fake.mode must be 'normal' or 'not_run' (got %q)", mode)
			}
		}
	case ProviderOpenAICompatible:
		if strings.TrimSpace(c.Provider.Endpoint) == "" {
			return fmt.Errorf("provider.endpoint is required when provider.type is %q", ProviderOpenAICompatible)
		}
		if !strings.HasPrefix(c.Provider.Endpoint, "http://") && !strings.HasPrefix(c.Provider.Endpoint, "https://") {
			return fmt.Errorf("provider.endpoint must start with http:// or https://")
		}
		if c.Provider.Fake != nil {
			return fmt.Errorf("provider.fake cannot be set when provider.type is %q", ProviderOpenAICompatible)
		}
		if c.Provider.RequireAPIKey && strings.TrimSpace(c.Provider.APIKeyEnv) == "" {
			return fmt.Errorf("provider.apiKeyEnv is required when provider.requireApiKey is true")
		}
		if c.Provider.APIKeyEnv != "" {
			if ContainsSecretPattern(c.Provider.APIKeyEnv) || !envVarNameRegex.MatchString(c.Provider.APIKeyEnv) {
				return fmt.Errorf("provider.apiKeyEnv must be a valid environment variable name (e.g. LLM_API_KEY), never a literal credential")
			}
		}
		if c.Provider.MaxResponseBytes < 0 {
			return fmt.Errorf("provider.maxResponseBytes must be >= 0")
		}
	default:
		return fmt.Errorf("unsupported provider.type %q (supported: %q, %q)", c.Provider.Type, ProviderFake, ProviderOpenAICompatible)
	}

	if c.Provider.Temperature != nil && (*c.Provider.Temperature < 0.0 || *c.Provider.Temperature > 2.0) {
		return fmt.Errorf("provider.temperature must be in range [0.0, 2.0] (got %v)", *c.Provider.Temperature)
	}
	if c.Provider.MaxTokens != nil && *c.Provider.MaxTokens < 1 {
		return fmt.Errorf("provider.maxTokens must be >= 1 when specified")
	}

	return nil
}

// ContainsSecretPattern checks whether a string matches common literal credential patterns.
func ContainsSecretPattern(s string) bool {
	for _, re := range secretValuePatterns {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}

// RedactSecrets replaces any detected credential patterns or known secret values with "[REDACTED]".
func RedactSecrets(s string, extraSecrets ...string) string {
	out := s
	for _, secret := range extraSecrets {
		trimmed := strings.TrimSpace(secret)
		if len(trimmed) >= 4 {
			out = strings.ReplaceAll(out, trimmed, "[REDACTED]")
		}
	}
	for _, re := range secretValuePatterns {
		out = re.ReplaceAllString(out, "[REDACTED]")
	}
	return out
}
