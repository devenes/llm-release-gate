# Product Positioning & Phase 0 Validation

- **Review Date:** 2026-10-29
- **Status:** Validated for MVP Implementation
- **Target Scope:** Go-native, evaluator-independent release qualification layer and deterministic offline evaluation engine

---

## 1. Executive Summary

**LLM Release Gate** answers a single operational question in CI/CD pipelines:

> **Does the available evaluation evidence justify allowing this candidate version to proceed to release?**

Existing tools in the LLM evaluation ecosystem excel at running prompts against models, computing model-graded or heuristic scores, and executing large academic benchmarks. However, platform and release engineering teams still lack a lightweight, deterministic, single-binary **release qualification layer** that enforces strict baseline comparability, explicit evidence completeness rules, deterministic release-policy semantics (`PASS`, `FAIL`, `BLOCKED`, `NOT_RUN`), and predictable process exit codes (`0` through `4`) without requiring Python runtimes, Node.js toolchains, or live cloud credentials in standard CI workflows.

---

## 2. Sources Inspected

During Phase 0 validation on **2026-10-29**, the official documentation and output contracts of the following projects were reviewed:

1. **Promptfoo** (`https://www.promptfoo.dev/docs/`)
   - Inspected configuration structure, assertion types (`equals`, `contains`, `is-json`, `is-valid-json-schema`), CLI evaluation behavior, and the `v3` JSON output contract (`version`, `timestamp`, `results.prompts`, `results.providers`, `results.results[].gradingResult`, `results.results[].response`, `results.stats`).
2. **DeepEval** (`https://deepeval.com/docs/introduction`)
   - Inspected `LLMTestCase`, metric threshold evaluation (`threshold=0.7`, `is_successful`), Pytest integration (`deepeval test run`), and CI/CD regression workflows.
3. **EleutherAI `lm-evaluation-harness`** (`https://github.com/EleutherAI/lm-evaluation-harness`)
   - Inspected the benchmark output JSON schema (`results`, `versions`, `n-shot`, `higher_is_better`, `n-samples`, `config`, and optional `samples` logs).

---

## 3. Evaluation Against the Four Reference Scenarios

We evaluated how existing tools behave across four release-engineering scenarios and where a dedicated release-gate layer adds value:

| Scenario | Existing Tools (Promptfoo / DeepEval / `lm-eval`) | Gap Addressed by LLM Release Gate |
|---|---|---|
| **1. All required checks pass** | Supported. Tools exit `0` or output aggregate scores. | Binds the pass decision to explicit evidence-quality verification (`COMPLETE` vs `LIMITED`), dataset/suite SHA-256 digests, and a versioned release report contract. |
| **2. Required structured-output assertion fails** | Supported in Promptfoo (`is-json`, `is-valid-json-schema`) and DeepEval (custom/JSON metrics). | Separates **required** vs **optional (warning-only)** assertions inside an explicit release policy, validates JSON Schema definitions prior to model execution (`validate` command, exit code `2`), and maps required assertion failures deterministically to `FAIL` (exit code `1`). |
| **3. Configured performance threshold is violated** | Partial. Promptfoo records per-call `latency` and supports per-test latency assertions; `lm-eval` focuses on accuracy metrics rather than transport latency percentiles. | Aggregates observed latency distributions (`min`, `max`, `mean`, `p50`, `p95`) with sample-count guards, checks whether baseline and candidate execution profiles are actually comparable before computing latency deltas, and enforces configurable absolute/relative regression limits. |
| **4. Required evaluation cannot be completed** | Often conflated with test failure (`exit 1`) or silently omitted when sample subsets fail or outputs are missing. | Explicitly distinguishes **policy/assertion failure (`FAIL`, exit code `1`)** from **incomplete/blocked evidence (`BLOCKED` or `NOT_RUN`, exit code `3`)** and **configuration errors (exit code `2`)**. Missing or insufficient samples can never silently produce `PASS`. |

---

## 4. Capability Analysis of Existing Frameworks

### Promptfoo
- **Strengths:** Rich provider ecosystem, red-teaming, matrix prompt/model evaluations, and well-structured JSON output (`version: 3`).
- **Release-Gate Gaps:**
  - Does not natively verify whether two separate JSON evaluation artifacts share identical dataset digests, suite versions, and comparable execution settings before computing release regression deltas.
  - When a test row encounters a transport error or missing `gradingResult`, CI pipelines need a dedicated policy layer to classify whether the release is `BLOCKED` (infrastructure/evidence issue) vs `FAIL` (quality regression).

