<div align="center">

# 🛡️ LLM Release Gate

**Go-Native, Evaluator-Independent Release Qualification & Policy Gate for AI Workloads**

[![CI](https://github.com/devenes/llm-release-gate/actions/workflows/ci.yml/badge.svg)](https://github.com/devenes/llm-release-gate/actions/workflows/ci.yml)
[![Release Packaging](https://github.com/devenes/llm-release-gate/actions/workflows/release.yml/badge.svg)](https://github.com/devenes/llm-release-gate/actions/workflows/release.yml)
[![Go Version](https://img.shields.io/badge/Go-1.27.4-00ADD8?logo=go&logoColor=white)](go.mod)
[![Report Schema](https://img.shields.io/badge/Schema-llm--release--gate.report%2Fv1-6f42c1)](schemas/report.schema.json)
[![Config API](https://img.shields.io/badge/API-llm--release--gate%2Fv1-0969da)](schemas/suite.schema.json)
[![Offline CI Ready](https://img.shields.io/badge/CI-Zero--Cloud%20Deterministic-2ea44f)](docs/ci-integration.md)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

[**Why LLM Release Gate?**](#-why-llm-release-gate) •
[**How It Works**](#-how-it-works) •
[**Quick Start**](#-quick-start) •
[**Example Workflows**](#-example-workflows) •
[**Exit Code Contract**](#-release-decision--exit-code-contract) •
[**Cross-Platform Releases**](#-cross-platform-distribution--packaging) •
[**Documentation**](#-documentation-hub)

</div>

---

> [!IMPORTANT]
> **Central Operational Question:**
> *Does the available evaluation evidence justify allowing this candidate model, prompt, LoRA adapter, or AI application configuration to proceed to release?*

**LLM Release Gate** is a single-binary Go CLI that sits at the **CI/CD release qualification boundary**. Rather than replacing comprehensive evaluation frameworks like Promptfoo, DeepEval, or EleutherAI `lm-evaluation-harness`, it provides a strict, deterministic **release-policy, baseline-comparability, and evidence-completeness layer**—coupled with a lightweight local evaluation engine for zero-credential CI verification.

---

## ✨ Why LLM Release Gate?

Most LLM evaluation tools focus on executing prompts or computing benchmark scores. In production CI/CD pipelines, platform teams face a different set of release-engineering problems:

| Release Engineering Challenge | General Evaluation Frameworks | 🛡️ LLM Release Gate |
|---|---|---|
| **Incomplete or Errored Runs** | Often conflated with test failures (`exit 1`) or silently omitted from averages | Explicitly separates **`BLOCKED` / `NOT_RUN` (`exit 3`)** from **`FAIL` (`exit 1`)**; `LIMITED` evidence can never pass |
| **Baseline Drift & Incomparability** | Rarely verify if two reports used the exact same dataset bytes or execution profile | Verifies **SHA-256 dataset digests**, suite versions, grader versions, and execution profiles before computing deltas |
| **Performance Attribution** | Compare raw latencies even when environments or routing differ | Separates **`QualityComparable`** from **`PerformanceComparable`**; blocks false latency attribution across environments |
| **Missing Measurements** | Frequently default missing metrics or latencies to `0.0` | Preserves **`null` (`N/A (unavailable)`)** for unmeasured metrics; never fabricates token counts or percentiles |
| **Configuration Errors** | Often discovered mid-run after spending API tokens | Strict pre-flight validation (`KnownFields`, JSON Schema validation) fails fast with **`exit 2`** before any model call |
| **CI Runtime Footprint** | Require Python/Node.js toolchains or SaaS logins | **Single static Go binary**, zero cloud dependencies, deterministic `fake` provider + `openai-compatible` HTTP adapter |

---

## 🔄 How It Works

```mermaid
flowchart LR
    subgraph Inputs["1. Inputs & Provenance"]
        S["Suite YAML<br/>(llm-release-gate/v1)"]
        D["Dataset JSONL<br/>(SHA-256 Digest)"]
        C["Candidate YAML<br/>(fake | openai-compatible)"]
        PF["External Results<br/>(Promptfoo v3 JSON)"]
    end

    subgraph Engine["2. Evaluation & Normalization"]
        VAL["Pre-Flight Validator<br/>(Exit 2 on Invalid)"]
        NAT["Native Runner &<br/>Deterministic Graders"]
        ING["Promptfoo v3<br/>Ingestion Adapter"]
    end

    subgraph Qualification["3. Release Qualification Layer"]
        MET["Metrics Aggregator<br/>(Null-Safe, p50/p95)"]
        BASE["Baseline Comparator<br/>(Quality vs Perf)"]
        POL["Release Policy<br/>State Machine"]
    end

    subgraph Outputs["4. Deterministic Outputs"]
        DEC["Gate Decision<br/>PASS (0) | FAIL (1) | BLOCKED (3)"]
        REP["Dual Artifacts<br/>report.json + report.md"]
    end

    S & D & C --> VAL --> NAT --> MET
    PF --> ING --> MET
    MET --> BASE --> POL
    POL --> DEC & REP
```

---

## 🚀 Quick Start

### 1. Install or Build the CLI

Requires **Go 1.27.4+** (automatically resolved via `GOTOOLCHAIN=auto` from `go.mod`), or download a prebuilt binary from [GitHub Releases](https://github.com/devenes/llm-release-gate/releases):

```bash
# Install directly with Go
go install github.com/devenes/llm-release-gate/cmd/llm-release-gate@latest

# Or clone and build from source
git clone https://github.com/devenes/llm-release-gate.git
cd llm-release-gate
make build
./bin/llm-release-gate version
```

```text
llm-release-gate version 0.2.0 (release)
  commit:         <git-sha> (clean)
  buildDate:      2026-12-06T00:00:00Z
  goVersion:      go1.27.4
  platform:       linux/amd64
  schemaVersion:  llm-release-gate.report/v1
```

You can also inspect structured build provenance as JSON via `./bin/llm-release-gate version --json`, or inspect command-specific flags with `./bin/llm-release-gate <command> --help`.

### 2. Validate Configuration, Dataset, Graders & Baseline (Pre-Flight)

Validates YAML/JSONL syntax, rejects unknown fields, checks for duplicate case IDs, verifies JSON Schema definitions, and checks credential hygiene without calling any model endpoint:

```bash
./bin/llm-release-gate validate \
  --suite examples/basic/suite.yaml \
  --candidate examples/basic/candidate.yaml \
  --baseline examples/basic/baselines/approved.json
```

```text
VALID: suite="customer-assistant" version="1.0.0" (sha256:aacc5f5b...) dataset="examples/basic/cases.jsonl" (3 cases, sha256:c83d9a10...)
```

### 3. Run the Release Gate

````bash
# ✅ PASS Scenario (Exit Code 0)
./bin/llm-release-gate run \
  --suite examples/basic/suite.yaml \
  --candidate examples/basic/candidate.yaml \
  --baseline examples/basic/baselines/approved.json \
  --output artifacts/pass/
# MODE=EVALUATION GATE_STATUS=PASS EVIDENCE=COMPLETE COMPARISON=COMPARABLE EXIT_CODE=0 JSON=artifacts/pass/report.json MARKDOWN=artifacts/pass/report.md

# ❌ FAIL Scenario — Required JSON Schema Violation (Exit Code 1)
./bin/llm-release-gate run \
  --suite examples/basic/suite.yaml \
  --candidate examples/basic/candidate-fail.yaml \
  --output artifacts/fail/
# MODE=EVALUATION GATE_STATUS=FAIL EVIDENCE=COMPLETE COMPARISON=NOT_APPLICABLE EXIT_CODE=1 JSON=artifacts/fail/report.json MARKDOWN=artifacts/fail/report.md

# 🚧 BLOCKED Scenario — Upstream Model Timeout / Incomplete Evidence (Exit Code 3)
./bin/llm-release-gate run \
  --suite examples/basic/suite.yaml \
  --candidate examples/basic/candidate-blocked.yaml \
  --output artifacts/blocked/
# MODE=EVALUATION GATE_STATUS=BLOCKED EVIDENCE=LIMITED COMPARISON=NOT_APPLICABLE EXIT_CODE=3 JSON=artifacts/blocked/report.json MARKDOWN=artifacts/blocked/report.md

# 📉 REGRESSION Scenario — Latency p95 Exceeds Baseline Limit (Exit Code 1)
./bin/llm-release-gate run \
  --suite examples/basic/suite.yaml \
  --candidate examples/basic/candidate-regression.yaml \
  --baseline examples/basic/baselines/approved.json \
  --output artifacts/regression/
# MODE=EVALUATION GATE_STATUS=FAIL EVIDENCE=COMPLETE COMPARISON=COMPARABLE EXIT_CODE=1 JSON=artifacts/regression/report.json MARKDOWN=artifacts/regression/report.md
````

### 4. Compare Existing Reports Offline (Zero Model Calls)

```bash
./bin/llm-release-gate compare \
  --baseline examples/basic/baselines/approved.json \
  --candidate artifacts/pass/report.json \
  --suite examples/basic/suite.yaml \
  --output artifacts/comparison/
```

### 5. Ingest External Promptfoo (`v3`) Evaluation Results

```bash
./bin/llm-release-gate ingest \
  --source promptfoo \
  --input testdata/promptfoo/valid-v3.json \
  --output artifacts/promptfoo-normalized/
```

### 6. Bind Model Bundles & Emit Signed DSSE Attestations (Optional)

Verify a `bundle-identity/v1` manifest (`bundle-manifest.json`), bind `candidate.metadata.model_bundle_id`, and emit a cryptographically signed **DSSE v1.0 / in-toto Statement v1** evaluation attestation (`evaluation-evidence/v1`) at evaluation time:

```bash
./bin/llm-release-gate run \
  --suite examples/basic/suite.yaml \
  --candidate examples/basic/candidate.yaml \
  --bundle-manifest path/to/bundle-manifest.json \
  --signing-key path/to/evaluator-key.pem \
  --signing-key-id ci-evaluator-v1 \
  --attestation-output artifacts/attested/evaluation.dsse.json \
  --output artifacts/attested/
```

Supports Ed25519, ECDSA (P-256 / P-384 / P-521), and RSA PEM private keys; keys and manifests are verified pre-flight (`exit 2`) before any model request is issued.

<details>
<summary>📄 <strong>Click to preview a generated Markdown Release Report (<code>report.md</code>)</strong></summary>

```markdown
# LLM Release Gate Report

| Field | Value |
|---|---|
| **Gate Status** | `PASS` |
| **Evidence Quality** | `COMPLETE` |
| **Comparison Status** | `COMPARABLE` |
| **Process Exit Code** | `0` |
| **Schema Version** | `llm-release-gate.report/v1` |
| **Tool Version** | `0.1.0` |

## Identities & Provenance

- **Suite:** `customer-assistant` (version `1.0.0`, digest `sha256:aacc5f5bd47e335484803969a97f415f06e00a6c0681c95a056918f8a22e53fb`)
- **Dataset:** `3` cases (digest `sha256:c83d9a10096a9d2e4bfaaebb8b8e298f724a185c75c4887a81bfdcb4ecd5323a`)
- **Candidate:** `customer-assistant-candidate-v1.1` (provider `fake`, model `fake-deterministic-v1`)
- **Baseline:** `customer-assistant-candidate-v1.1` (provider `fake`, model `fake-deterministic-v1`)

## Decision Reasons

- **[INFO / policy] `ALL_REQUIRED_CHECKS_PASSED`:** all required checks and policy thresholds passed (3/3 cases executed with complete evidence)

## Aggregate Metrics

| Metric | Value |
|---|---|
| Planned / Executed / Passed Cases | `3` / `3` / `3` |
| Pass Rate | `1.0000` (`100.00%`) |
| Request Error Rate | `0.0000` (`0.00%`) |
| Latency Mean / p50 / p95 (ms) | `18.00 ms` / `18.00 ms` / `21.60 ms` |
```

</details>

---

## 🚦 Release Decision & Exit Code Contract

LLM Release Gate keeps **`gateStatus`**, **`evidenceQuality`**, **`comparisonStatus`**, and **`exitCode`** orthogonal and deterministic:

| Exit Code | Gate Status | Evidence Quality | Meaning & CI Action |
|:---:|:---:|:---:|---|
| **`0`** | `PASS` | `COMPLETE` | **Allow Release:** All required assertions, policy thresholds, and comparable baseline checks succeeded with complete evidence. |
| **`1`** | `FAIL` | `COMPLETE` / `LIMITED` | **Reject Release:** A required assertion failed, a quality/latency threshold was breached, or a baseline regression rule failed. |
| **`2`** | _(N/A)_ | _(N/A)_ | **Fail Fast (Invalid Input):** Invalid CLI flags, unknown YAML/JSONL fields, duplicate case IDs, invalid JSON Schema, or unsupported external format. |
| **`3`** | `BLOCKED` / `NOT_RUN` | `LIMITED` | **Hold Release (Incomplete Evidence):** Required model calls failed/timed out, `minSamples` was not met, baseline is `NOT_COMPARABLE`, or suite was not run. |
| **`4`** | _(Internal)_ | _(N/A)_ | **Alert Platform Team:** Unexpected internal or filesystem error while writing evidence artifacts. |

> [!WARNING]
> **Strict Completeness Guarantee:** A `LIMITED` evidence result can **never** receive `GateStatus: PASS` or exit code `0`.

---

## 🧩 Built-In Deterministic Graders

All graders are versioned (`1.0.0`), run locally without secondary LLM judge calls, and validate their configuration before any model request is executed:

| Grader Type | Alias | Description |
|---|---|---|
| `exact-match` | — | Exact text comparison with configurable `caseSensitive`, `trimWhitespace`, and `collapseWhitespace`. |
| `contains` | `required-content` | Verifies presence of `expected` string or `values` array (`matchAny: true/false`). |
| `not-contains` | `forbidden-content` | Ensures none of the specified `forbidden` strings or `values` appear in the output. |
| `json-valid` | — | Strictly parses the output as a single valid JSON value with no trailing tokens. |
| `json-schema` | — | Validates parsed JSON against a Draft 2020-12 / Draft-07 schema (`type`, `required`, `properties`, `additionalProperties`, `enum`, `const`, `minLength`, `maxLength`, `pattern`, `minimum`, `maximum`, `items`, `minItems`, `maxItems`, `uniqueItems`, `allOf`, `anyOf`, `oneOf`). |

---

## ⚙️ Configuration at a Glance

<details>
<summary><strong>Example <code>suite.yaml</code> (EvaluationSuite)</strong></summary>

```yaml
apiVersion: llm-release-gate/v1
kind: EvaluationSuite

metadata:
  name: customer-assistant
  version: "1.0.0"

dataset:
  path: ./cases.jsonl

execution:
  timeout: 15s
  concurrency: 1
  repetitions: 1
  warmupRequests: 0

policy:
  requireAllCases: true
  onIncomplete: block
  onInsufficientSamples: block
  allowOptionalFailures: true
  minPassRate: 1.0
  maxLatencyP95Ms: 250.0
  regression:
    requireComparableBaseline: true
    onIncomparableBaseline: block
    maxPassRateDrop: 0.0
    maxErrorRateIncrease: 0.0
    maxLatencyP95IncreasePercent: 25.0
    maxLatencyMeanIncreasePercent: 25.0

artifacts:
  includeRawOutputs: false
```

</details>

<details>
<summary><strong>Example <code>cases.jsonl</code> (Dataset Test Case)</strong></summary>

```json
{
  "id": "structured-response-001",
  "input": {
    "messages": [
      { "role": "user", "content": "Return a JSON object containing a status field and numeric code." }
    ]
  },
  "assertions": [
    { "id": "valid-json", "type": "json-valid", "required": true },
    {
      "id": "response-schema",
      "type": "json-schema",
      "required": true,
      "config": {
        "schema": {
          "type": "object",
          "required": ["status", "code"],
          "properties": {
            "status": { "type": "string", "enum": ["ok", "degraded"] },
            "code": { "type": "integer", "minimum": 200, "maximum": 299 }
          },
          "additionalProperties": false
        }
      }
    }
  ],
  "tags": ["structured-output"]
}
```

</details>

---

## 🧪 Example Workflows

The repository includes two complete, self-contained synthetic workflows:

### Example A — Offline Deterministic Evaluation ([`examples/basic/`](examples/basic/README.md))

Demonstrates offline schema validation, content checks, and gate exit codes (`0` PASS, `1` FAIL, `3` BLOCKED) without API keys or external services:

```bash
./bin/llm-release-gate validate --suite examples/basic/suite.yaml --candidate examples/basic/candidate.yaml
./bin/llm-release-gate run --suite examples/basic/suite.yaml --candidate examples/basic/candidate.yaml --output artifacts/example-a/pass/
```

### Example B — Baseline Regression Qualification ([`examples/baseline-regression/`](examples/baseline-regression/README.md))

Demonstrates comparing an upgraded model candidate (`v1.1`) against an approved baseline (`v1.0`) to enforce `maxPassRateDrop: 0.0` and `maxLatencyP95IncreasePercent: 20.0`:

```bash
# 1. Passing candidate upgrade (Exit Code 0)
./bin/llm-release-gate run \
  --suite examples/baseline-regression/suite.yaml \
  --candidate examples/baseline-regression/candidate-pass.yaml \
  --baseline examples/baseline-regression/baselines/approved.json \
  --output artifacts/example-b/pass/

# 2. Candidate with +150% latency regression (Exit Code 1)
./bin/llm-release-gate run \
  --suite examples/baseline-regression/suite.yaml \
  --candidate examples/baseline-regression/candidate-fail-latency.yaml \
  --baseline examples/baseline-regression/baselines/approved.json \
  --output artifacts/example-b/fail-latency/
```

---

## 📦 Cross-Platform Distribution & Packaging

Build release binaries, `.tar.gz`/`.zip` archives, `SHA256SUMS`, and `manifest.json` for all 5 supported target platforms:

```bash
make release-artifacts
(cd dist && shasum -a 256 -c SHA256SUMS)
```

| Target OS | Architecture | Binary Artifact | Archive Format | Verification Status |
|---|---|---|---|---|
| **macOS** | `arm64` (Apple Silicon) | `llm-release-gate_<ver>_darwin_arm64` | `.tar.gz` | Compiled & Runtime-Tested (`darwin/arm64`) |
| **macOS** | `amd64` (Intel) | `llm-release-gate_<ver>_darwin_amd64` | `.tar.gz` | Cross-Compiled (`CGO_ENABLED=0`) |
| **Linux** | `amd64` (`x86_64`) | `llm-release-gate_<ver>_linux_amd64` | `.tar.gz` | Compiled & Runtime-Tested (GitHub Actions Ubuntu) |
| **Linux** | `arm64` (`aarch64`) | `llm-release-gate_<ver>_linux_arm64` | `.tar.gz` | Cross-Compiled (`CGO_ENABLED=0`) |
| **Windows** | `amd64` (`x86_64`) | `llm-release-gate_<ver>_windows_amd64.exe` | `.zip` | Cross-Compiled (`CGO_ENABLED=0`) |

---

## 🛠️ Developer Commands

```bash
make check              # Run fmt-check, go vet, race-enabled tests, golangci-lint, govulncheck, build, and E2E smoke checks
make test-race          # Run unit, HTTP integration, and E2E suite with Go race detector
make lint               # Run go vet, gofmt check, and golangci-lint
make vulncheck          # Run govulncheck static vulnerability analysis (Go 1.27.4)
make validate-examples  # Validate Example A (examples/basic) and Example B (examples/baseline-regression)
make release-artifacts  # Build cross-platform binaries, archives, SHA256SUMS, and manifest.json in dist/
```

---

## 📚 Documentation Hub

Detailed specifications, mathematical formulas, security controls, and architectural boundaries are maintained in dedicated documents:

| Document | Contents |
|---|---|
| [**Product Positioning & Phase 0 Validation**](docs/product-positioning.md) | Ecosystem comparison (Promptfoo, DeepEval, `lm-eval`), release-gate gap analysis, and scope boundaries. |
| [**Architecture & Responsibility Boundaries**](docs/architecture.md) | Component boundaries, package layout tree, and data-flow invariants. |
| [**Configuration & Dataset Contract**](docs/configuration.md) | Full reference for `EvaluationSuite`, `CandidateConfig`, JSONL test cases, graders, and SHA-256 digest rules. |
| [**Evaluation & Baseline Methodology**](docs/evaluation-methodology.md) | Gate state machine, percentile interpolation, `QualityComparable` vs `PerformanceComparable`, and zero-baseline handling. |
| [**Security, Privacy & Secret Handling**](docs/security.md) | `apiKeyEnv` enforcement, automatic credential redaction, bounded response bodies, and raw-output privacy posture. |
| [**CI/CD Integration Guide**](docs/ci-integration.md) | GitHub Actions workflows, exit-code handling in pipelines, and isolated `workflow_dispatch` live-endpoint runs. |
| [**JSON Schemas (`schemas/`)**](schemas/) | Machine-readable JSON Schemas for [`report.schema.json`](schemas/report.schema.json), [`suite.schema.json`](schemas/suite.schema.json), [`candidate.schema.json`](schemas/candidate.schema.json), and [`dataset-case.schema.json`](schemas/dataset-case.schema.json). |
| [**Changelog**](CHANGELOG.md) | Release history and versioned changes. |

---

## 📄 License

Distributed under the **MIT License**. See [`LICENSE`](LICENSE) for full terms.
