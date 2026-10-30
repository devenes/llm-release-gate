# Example A — Offline Evaluation (`examples/basic`)

This example demonstrates **offline deterministic evaluation** using the built-in `fake` provider. It requires no API keys, no network connectivity, and no cloud resources.

## Files

- `suite.yaml` — Evaluation suite (`customer-assistant`, version `1.0.0`) defining execution settings and release policy.
- `cases.jsonl` — 3 synthetic evaluation cases testing `json-valid`, `json-schema`, `contains`, `not-contains`, and `exact-match` graders.
- `candidate.yaml` — Candidate configuration that satisfies all required assertions (`PASS`, exit code `0`).
- `candidate-fail.yaml` — Candidate configuration that violates the required JSON Schema on case `structured-response-001` (`FAIL`, exit code `1`).
- `candidate-blocked.yaml` — Candidate configuration simulating an upstream timeout on case `policy-guidance-002` (`BLOCKED`, exit code `3`).
- `candidate-regression.yaml` — Candidate configuration with elevated latencies for baseline comparison testing (`FAIL`, exit code `1`).
- `baselines/approved.json` — Approved baseline report artifact.

## Step-by-Step Commands

### 1. Validate Suite, Dataset, and Candidate

```bash
./bin/llm-release-gate validate \
  --suite examples/basic/suite.yaml \
  --candidate examples/basic/candidate.yaml
```

### 2. Run Offline Evaluation (PASS — Exit Code `0`)

```bash
./bin/llm-release-gate run \
  --suite examples/basic/suite.yaml \
  --candidate examples/basic/candidate.yaml \
  --output artifacts/example-a/pass/
```

### 3. Run Offline Evaluation with Schema Violation (FAIL — Exit Code `1`)

```bash
./bin/llm-release-gate run \
  --suite examples/basic/suite.yaml \
  --candidate examples/basic/candidate-fail.yaml \
  --output artifacts/example-a/fail/
```

### 4. Run Offline Evaluation with Incomplete Evidence (BLOCKED — Exit Code `3`)

```bash
./bin/llm-release-gate run \
  --suite examples/basic/suite.yaml \
  --candidate examples/basic/candidate-blocked.yaml \
  --output artifacts/example-a/blocked/
```
