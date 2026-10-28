package fake

import (
	"context"
	"fmt"

	"github.com/devenes/llm-release-gate/internal/config"
	"github.com/devenes/llm-release-gate/internal/provider"
	"github.com/devenes/llm-release-gate/internal/result"
)

// Provider is a deterministic offline provider for automated testing and reference runs.
type Provider struct {
	model string
	cfg   config.FakeProviderConfig
}

// New creates a deterministic fake provider from a ProviderConfig.
func New(pCfg config.ProviderConfig) *Provider {
	var fCfg config.FakeProviderConfig
	if pCfg.Fake != nil {
		fCfg = *pCfg.Fake
	}
	return &Provider{
		model: pCfg.Model,
		cfg:   fCfg,
	}
}

// Name returns the provider identifier.
func (p *Provider) Name() string {
	return config.ProviderFake
}

// Mode returns the configured execution mode ("normal" or "not_run").
func (p *Provider) Mode() string {
	if p.cfg.Mode == "not_run" {
		return "not_run"
	}
	return "normal"
}

// Invoke returns the configured deterministic response or simulated error for req.CaseID.
func (p *Provider) Invoke(ctx context.Context, req provider.Request) (provider.Response, *result.ExecutionError) {
	if err := ctx.Err(); err != nil {
		return provider.Response{}, &result.ExecutionError{
			Category:  "canceled",
			Message:   err.Error(),
			Retryable: false,
		}
	}

	if p.cfg.Mode == "not_run" {
		return provider.Response{
			Model:  p.model,
			NotRun: true,
		}, nil
	}

	if caseCfg, exists := p.cfg.Cases[req.CaseID]; exists {
		if caseCfg.NotRun {
			return provider.Response{Model: p.model, NotRun: true}, nil
		}
		if caseCfg.Skip {
			return provider.Response{Model: p.model, Skipped: true}, nil
		}
		if caseCfg.ErrorCategory != "" {
			msg := caseCfg.ErrorMessage
			if msg == "" {
				msg = fmt.Sprintf("simulated %s error for case %q", caseCfg.ErrorCategory, req.CaseID)
			}
			return provider.Response{}, &result.ExecutionError{
				Category:   caseCfg.ErrorCategory,
				StatusCode: caseCfg.StatusCode,
				Message:    msg,
				Retryable:  caseCfg.ErrorCategory == "timeout" || caseCfg.ErrorCategory == "rate_limit" || caseCfg.ErrorCategory == "http_5xx",
			}
		}

		lat := caseCfg.LatencyMs
		if lat == nil && p.cfg.DefaultLatencyMs > 0 {
			lat = result.Float64Ptr(p.cfg.DefaultLatencyMs)
		}

		var usage *result.TokenUsage
		if caseCfg.PromptTokens != nil || caseCfg.CompletionTokens != nil || caseCfg.TotalTokens != nil {
			usage = &result.TokenUsage{
				PromptTokens:     caseCfg.PromptTokens,
				CompletionTokens: caseCfg.CompletionTokens,
				TotalTokens:      caseCfg.TotalTokens,
			}
		}

		out := caseCfg.Output
		if out == "" {
			out = p.cfg.DefaultResponse
		}

		return provider.Response{
			Output:    out,
			Model:     p.model,
			LatencyMs: lat,
			TTFTMs:    caseCfg.TTFTMs,
			Usage:     usage,
		}, nil
	}

	if p.cfg.DefaultResponse != "" {
		var lat *float64
		if p.cfg.DefaultLatencyMs > 0 {
			lat = result.Float64Ptr(p.cfg.DefaultLatencyMs)
		}
		return provider.Response{
			Output:    p.cfg.DefaultResponse,
			Model:     p.model,
			LatencyMs: lat,
		}, nil
	}

	return provider.Response{}, &result.ExecutionError{
		Category:  "provider_error",
		Message:   fmt.Sprintf("no fake response configured for case %q", req.CaseID),
		Retryable: false,
	}
}
