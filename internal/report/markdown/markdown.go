package markdown

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/devenes/llm-release-gate/internal/config"
	"github.com/devenes/llm-release-gate/internal/result"
)

// Render generates a human-readable Markdown summary strictly from the structured Report model.
// It never recalculates or alters the gate decision, evidence quality, or exit code.
func Render(rep *result.Report) (string, error) {
	if err := rep.Validate(); err != nil {
		return "", fmt.Errorf("cannot render Markdown for invalid report: %w", err)
	}

	var b strings.Builder

	fmt.Fprintf(&b, "# LLM Release Gate Report\n\n")
	fmt.Fprintf(&b, "| Field | Value |\n")
	fmt.Fprintf(&b, "|---|---|\n")
	fmt.Fprintf(&b, "| **Gate Status** | `%s` |\n", rep.GateStatus)
	fmt.Fprintf(&b, "| **Evidence Quality** | `%s` |\n", rep.EvidenceQuality)
	fmt.Fprintf(&b, "| **Comparison Status** | `%s` |\n", rep.ComparisonStatus)
	fmt.Fprintf(&b, "| **Process Exit Code** | `%d` |\n", rep.ExitCode)
	fmt.Fprintf(&b, "| **Run ID** | `%s` |\n", rep.RunID)
	fmt.Fprintf(&b, "| **Timestamp** | `%s` |\n", rep.Timestamp)
	fmt.Fprintf(&b, "| **Schema Version** | `%s` |\n", rep.SchemaVersion)
	fmt.Fprintf(&b, "| **Tool Version** | `%s` |\n\n", rep.ToolVersion)

	fmt.Fprintf(&b, "## Identities & Provenance\n\n")
	fmt.Fprintf(&b, "- **Suite:** `%s` (version `%s`, digest `%s`)\n", rep.Suite.Name, rep.Suite.Version, rep.Suite.Digest)
	fmt.Fprintf(&b, "- **Dataset:** `%d` cases (digest `%s`)\n", rep.Dataset.CaseCount, rep.Dataset.Digest)
	fmt.Fprintf(&b, "- **Candidate:** `%s` (provider `%s`, model `%s`)\n", rep.Candidate.Name, rep.Candidate.Provider, rep.Candidate.Model)
	if rep.Baseline != nil {
		fmt.Fprintf(&b, "- **Baseline:** `%s` (provider `%s`, model `%s`)\n", rep.Baseline.Name, rep.Baseline.Provider, rep.Baseline.Model)
	}
	fmt.Fprintf(&b, "- **Evaluator:** `%s` (`%s`)", rep.Evaluator.Name, rep.Evaluator.Version)
	if rep.Evaluator.SourceTool != "" {
		fmt.Fprintf(&b, " — ingested from `%s` (format `%s`)", rep.Evaluator.SourceTool, rep.Evaluator.SourceFormatVersion)
	}
	fmt.Fprintf(&b, "\n\n")

	fmt.Fprintf(&b, "## Decision Reasons\n\n")
	if len(rep.DecisionReasons) == 0 {
		fmt.Fprintf(&b, "_No decision reasons recorded._\n\n")
	} else {
		for _, r := range rep.DecisionReasons {
			fmt.Fprintf(&b, "- **[%s / %s] `%s`:** %s\n", strings.ToUpper(r.Severity), r.Category, r.Code, r.Message)
		}
		fmt.Fprintf(&b, "\n")
	}

	if len(rep.Warnings) > 0 {
		fmt.Fprintf(&b, "## Warnings\n\n")
		for _, w := range rep.Warnings {
			fmt.Fprintf(&b, "- %s\n", w)
		}
		fmt.Fprintf(&b, "\n")
	}

	m := rep.Metrics
	fmt.Fprintf(&b, "## Aggregate Metrics\n\n")
	fmt.Fprintf(&b, "| Metric | Value |\n")
	fmt.Fprintf(&b, "|---|---|\n")
	fmt.Fprintf(&b, "| Planned Cases | `%d` |\n", m.TotalPlannedCases)
	fmt.Fprintf(&b, "| Executed Cases | `%d` |\n", m.ExecutedCases)
	fmt.Fprintf(&b, "| Passed Cases | `%d` |\n", m.PassedCases)
	fmt.Fprintf(&b, "| Failed Cases | `%d` |\n", m.FailedCases)
	fmt.Fprintf(&b, "| Errored Cases | `%d` |\n", m.ErroredCases)
	fmt.Fprintf(&b, "| Timeout Cases | `%d` |\n", m.TimeoutCases)
	fmt.Fprintf(&b, "| Skipped Cases | `%d` |\n", m.SkippedCases)
	fmt.Fprintf(&b, "| Not Run Cases | `%d` |\n", m.NotRunCases)
	fmt.Fprintf(&b, "| Failed Required Assertions | `%d` |\n", m.FailedRequiredCount)
	fmt.Fprintf(&b, "| Failed Optional Assertions | `%d` |\n", m.FailedOptionalCount)
	fmt.Fprintf(&b, "| Pass Rate | %s |\n", formatOptRatio(m.PassRate))
	fmt.Fprintf(&b, "| Required Pass Rate | %s |\n", formatOptRatio(m.RequiredPassRate))
	fmt.Fprintf(&b, "| Optional Pass Rate | %s |\n", formatOptRatio(m.OptionalPassRate))
	fmt.Fprintf(&b, "| Request Error Rate | %s |\n", formatOptRatio(m.RequestErrorRate))
	fmt.Fprintf(&b, "| Timeout Rate | %s |\n", formatOptRatio(m.TimeoutRate))

	if m.Latency == nil {
		fmt.Fprintf(&b, "| Latency (ms) | `N/A (unavailable)` |\n")
	} else {
		fmt.Fprintf(&b, "| Latency Samples | `%d` |\n", m.Latency.SampleCount)
		fmt.Fprintf(&b, "| Latency Mean (ms) | `%.2f ms` |\n", m.Latency.MeanMs)
		fmt.Fprintf(&b, "| Latency Min / Max (ms) | `%.2f ms / %.2f ms` |\n", m.Latency.MinMs, m.Latency.MaxMs)
		fmt.Fprintf(&b, "| Latency p50 (ms) | %s |\n", formatOptMs(m.Latency.P50Ms))
		fmt.Fprintf(&b, "| Latency p95 (ms) | %s |\n", formatOptMs(m.Latency.P95Ms))
	}
	fmt.Fprintf(&b, "\n")

	if rep.Comparison != nil && rep.Comparison.Status != result.ComparisonNotApplicable {
		fmt.Fprintf(&b, "## Baseline Comparison\n\n")
		fmt.Fprintf(&b, "- **Status:** `%s`\n", rep.Comparison.Status)
		fmt.Fprintf(&b, "- **Quality Comparable:** `%t`\n", rep.Comparison.QualityComparable)
		fmt.Fprintf(&b, "- **Performance Comparable:** `%t`\n\n", rep.Comparison.PerformanceComparable)

		if len(rep.Comparison.IncompatibilityReasons) > 0 {
			fmt.Fprintf(&b, "### Incompatibility Reasons\n\n")
			for _, ir := range rep.Comparison.IncompatibilityReasons {
				fmt.Fprintf(&b, "- %s\n", ir)
			}
			fmt.Fprintf(&b, "\n")
		}
		if len(rep.Comparison.PerformanceNotes) > 0 {
			fmt.Fprintf(&b, "### Performance Comparability Notes\n\n")
			for _, pn := range rep.Comparison.PerformanceNotes {
				fmt.Fprintf(&b, "- %s\n", pn)
			}
			fmt.Fprintf(&b, "\n")
		}
		if len(rep.Comparison.Deltas) > 0 {
			fmt.Fprintf(&b, "### Metric Deltas\n\n")
			fmt.Fprintf(&b, "| Metric | Baseline | Candidate | Absolute Delta | Relative Delta (%%) | Comparable | Note |\n")
			fmt.Fprintf(&b, "|---|---|---|---|---|---|---|\n")
			for _, d := range rep.Comparison.Deltas {
				fmt.Fprintf(&b, "| `%s` | %s | %s | %s | %s | `%t` | %s |\n",
					d.Metric,
					formatOptFloat(d.BaselineValue, 4),
					formatOptFloat(d.CandidateValue, 4),
					formatOptFloat(d.AbsoluteDelta, 4),
					formatOptPct(d.RelativeDeltaPercent),
					d.Comparable,
					d.Note,
				)
			}
			fmt.Fprintf(&b, "\n")
		}
	}

	fmt.Fprintf(&b, "## Case Results\n\n")
	if len(rep.Cases) == 0 {
		fmt.Fprintf(&b, "_No individual case records available._\n")
	} else {
		fmt.Fprintf(&b, "| Case ID | Rep | Required | Status | Latency | Assertions Passed | Details |\n")
		fmt.Fprintf(&b, "|---|---:|---|---|---|---|---|\n")
		for _, c := range rep.Cases {
			passedA := 0
			var detailParts []string
			for _, a := range c.Assertions {
				if a.Passed {
					passedA++
				} else {
					reqLabel := "required"
					if !a.Required {
						reqLabel = "optional"
					}
					detailParts = append(detailParts, fmt.Sprintf("%s (%s): %s", a.ID, reqLabel, a.Reason))
				}
			}
			if c.Error != nil {
				detailParts = append(detailParts, fmt.Sprintf("error [%s]: %s", c.Error.Category, c.Error.Message))
			}
			details := "OK"
			if len(detailParts) > 0 {
				details = strings.Join(detailParts, "; ")
			}
			fmt.Fprintf(&b, "| `%s` | %d | `%t` | `%s` | %s | `%d/%d` | %s |\n",
				c.ID,
				c.Repetition,
				c.Required,
				c.Status,
				formatOptMs(c.LatencyMs),
				passedA,
				len(c.Assertions),
				strings.ReplaceAll(details, "|", "\\|"),
			)
		}
	}

	rendered := b.String()
	if config.ContainsSecretPattern(rendered) {
		return "", fmt.Errorf("security violation: rendered Markdown report contains a detected secret pattern")
	}
	return rendered, nil
}

// Write renders and writes a Markdown report to the given path.
func Write(path string, rep *result.Report) ([]byte, error) {
	md, err := Render(rep)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("failed to create report directory: %w", err)
	}
	raw := []byte(md)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return nil, fmt.Errorf("failed to write Markdown report %q: %w", path, err)
	}
	return raw, nil
}

func formatOptRatio(v *float64) string {
	if v == nil {
		return "`N/A (unavailable)`"
	}
	return fmt.Sprintf("`%.4f` (`%.2f%%`)", *v, *v*100.0)
}

func formatOptMs(v *float64) string {
	if v == nil {
		return "`N/A (unavailable)`"
	}
	return fmt.Sprintf("`%.2f ms`", *v)
}

func formatOptFloat(v *float64, decimals int) string {
	if v == nil {
		return "`N/A`"
	}
	format := fmt.Sprintf("`%%.%df`", decimals)
	return fmt.Sprintf(format, *v)
}

func formatOptPct(v *float64) string {
	if v == nil {
		return "`N/A`"
	}
	return fmt.Sprintf("`%+.2f%%`", *v)
}
