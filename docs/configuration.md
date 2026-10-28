# Configuration & Dataset Contract

All configuration files use strict YAML decoding (`KnownFields(true)`), and dataset files use strict JSONL decoding (`DisallowUnknownFields()`). Any unknown, misspelled, or unsupported field is rejected with exit code `2` before any model request is made.

---

## 1. Evaluation Suite (`EvaluationSuite`)

Schema reference: [`schemas/suite.schema.json`](../schemas/suite.schema.json)

```yaml
apiVersion: llm-release-gate/v1
kind: EvaluationSuite

metadata:
  name: customer-assistant
  version: "1.0.0"
  description: "Optional human-readable suite description"

dataset:
  path: ./cases.jsonl

execution:
  timeout: 15s
  concurrency: 1
  repetitions: 1
  warmupRequests: 0
  minSamples: 3 # Optional minimum completed valid samples required

policy:
  requireAllCases: true
  onIncomplete: block          # "block" (default, exit 3) or "fail" (exit 1)
  onInsufficientSamples: block # "block" (default, exit 3) or "fail" (exit 1)
  allowOptionalFailures: true  # If true, failed optional assertions produce warnings instead of FAIL
  minPassRate: 1.0             # Range [0.0, 1.0]
  maxErrorRate: 0.0            # Optional, range [0.0, 1.0]
  maxTimeoutRate: 0.0          # Optional, range [0.0, 1.0]
  maxLatencyP95Ms: 250.0       # Optional, > 0
  maxLatencyMeanMs: 150.0      # Optional, > 0
  regression:
    requireComparableBaseline: true
    onIncomparableBaseline: block # "block" or "fail"
    requirePerformanceComparable: false
    maxPassRateDrop: 0.0
    maxErrorRateIncrease: 0.0
    maxLatencyP95IncreasePercent: 25.0
    maxLatencyMeanIncreasePercent: 25.0

artifacts:
  includeRawOutputs: false
```

### Validation Rules
- `apiVersion` must be `llm-release-gate/v1` and `kind` must be `EvaluationSuite`.
- `execution.timeout` must be a positive Go duration string (`e.g. 500ms, 15s, 1m`).
- `execution.concurrency` must be `1`. Values `!= 1` are explicitly rejected in v1 deterministic mode rather than silently ignored.
- `execution.repetitions` must be in `[1, 100]`.
- `execution.warmupRequests` must be in `[0, 20]`.
- `policy.onIncomplete`, `policy.onInsufficientSamples`, and `policy.regression.onIncomparableBaseline` only accept `"block"` or `"fail"`.

---

## 2. Candidate Configuration (`CandidateConfig`)

Schema reference: [`schemas/candidate.schema.json`](../schemas/candidate.schema.json)

### OpenAI-Compatible HTTP Provider

```yaml
apiVersion: llm-release-gate/v1
kind: CandidateConfig

metadata:
  name: assistant-candidate-v2
  version: "2.0.0"
  environment: staging-us-east1

provider:
  type: openai-compatible
  model: gpt-4o-mini
  endpoint: "https://api.example.internal/v1/chat/completions"
  apiKeyEnv: "LLM_RELEASE_GATE_API_KEY"
  maxResponseBytes: 1048576
  temperature: 0.0
  maxTokens: 256
  systemPrompt: "You are a concise customer support assistant."
```

- `provider.apiKeyEnv` must be a valid environment variable identifier (`^[A-Za-z_][A-Za-z0-9_]*$`). Supplying a literal key or token in `apiKeyEnv` fails validation immediately.

### Deterministic Fake Provider (Offline Testing)

```yaml
apiVersion: llm-release-gate/v1
kind: CandidateConfig

metadata:
  name: assistant-offline-test
  version: "1.0.0"
  environment: local-ci

provider:
  type: fake
  model: fake-deterministic-v1
  fake:
    mode: normal # "normal" or "not_run"
    defaultResponse: '{"status":"ok"}'
    defaultLatencyMs: 20.0
    cases:
      structured-response-001:
        output: '{"status":"ok","code":200}'
        latencyMs: 18.0
        promptTokens: 24
        completionTokens: 10
        totalTokens: 34
```

---

## 3. Dataset JSONL Contract

Schema reference: [`schemas/dataset-case.schema.json`](../schemas/dataset-case.schema.json)

Each non-empty line in the dataset `.jsonl` file must be a single self-contained JSON object with a unique `id`, non-empty `input.messages`, and at least one assertion in `assertions`.

### Supported Deterministic Graders (v1.0.0)

| Grader Type | Aliases | Config Fields & Semantics |
|---|---|---|
| `exact-match` | — | `expected` (non-empty string, required), `caseSensitive` (bool, default `true`), `trimWhitespace` (bool, default `true`), `collapseWhitespace` (bool, default `false`). |
| `contains` | `required-content` | `expected` (string) or `values` (`[]string`), `matchAny` (bool, default `false`), `caseSensitive` (bool, default `true`), `trimWhitespace` (bool, default `false`), `collapseWhitespace` (bool, default `false`). |
| `not-contains` | `forbidden-content` | `forbidden` (string) or `values` (`[]string`), `caseSensitive` (bool, default `true`), `trimWhitespace` (bool, default `false`), `collapseWhitespace` (bool, default `false`). |
| `json-valid` | — | `allowMarkdownCodeBlock` (bool, default `false`). Verifies that the entire trimmed response is a single valid JSON value with no trailing content. |
| `json-schema` | — | `schema` (JSON Schema object, required), `allowMarkdownCodeBlock` (bool, default `false`). Supports Draft 2020-12 / Draft-07 keywords: `type`, `required`, `properties`, `additionalProperties`, `enum`, `const`, `minLength`, `maxLength`, `pattern`, `minimum`, `maximum`, `exclusiveMinimum`, `exclusiveMaximum`, `items`, `minItems`, `maxItems`, `uniqueItems`, `allOf`, `anyOf`, `oneOf`. |

---

## 4. SHA-256 Digest Computation

Suite, candidate, dataset, and generated Markdown artifact digests are computed using SHA-256 over LF-normalized (`\r\n` -> `\n`) byte content and formatted as `sha256:<64-hex-chars>`. This guarantees identical digests across macOS, Linux, and Windows checkouts while detecting any byte-level modification. Note that byte-level hashing after LF normalization does not establish semantic equivalence between differently ordered JSON keys or differently formatted YAML files.
