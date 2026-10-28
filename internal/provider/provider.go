package provider

import (
	"context"

	"github.com/devenes/llm-release-gate/internal/dataset"
	"github.com/devenes/llm-release-gate/internal/result"
)

// Request represents a normalized model invocation request.
type Request struct {
	CaseID      string
	Repetition  int
	Warmup      bool
	Model       string
	Messages    []dataset.Message
	Temperature *float64
	MaxTokens   *int
}

// Response represents a normalized model response and transport telemetry.
type Response struct {
	Output    string
	Model     string
	LatencyMs *float64
	TTFTMs    *float64
	Usage     *result.TokenUsage
	Skipped   bool
	NotRun    bool
}

// Provider invokes a configured model endpoint or deterministic test backend.
// A Provider must never decide whether a release passes.
type Provider interface {
	Name() string
	Invoke(ctx context.Context, req Request) (Response, *result.ExecutionError)
}
