package fake

import (
	"context"
	"testing"

	"github.com/devenes/llm-release-gate/internal/config"
	"github.com/devenes/llm-release-gate/internal/provider"
	"github.com/devenes/llm-release-gate/internal/result"
)

func TestFakeProvider(t *testing.T) {
	p := New(config.ProviderConfig{
		Type:  config.ProviderFake,
		Model: "fake-v1",
		Fake: &config.FakeProviderConfig{
			DefaultResponse:  `{"status":"default"}`,
			DefaultLatencyMs: 12.5,
			Cases: map[string]config.FakeCaseConfig{
				"case-custom": {
					Output:           `{"status":"custom"}`,
					LatencyMs:        result.Float64Ptr(25.0),
					PromptTokens:     result.IntPtr(10),
					CompletionTokens: result.IntPtr(5),
					TotalTokens:      result.IntPtr(15),
				},
				"case-err": {
					ErrorCategory: "timeout",
					ErrorMessage:  "simulated timeout",
				},
				"case-skip": {
					Skip: true,
				},
			},
		},
	})

	resp, execErr := p.Invoke(context.Background(), provider.Request{CaseID: "case-custom"})
	if execErr != nil {
		t.Fatalf("unexpected error: %v", execErr)
	}
	if resp.Output != `{"status":"custom"}` || resp.LatencyMs == nil || *resp.LatencyMs != 25.0 || resp.Usage == nil {
		t.Errorf("unexpected custom response: %+v", resp)
	}

	defResp, execErr := p.Invoke(context.Background(), provider.Request{CaseID: "unknown-case"})
	if execErr != nil || defResp.Output != `{"status":"default"}` {
		t.Errorf("expected default response, got %+v, err=%v", defResp, execErr)
	}

	_, execErr = p.Invoke(context.Background(), provider.Request{CaseID: "case-err"})
	if execErr == nil || execErr.Category != "timeout" {
		t.Errorf("expected timeout error, got %+v", execErr)
	}

	skipResp, execErr := p.Invoke(context.Background(), provider.Request{CaseID: "case-skip"})
	if execErr != nil || !skipResp.Skipped {
		t.Errorf("expected skipped response, got %+v, err=%v", skipResp, execErr)
	}
}
