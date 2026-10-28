package result

import "fmt"

// SchemaVersion is the canonical schema version for LLM Release Gate JSON reports.
const SchemaVersion = "llm-release-gate.report/v1"

// ToolVersion is the current version of the llm-release-gate CLI.
const ToolVersion = "0.1.0"

// GateStatus represents the primary release-gate decision.
type GateStatus string

const (
	GatePass    GateStatus = "PASS"
	GateFail    GateStatus = "FAIL"
	GateBlocked GateStatus = "BLOCKED"
	GateNotRun  GateStatus = "NOT_RUN"
)

// Valid reports whether the gate status is one of the documented contract values.
func (s GateStatus) Valid() bool {
	switch s {
	case GatePass, GateFail, GateBlocked, GateNotRun:
		return true
	default:
		return false
	}
}

// EvidenceQuality represents whether the evaluation evidence is complete or limited.
type EvidenceQuality string

const (
	EvidenceComplete EvidenceQuality = "COMPLETE"
	EvidenceLimited  EvidenceQuality = "LIMITED"
)

// Valid reports whether the evidence quality is valid.
func (q EvidenceQuality) Valid() bool {
	switch q {
	case EvidenceComplete, EvidenceLimited:
		return true
	default:
		return false
	}
}

// ComparisonStatus represents whether baseline comparison was applicable and valid.
type ComparisonStatus string

const (
	ComparisonComparable    ComparisonStatus = "COMPARABLE"
	ComparisonNotComparable ComparisonStatus = "NOT_COMPARABLE"
	ComparisonNotApplicable ComparisonStatus = "NOT_APPLICABLE"
)

// Valid reports whether the comparison status is valid.
func (c ComparisonStatus) Valid() bool {
	switch c {
	case ComparisonComparable, ComparisonNotComparable, ComparisonNotApplicable:
		return true
	default:
		return false
	}
}

// Process exit codes required by the release decision contract.
const (
	ExitPass     = 0 // Release gate passed with complete required evidence
	ExitFail     = 1 // Release gate failed
	ExitInvalid  = 2 // Invalid input or configuration
	ExitBlocked  = 3 // Blocked or not run
	ExitInternal = 4 // Unexpected internal error
)

// ExitCodeForDecision maps a GateStatus and EvidenceQuality to a deterministic process exit code.
// A limited or insufficient evidence result can never receive exit code 0.
func ExitCodeForDecision(status GateStatus, quality EvidenceQuality) int {
	if status == GatePass && quality == EvidenceComplete {
		return ExitPass
	}
	switch status {
	case GateFail:
		return ExitFail
	case GateBlocked, GateNotRun:
		return ExitBlocked
	case GatePass:
		// Defensive guard: if status was somehow marked PASS with LIMITED evidence, block it.
		return ExitBlocked
	default:
		return ExitInternal
	}
}

// CaseStatus represents the execution state of an individual test case repetition.
type CaseStatus string

const (
	CasePassed  CaseStatus = "passed"
	CaseFailed  CaseStatus = "failed"
	CaseError   CaseStatus = "error"
	CaseSkipped CaseStatus = "skipped"
	CaseNotRun  CaseStatus = "not_run"
)

// Report is the top-level versioned evaluation and release-gate artifact.
type Report struct {
	SchemaVersion    string              `json:"schemaVersion"`
	RunID            string              `json:"runId"`
	Timestamp        string              `json:"timestamp"`
	ToolVersion      string              `json:"toolVersion"`
	Suite            SuiteMetadata       `json:"suite"`
	Dataset          DatasetMetadata     `json:"dataset"`
	Graders          []GraderIdentity    `json:"graders"`
	Candidate        SubjectIdentity     `json:"candidate"`
	Baseline         *SubjectIdentity    `json:"baseline,omitempty"`
	Execution        ExecutionProfile    `json:"execution"`
	Evaluator        EvaluatorIdentity   `json:"evaluator"`
	Cases            []CaseResult        `json:"cases"`
	Metrics          AggregateMetrics    `json:"metrics"`
	Comparison       *ComparisonResult   `json:"comparison,omitempty"`
	GateStatus       GateStatus          `json:"gateStatus"`
	EvidenceQuality  EvidenceQuality     `json:"evidenceQuality"`
	ComparisonStatus ComparisonStatus    `json:"comparisonStatus"`
	ExitCode         int                 `json:"exitCode"`
	DecisionReasons  []DecisionReason    `json:"decisionReasons"`
	Warnings         []string            `json:"warnings,omitempty"`
	Artifacts        []ArtifactReference `json:"artifacts,omitempty"`
}

