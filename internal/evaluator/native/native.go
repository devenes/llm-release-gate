package native

import (
	"context"
	"time"

	"github.com/devenes/llm-release-gate/internal/config"
	"github.com/devenes/llm-release-gate/internal/dataset"
	"github.com/devenes/llm-release-gate/internal/grader"
	"github.com/devenes/llm-release-gate/internal/provider"
	"github.com/devenes/llm-release-gate/internal/result"
)

// Version is the native evaluation engine version.
const Version = "1.0.0"

// Options configures a native evaluation run.
type Options struct {
	Timeout           time.Duration
	Repetitions       int
	WarmupRequests    int
	IncludeRawOutputs bool
}

// Run executes the dataset cases against the given Provider and grades each response deterministically.
func Run(ctx context.Context, prov provider.Provider, ds *dataset.Dataset, opts Options) []result.CaseResult {
	reps := opts.Repetitions
	if reps < 1 {
		reps = 1
	}

	// Execute warmup requests if configured (discarding results)
	if opts.WarmupRequests > 0 && len(ds.Cases) > 0 {
		for w := 0; w < opts.WarmupRequests; w++ {
			tc := ds.Cases[w%len(ds.Cases)]
			wCtx := ctx
			var cancel context.CancelFunc
			if opts.Timeout > 0 {
				wCtx, cancel = context.WithTimeout(ctx, opts.Timeout)
			}
			_, _ = prov.Invoke(wCtx, provider.Request{
				CaseID:     tc.ID,
				Repetition: 0,
				Warmup:     true,
				Messages:   tc.Input.Messages,
			})
			if cancel != nil {
				cancel()
			}
		}
	}

	totalPlanned := len(ds.Cases) * reps
	results := make([]result.CaseResult, 0, totalPlanned)

	for _, tc := range ds.Cases {
		for rep := 1; rep <= reps; rep++ {
			reqCtx := ctx
			var cancel context.CancelFunc
			if opts.Timeout > 0 {
				reqCtx, cancel = context.WithTimeout(ctx, opts.Timeout)
			}

			resp, execErr := prov.Invoke(reqCtx, provider.Request{
				CaseID:     tc.ID,
				Repetition: rep,
				Messages:   tc.Input.Messages,
			})
			if cancel != nil {
				cancel()
			}

			cr := result.CaseResult{
				ID:         tc.ID,
				Repetition: rep,
				Required:   tc.Required,
				LatencyMs:  resp.LatencyMs,
				TTFTMs:     resp.TTFTMs,
				Usage:      resp.Usage,
				Tags:       tc.Tags,
				Metadata:   tc.Metadata,
				Assertions: []result.AssertionResult{},
			}

			if resp.NotRun {
				cr.Status = result.CaseNotRun
				results = append(results, cr)
				continue
			}
			if resp.Skipped {
				cr.Status = result.CaseSkipped
				results = append(results, cr)
				continue
			}
			if execErr != nil {
				cr.Status = result.CaseError
				cr.Error = execErr
				results = append(results, cr)
				continue
			}

			if opts.IncludeRawOutputs {
				safeOut := config.RedactSecrets(resp.Output)
				cr.RawOutput = &safeOut
			}

			failedRequired := 0
			failedOptional := 0
			requiredCount := 0

			for _, aSpec := range tc.Assertions {
				ar := grader.Evaluate(aSpec, resp.Output)
				cr.Assertions = append(cr.Assertions, ar)
				if ar.Required {
					requiredCount++
					if !ar.Passed {
						failedRequired++
					}
				} else if !ar.Passed {
					failedOptional++
				}
			}

			switch {
			case failedRequired > 0:
				cr.Status = result.CaseFailed
			case requiredCount == 0 && failedOptional > 0:
				cr.Status = result.CaseFailed
				cr.Required = false
			default:
				cr.Status = result.CasePassed
			}

			results = append(results, cr)
		}
	}

	return results
}
