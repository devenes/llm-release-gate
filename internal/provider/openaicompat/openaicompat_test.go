package openaicompat

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/devenes/llm-release-gate/internal/config"
	"github.com/devenes/llm-release-gate/internal/dataset"
	"github.com/devenes/llm-release-gate/internal/provider"
)

func TestOpenAICompatProviderIntegration(t *testing.T) {
	const testKeyEnv = "LLM_GATE_TEST_API_KEY"
	const testKeyValue = "sk-test-secret-key-987654321"
	t.Setenv(testKeyEnv, testKeyValue)

	var mode atomic.Value
	mode.Store("ok_with_usage")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if auth != "Bearer "+testKeyValue {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"invalid key ` + auth + `"}}`))
			return
		}

		currentMode, _ := mode.Load().(string)
		switch currentMode {
		case "ok_with_usage":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"id":"chatcmpl-1",
				"model":"test-model-v1",
				"choices":[{"index":0,"message":{"role":"assistant","content":"{\"status\":\"ok\"}"},"finish_reason":"stop"}],
				"usage":{"prompt_tokens":12,"completion_tokens":6,"total_tokens":18}
			}`))
		case "ok_no_usage":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"id":"chatcmpl-2",
				"model":"test-model-v1",
				"choices":[{"index":0,"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}]
			}`))
		case "http_400":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"invalid parameter with key ` + testKeyValue + `"}}`))
		case "http_403":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":{"message":"forbidden for token ` + testKeyValue + `"}}`))
		case "http_429":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"rate limit exceeded"}}`))
		case "http_503":
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"message":"upstream overloaded"}}`))
		case "malformed_json":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"choices":[broken`))
		case "missing_content":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":"1","choices":[{"index":0,"message":{"role":"assistant","content":""}}]}`))
		case "oversized":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(strings.Repeat("A", 1024)))
		case "slow":
			select {
			case <-time.After(200 * time.Millisecond):
			case <-r.Context().Done():
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"late"}}]}`))
		}
	}))
	defer srv.Close()

	newProvider := func(maxBytes int64) *Provider {
		return New(config.ProviderConfig{
			Type:             config.ProviderOpenAICompatible,
			Model:            "test-model-v1",
			Endpoint:         srv.URL,
			APIKeyEnv:        testKeyEnv,
			MaxResponseBytes: maxBytes,
		}, srv.Client())
	}

	req := provider.Request{
		CaseID:   "c1",
		Messages: []dataset.Message{{Role: "user", Content: "ping"}},
	}

	t.Run("successful compatible response with usage", func(t *testing.T) {
		mode.Store("ok_with_usage")
		resp, err := newProvider(0).Invoke(context.Background(), req)
		if err != nil {
			t.Fatalf("expected success, got %+v", err)
		}
		if resp.Output != `{"status":"ok"}` {
			t.Errorf("unexpected output %q", resp.Output)
		}
		if resp.LatencyMs == nil || *resp.LatencyMs < 0 {
			t.Errorf("expected non-negative LatencyMs, got %v", resp.LatencyMs)
		}
		if resp.Usage == nil || resp.Usage.TotalTokens == nil || *resp.Usage.TotalTokens != 18 {
			t.Errorf("expected TotalTokens=18, got %+v", resp.Usage)
		}
	})

	t.Run("successful response without usage metadata", func(t *testing.T) {
		mode.Store("ok_no_usage")
		resp, err := newProvider(0).Invoke(context.Background(), req)
		if err != nil {
			t.Fatalf("expected success, got %+v", err)
		}
		if resp.Usage != nil {
			t.Errorf("expected Usage=nil when absent, got %+v", resp.Usage)
		}
	})

	t.Run("HTTP 4xx and secret redaction", func(t *testing.T) {
		mode.Store("http_400")
		_, err := newProvider(0).Invoke(context.Background(), req)
		if err == nil || err.Category != "http_4xx" || err.StatusCode != 400 {
			t.Fatalf("expected http_4xx/400, got %+v", err)
		}
		if strings.Contains(err.Message, testKeyValue) {
			t.Errorf("secret leaked in error message: %q", err.Message)
		}
	})

	t.Run("authentication failure HTTP 403 and missing env var", func(t *testing.T) {
		mode.Store("http_403")
		_, err := newProvider(0).Invoke(context.Background(), req)
		if err == nil || err.Category != "auth" {
			t.Fatalf("expected auth error on 403, got %+v", err)
		}
		if strings.Contains(err.Message, testKeyValue) {
			t.Errorf("secret leaked in 403 error message: %q", err.Message)
		}

		pMissingEnv := New(config.ProviderConfig{
			Type:      config.ProviderOpenAICompatible,
			Model:     "test-model-v1",
			Endpoint:  srv.URL,
			APIKeyEnv: "UNSET_ENV_VAR_FOR_TEST",
		}, srv.Client())
		_, errMissing := pMissingEnv.Invoke(context.Background(), req)
		if errMissing == nil || errMissing.Category != "auth" {
			t.Fatalf("expected auth error when env var unset, got %+v", errMissing)
		}
	})

	t.Run("rate limit HTTP 429", func(t *testing.T) {
		mode.Store("http_429")
		_, err := newProvider(0).Invoke(context.Background(), req)
		if err == nil || err.Category != "rate_limit" || !err.Retryable {
			t.Fatalf("expected retryable rate_limit error, got %+v", err)
		}
	})

	t.Run("HTTP 5xx handling", func(t *testing.T) {
		mode.Store("http_503")
		_, err := newProvider(0).Invoke(context.Background(), req)
		if err == nil || err.Category != "http_5xx" || !err.Retryable {
			t.Fatalf("expected retryable http_5xx error, got %+v", err)
		}
	})

	t.Run("malformed JSON response", func(t *testing.T) {
		mode.Store("malformed_json")
		_, err := newProvider(0).Invoke(context.Background(), req)
		if err == nil || err.Category != "malformed_response" {
			t.Fatalf("expected malformed_response error, got %+v", err)
		}
	})

	t.Run("missing response content", func(t *testing.T) {
		mode.Store("missing_content")
		_, err := newProvider(0).Invoke(context.Background(), req)
		if err == nil || err.Category != "missing_content" {
			t.Fatalf("expected missing_content error, got %+v", err)
		}
	})

	t.Run("response body size limit", func(t *testing.T) {
		mode.Store("oversized")
		_, err := newProvider(128).Invoke(context.Background(), req)
		if err == nil || err.Category != "response_too_large" {
			t.Fatalf("expected response_too_large error, got %+v", err)
		}
	})

	t.Run("timeout handling", func(t *testing.T) {
		mode.Store("slow")
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		_, err := newProvider(0).Invoke(ctx, req)
		if err == nil || err.Category != "timeout" {
			t.Fatalf("expected timeout error, got %+v", err)
		}
	})

	t.Run("context cancellation", func(t *testing.T) {
		mode.Store("slow")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := newProvider(0).Invoke(ctx, req)
		if err == nil || err.Category != "canceled" {
			t.Fatalf("expected canceled error, got %+v", err)
		}
	})

	t.Run("connection failure against closed server", func(t *testing.T) {
		closedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		closedURL := closedSrv.URL
		closedSrv.Close()

		pClosed := New(config.ProviderConfig{
			Type:      config.ProviderOpenAICompatible,
			Model:     "test-model-v1",
			Endpoint:  closedURL,
			APIKeyEnv: testKeyEnv,
		}, nil)
		_, err := pClosed.Invoke(context.Background(), req)
		if err == nil || err.Category != "connection" {
			t.Fatalf("expected connection error, got %+v", err)
		}
	})
}