// Validate checks whether a Report satisfies the schema and contract invariants.
func (r *Report) Validate() error {
	if r == nil {
		return fmt.Errorf("report is nil")
	}
	if r.SchemaVersion != SchemaVersion {
		return fmt.Errorf("unsupported report schemaVersion %q (expected %q)", r.SchemaVersion, SchemaVersion)
	}
	if r.RunID == "" {
		return fmt.Errorf("report runId is required")
	}
	if r.Timestamp == "" {
		return fmt.Errorf("report timestamp is required")
	}
	if r.Suite.Name == "" || r.Suite.Version == "" || r.Suite.Digest == "" {
		return fmt.Errorf("report suite metadata (name, version, digest) is required")
	}
	if r.Dataset.Digest == "" {
		return fmt.Errorf("report dataset digest is required")
	}
	if r.Candidate.Name == "" {
		return fmt.Errorf("report candidate name is required")
	}
	if !r.GateStatus.Valid() {
		return fmt.Errorf("invalid gateStatus %q", r.GateStatus)
	}
	if !r.EvidenceQuality.Valid() {
		return fmt.Errorf("invalid evidenceQuality %q", r.EvidenceQuality)
	}
	if !r.ComparisonStatus.Valid() {
		return fmt.Errorf("invalid comparisonStatus %q", r.ComparisonStatus)
	}
	if r.GateStatus == GatePass && r.EvidenceQuality != EvidenceComplete {
		return fmt.Errorf("contract violation: gateStatus PASS is not permitted when evidenceQuality is %q", r.EvidenceQuality)
	}
	expectedExit := ExitCodeForDecision(r.GateStatus, r.EvidenceQuality)
	if r.ExitCode != expectedExit {
		return fmt.Errorf("contract violation: exitCode %d does not match expected %d for status %s/%s", r.ExitCode, expectedExit, r.GateStatus, r.EvidenceQuality)
	}
	return nil
}

// SuiteMetadata identifies the evaluation suite and its cryptographic digest.
type SuiteMetadata struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Path    string `json:"path,omitempty"`
	Digest  string `json:"digest"`
}

// DatasetMetadata identifies the dataset file, case count, and SHA-256 digest.
type DatasetMetadata struct {
	Path      string `json:"path,omitempty"`
	Digest    string `json:"digest"`
	CaseCount int    `json:"caseCount"`
}

// GraderIdentity records the type and version of a deterministic grader used in the suite.
type GraderIdentity struct {
	Type    string `json:"type"`
	Version string `json:"version"`
}

// SubjectIdentity identifies the candidate or baseline system under evaluation.
type SubjectIdentity struct {
	Name        string            `json:"name"`
	Version     string            `json:"version,omitempty"`
	Provider    string            `json:"provider"`
	Model       string            `json:"model"`
	Endpoint    string            `json:"endpoint,omitempty"`
	Environment string            `json:"environment,omitempty"`
	Digest      string            `json:"digest,omitempty"`
	Metadata    map[string]string `json:"metadata,omitempty"`
}

// ExecutionProfile describes how the evaluation was executed.
type ExecutionProfile struct {
	Mode           string `json:"mode"` // "native", "ingested", "not_run", "comparison_only"
	Timeout        string `json:"timeout"`
	Concurrency    int    `json:"concurrency"`
	Repetitions    int    `json:"repetitions"`
	WarmupRequests int    `json:"warmupRequests"`
	Environment    string `json:"environment,omitempty"`
}

// EvaluatorIdentity identifies the evaluation engine or external source tool.
type EvaluatorIdentity struct {
	Name                string   `json:"name"`
	Version             string   `json:"version"`
	SourceTool          string   `json:"sourceTool,omitempty"`
	SourceFormatVersion string   `json:"sourceFormatVersion,omitempty"`
	UnmappedFields      []string `json:"unmappedFields,omitempty"`
}

// CaseResult captures the outcome of a single evaluation case execution.
type CaseResult struct {
	ID         string            `json:"id"`
	Repetition int               `json:"repetition"`
	Status     CaseStatus        `json:"status"`
	Required   bool              `json:"required"`
	LatencyMs  *float64          `json:"latencyMs"`
	TTFTMs     *float64          `json:"ttftMs,omitempty"`
	Usage      *TokenUsage       `json:"usage,omitempty"`
	Error      *ExecutionError   `json:"error,omitempty"`
	Assertions []AssertionResult `json:"assertions"`
	RawOutput  *string           `json:"rawOutput,omitempty"`
	Tags       []string          `json:"tags,omitempty"`
	Metadata   map[string]any    `json:"metadata,omitempty"`
}

// TokenUsage records provider-reported token usage when genuinely available.
type TokenUsage struct {
	PromptTokens     *int `json:"promptTokens,omitempty"`
	CompletionTokens *int `json:"completionTokens,omitempty"`
	TotalTokens      *int `json:"totalTokens,omitempty"`
}

