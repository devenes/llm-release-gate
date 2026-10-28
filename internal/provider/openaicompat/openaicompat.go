package openaicompat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/devenes/llm-release-gate/internal/config"
	"github.com/devenes/llm-release-gate/internal/dataset"
	"github.com/devenes/llm-release-gate/internal/provider"
	"github.com/devenes/llm-release-gate/internal/result"
)

// DefaultMaxResponseBytes is the default 1 MiB ceiling on HTTP response bodies.
const DefaultMaxResponseBytes int64 = 1024 * 1024

// Provider implements an OpenAI-compatible chat-completions HTTP adapter.
type Provider struct {
	endpoint         string
	model            string
	apiKeyEnv        string
	maxResponseBytes int64
	temperature      *float64
	maxTokens        *int
	systemPrompt     string
	client           *http.Client
}

type chatCompletionRequest struct {
	Model       string            `json:"model"`
	Messages    []dataset.Message `json:"messages"`
	Temperature *float64          `json:"temperature,omitempty"`
	MaxTokens   *int              `json:"max_tokens,omitempty"`
}

type chatCompletionResponse struct {
	ID      string `json:"id"`
	Model   string `json:"model"`
	Choices []struct {
		Index   int `json:"index"`
		Message struct {
			Role    string  `json:"role"`
			Content *string `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     *int `json:"prompt_tokens"`
		CompletionTokens *int `json:"completion_tokens"`
		TotalTokens      *int `json:"total_tokens"`
	} `json:"usage,omitempty"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error,omitempty"`
}

// New creates a new OpenAI-compatible HTTP provider from a validated ProviderConfig.
func New(cfg config.ProviderConfig, client *http.Client) *Provider {
	maxBytes := cfg.MaxResponseBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxResponseBytes
	}
	if client == nil {
		client = &http.Client{}
	}
	return &Provider{
		endpoint:         cfg.Endpoint,
		model:            cfg.Model,
		apiKeyEnv:        cfg.APIKeyEnv,
		maxResponseBytes: maxBytes,
		temperature:      cfg.Temperature,
		maxTokens:        cfg.MaxTokens,
		systemPrompt:     cfg.SystemPrompt,
		client:           client,
	}
}

// Name returns the provider identifier.
func (p *Provider) Name() string {
	return config.ProviderOpenAICompatible
}

// Invoke sends a chat-completions request to the configured HTTP endpoint.
func (p *Provider) Invoke(ctx context.Context, req provider.Request) (provider.Response, *result.ExecutionError) {
	var apiKey string
	if p.apiKeyEnv != "" {
		apiKey = strings.TrimSpace(os.Getenv(p.apiKeyEnv))
		if apiKey == "" {
			return provider.Response{}, &result.ExecutionError{
				Category:  "auth",
				Message:   fmt.Sprintf("required API key environment variable %q is not set or empty", p.apiKeyEnv),
				Retryable: false,
			}
		}
	}

	model := req.Model
	if model == "" {
		model = p.model
	}

	var msgs []dataset.Message
	if strings.TrimSpace(p.systemPrompt) != "" {
		msgs = append(msgs, dataset.Message{
			Role:    "system",
			Content: p.systemPrompt,
		})
	}
	msgs = append(msgs, req.Messages...)

	temp := req.Temperature
	if temp == nil {
		temp = p.temperature
	}
	maxTok := req.MaxTokens
	if maxTok == nil {
		maxTok = p.maxTokens
	}

	payload := chatCompletionRequest{
		Model:       model,
		Messages:    msgs,
		Temperature: temp,
		MaxTokens:   maxTok,
	}
	reqBytes, err := json.Marshal(payload)
	if err != nil {
		return provider.Response{}, &result.ExecutionError{
			Category:  "provider_error",
			Message:   fmt.Sprintf("failed to marshal request payload: %v", err),
			Retryable: false,
		}
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(reqBytes))
	if err != nil {
		return provider.Response{}, &result.ExecutionError{
			Category:  "provider_error",
			Message:   config.RedactSecrets(fmt.Sprintf("failed to construct HTTP request: %v", err), apiKey),
			Retryable: false,
		}
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	if apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	}

	start := time.Now()
	httpResp, err := p.client.Do(httpReq)
	elapsedMs := math.Round((float64(time.Since(start).Microseconds())/1000.0)*1000) / 1000

	if err != nil {
		cat, retryable := classifyTransportError(ctx, err)
		return provider.Response{}, &result.ExecutionError{
			Category:  cat,
			Message:   config.RedactSecrets(err.Error(), apiKey),
			Retryable: retryable,
		}
	}
	defer func() {
		_ = httpResp.Body.Close()
	}()

	limitedReader := io.LimitReader(httpResp.Body, p.maxResponseBytes+1)
	bodyBytes, readErr := io.ReadAll(limitedReader)
	if readErr != nil {
		cat, retryable := classifyTransportError(ctx, readErr)
		return provider.Response{LatencyMs: &elapsedMs}, &result.ExecutionError{
			Category:   cat,
			StatusCode: httpResp.StatusCode,
			Message:    config.RedactSecrets(fmt.Sprintf("failed reading response body: %v", readErr), apiKey),
			Retryable:  retryable,
		}
	}

	if int64(len(bodyBytes)) > p.maxResponseBytes {
		return provider.Response{LatencyMs: &elapsedMs}, &result.ExecutionError{
			Category:   "response_too_large",
			StatusCode: httpResp.StatusCode,
			Message:    fmt.Sprintf("response body exceeded maxResponseBytes limit (%d bytes)", p.maxResponseBytes),
			Retryable:  false,
		}
	}

	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		cat, retryable := classifyStatusCode(httpResp.StatusCode)
		errDetail := extractSafeHTTPErrorDetail(bodyBytes, apiKey)
		return provider.Response{LatencyMs: &elapsedMs}, &result.ExecutionError{
			Category:   cat,
			StatusCode: httpResp.StatusCode,
			Message:    fmt.Sprintf("HTTP %d: %s", httpResp.StatusCode, errDetail),
			Retryable:  retryable,
		}
	}

	var parsed chatCompletionResponse
	if err := json.Unmarshal(bodyBytes, &parsed); err != nil {
		return provider.Response{LatencyMs: &elapsedMs}, &result.ExecutionError{
			Category:   "malformed_response",
			StatusCode: httpResp.StatusCode,
			Message:    fmt.Sprintf("malformed JSON in chat-completions response: %v", err),
			Retryable:  false,
		}
	}

	if len(parsed.Choices) == 0 || parsed.Choices[0].Message.Content == nil || strings.TrimSpace(*parsed.Choices[0].Message.Content) == "" {
		return provider.Response{LatencyMs: &elapsedMs}, &result.ExecutionError{
			Category:   "missing_content",
			StatusCode: httpResp.StatusCode,
			Message:    "response did not contain a non-empty choices[0].message.content",
			Retryable:  false,
		}
	}

	var usage *result.TokenUsage
	if parsed.Usage != nil && (parsed.Usage.PromptTokens != nil || parsed.Usage.CompletionTokens != nil || parsed.Usage.TotalTokens != nil) {
		usage = &result.TokenUsage{
			PromptTokens:     parsed.Usage.PromptTokens,
			CompletionTokens: parsed.Usage.CompletionTokens,
			TotalTokens:      parsed.Usage.TotalTokens,
		}
	}

	respModel := parsed.Model
	if respModel == "" {
		respModel = model
	}

	return provider.Response{
		Output:    *parsed.Choices[0].Message.Content,
		Model:     respModel,
		LatencyMs: &elapsedMs,
		Usage:     usage,
	}, nil
}

func classifyTransportError(ctx context.Context, err error) (string, bool) {
	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		return "canceled", false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "timeout", true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "timeout", true
	}
	return "connection", true
}

func classifyStatusCode(code int) (string, bool) {
	switch {
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return "auth", false
	case code == http.StatusTooManyRequests:
		return "rate_limit", true
	case code >= 400 && code < 500:
		return "http_4xx", false
	case code >= 500:
		return "http_5xx", true
	default:
		return "provider_error", false
	}
}

func extractSafeHTTPErrorDetail(body []byte, apiKey string) string {
	var parsed chatCompletionResponse
	if err := json.Unmarshal(body, &parsed); err == nil && parsed.Error != nil && parsed.Error.Message != "" {
		return config.RedactSecrets(parsed.Error.Message, apiKey)
	}
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return "empty error response body"
	}
	if len(trimmed) > 200 {
		trimmed = trimmed[:200] + "..."
	}
	return config.RedactSecrets(trimmed, apiKey)
}