### DeepEval
- **Strengths:** Python/Pytest-native developer experience, strong LLM-as-a-judge metrics (G-Eval, Faithfulness, Answer Relevancy).
- **Release-Gate Gaps:**
  - Coupled to Python and frequently relies on secondary judge LLM API calls, making zero-credential deterministic CI gating harder to guarantee without custom mocks.
  - Historical baseline comparison typically relies on hosted SaaS (Confident AI) rather than offline, git-committed baseline artifacts with cryptographic digest verification.

### EleutherAI `lm-evaluation-harness`
- **Strengths:** Gold standard for academic and foundation-model benchmarking (`mmlu`, `gsm8k`, etc.), tracks task `versions`, `higher_is_better`, and `n-samples`.
- **Release-Gate Gaps:**
  - Designed for batch foundation-model benchmarking (typically GPU-backed) rather than application-level structured-output contracts, operational latency gating, or CI release qualification exit codes.

---

## 5. Product Boundary: Implement vs. Integrate

### What LLM Release Gate Implements Directly
1. **Versioned Configuration & Dataset Contract:** Strict YAML suite validation (`llm-release-gate/v1`) and JSONL case validation with SHA-256 digest computation and pre-flight schema verification.
2. **Deterministic Local Evaluation & Grading Engine:** Offline fake provider for testing, OpenAI-compatible HTTP chat-completions adapter with strict timeouts and secret redaction, and deterministic graders (`exact-match`, `contains`, `not-contains`, `json-valid`, `json-schema`).
3. **Evidence Completeness & Metrics Aggregation:** Explicit tracking of planned vs. executed samples, request errors, timeouts, and observed latency statistics (`min`, `max`, `mean`, `p50`, `p95`), preserving `null` for unavailable measurements instead of substituting `0`.
4. **Baseline Comparability & Regression Engine:** Verification of suite identity, dataset digest, grader compatibility, and execution profile before computing absolute deltas (for higher-is-better metrics) or relative percentage deltas (for lower-is-better metrics).
5. **Release Policy Engine & Exit Code Contract:** Deterministic state machine producing `GateStatus` (`PASS`, `FAIL`, `BLOCKED`, `NOT_RUN`), `EvidenceQuality` (`COMPLETE`, `LIMITED`), `ComparisonStatus` (`COMPARABLE`, `NOT_COMPARABLE`, `NOT_APPLICABLE`), and process exit codes (`0`..`4`).
6. **Dual-Format Reporting:** Machine-readable JSON (`llm-release-gate.report/v1`) and human-readable Markdown generated from the exact same decision struct.

### What LLM Release Gate Integrates (Rather Than Reimplementing)
1. **External Evaluator Ingestion (`ingest --source promptfoo`):** Normalizes documented Promptfoo `v3` JSON results into the internal release-gate contract while preserving source provenance, surfacing unmapped fields, and rejecting unsupported or malformed schemas.
2. **LLM-as-a-Judge & Academic Benchmarks:** Delegated to upstream evaluators (such as Promptfoo) whose results can be ingested and governed by LLM Release Gate policies.

---

## 6. Remaining Assumptions and Explicit Limitations

1. **Byte-Level Digest Semantics:** Suite and dataset digests use SHA-256 over normalized line endings (`\n`). They detect file drift reliably but do not prove semantic equivalence between differently ordered JSON keys.
2. **Mock vs. Production Provider Behavior:** In-process HTTP tests verify the OpenAI-compatible transport contract, error classification, and secret redaction, but do not prove compatibility with every third-party proxy or proprietary vendor extension.
3. **Latency Comparability:** End-to-end latency comparisons are only meaningful when baseline and candidate runs share comparable execution environments and concurrency settings. When execution profiles differ, LLM Release Gate marks performance comparability as false and records an explicit note.
4. **Promptfoo Schema Scope:** Ingestion explicitly targets the documented Promptfoo `v3` JSON export structure (`version: 3` with `results.results` array). Earlier or custom unversioned exports are rejected with exit code `2`.