// ExecutionError classifies transport, timeout, authentication, or provider errors.
type ExecutionError struct {
	Category   string `json:"category"` // "timeout", "canceled", "auth", "rate_limit", "http_4xx", "http_5xx", "connection", "malformed_response", "response_too_large", "provider_error"
	StatusCode int    `json:"statusCode,omitempty"`
	Message    string `json:"message"`
	Retryable  bool   `json:"retryable"`
}

// AssertionResult captures the outcome of a single grader assertion on a case.
type AssertionResult struct {
	ID            string  `json:"id"`
	Type          string  `json:"type"`
	GraderVersion string  `json:"graderVersion"`
	Required      bool    `json:"required"`
	Passed        bool    `json:"passed"`
	Score         float64 `json:"score"`
	Reason        string  `json:"reason"`
}

// AggregateMetrics holds aggregated evaluation measurements with explicit nullability for unavailable metrics.
type AggregateMetrics struct {
	TotalPlannedCases     int             `json:"totalPlannedCases"`
	ExecutedCases         int             `json:"executedCases"`
	PassedCases           int             `json:"passedCases"`
	FailedCases           int             `json:"failedCases"`
	ErroredCases          int             `json:"erroredCases"`
	TimeoutCases          int             `json:"timeoutCases"`
	SkippedCases          int             `json:"skippedCases"`
	NotRunCases           int             `json:"notRunCases"`
	TotalAssertions       int             `json:"totalAssertions"`
	PassedAssertions      int             `json:"passedAssertions"`
	FailedRequiredCount   int             `json:"failedRequiredAssertions"`
	FailedOptionalCount   int             `json:"failedOptionalAssertions"`
	PassRate              *float64        `json:"passRate"`
	RequiredPassRate      *float64        `json:"requiredPassRate"`
	OptionalPassRate      *float64        `json:"optionalPassRate"`
	RequestErrorRate      *float64        `json:"requestErrorRate"`
	TimeoutRate           *float64        `json:"timeoutRate"`
	Latency               *LatencySummary `json:"latency"`
	TTFT                  *LatencySummary `json:"ttft,omitempty"`
	TotalPromptTokens     *int            `json:"totalPromptTokens,omitempty"`
	TotalCompletionTokens *int            `json:"totalCompletionTokens,omitempty"`
	TotalTokens           *int            `json:"totalTokens,omitempty"`
}

// LatencySummary summarizes observed timings in milliseconds.
type LatencySummary struct {
	Unit        string   `json:"unit"`
	SampleCount int      `json:"sampleCount"`
	MinMs       float64  `json:"minMs"`
	MaxMs       float64  `json:"maxMs"`
	MeanMs      float64  `json:"meanMs"`
	P50Ms       *float64 `json:"p50Ms"`
	P95Ms       *float64 `json:"p95Ms"`
}

// ComparisonResult captures baseline compatibility verification and calculated deltas.
type ComparisonResult struct {
	Status                 ComparisonStatus `json:"status"`
	BaselineRunID          string           `json:"baselineRunId,omitempty"`
	QualityComparable      bool             `json:"qualityComparable"`
	PerformanceComparable  bool             `json:"performanceComparable"`
	IncompatibilityReasons []string         `json:"incompatibilityReasons,omitempty"`
	PerformanceNotes       []string         `json:"performanceNotes,omitempty"`
	Deltas                 []MetricDelta    `json:"deltas,omitempty"`
}

// MetricDelta represents the comparison of a single metric between baseline and candidate.
type MetricDelta struct {
	Metric               string   `json:"metric"`
	Unit                 string   `json:"unit"`
	HigherIsBetter       bool     `json:"higherIsBetter"`
	Comparable           bool     `json:"comparable"`
	BaselineValue        *float64 `json:"baselineValue"`
	CandidateValue       *float64 `json:"candidateValue"`
	AbsoluteDelta        *float64 `json:"absoluteDelta"`
	RelativeDeltaPercent *float64 `json:"relativeDeltaPercent"`
	Note                 string   `json:"note,omitempty"`
}

// DecisionReason explains a specific factor contributing to the release-gate status.
type DecisionReason struct {
	Code     string `json:"code"`
	Category string `json:"category"` // "policy", "assertion", "evidence", "baseline", "regression", "execution"
	Severity string `json:"severity"` // "error", "warning", "info"
	Message  string `json:"message"`
}

// ArtifactReference records a generated or referenced file and its SHA-256 content digest.
type ArtifactReference struct {
	Name   string `json:"name"`
	Role   string `json:"role"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

// Float64Ptr returns a pointer to the given float64 value.
func Float64Ptr(v float64) *float64 {
	return &v
}

// IntPtr returns a pointer to the given int value.
func IntPtr(v int) *int {
	return &v
}

// StringPtr returns a pointer to the given string value.
func StringPtr(v string) *string {
	return &v
}
