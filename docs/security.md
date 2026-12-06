# Security, Privacy & Secret Handling

## 1. Credential Handling Principles

1. **Environment-Variable References Only:**
   - `CandidateConfig` never accepts raw API keys. Credentials for `openai-compatible` endpoints must be referenced by environment variable name via `provider.apiKeyEnv` (validated against `^[A-Za-z_][A-Za-z0-9_]*$`).
   - Supplying a literal credential (such as `sk-...`, `ghp_...`, or `Bearer ...`) in `apiKeyEnv`, candidate metadata, or dataset messages is rejected during pre-flight validation with exit code `2`.

2. **Automatic Secret Redaction:**
   - All transport error messages, HTTP error bodies, ingested Promptfoo error strings, and optional raw outputs pass through `config.RedactSecrets`, which scrubs both the active `apiKeyEnv` value and known token patterns (`sk-...`, `gh[pousr]_...`, `Bearer ...`).
   - Before writing `report.json` or `report.md` to disk, the report renderers perform a final scan and refuse to write an artifact if a secret pattern is detected.

---

## 2. Data Privacy & Raw Output Storage

- **Default Privacy Posture:** `artifacts.includeRawOutputs` defaults to `false`. Ordinary JSON and Markdown reports store only structured assertion outcomes, scores, failure reasons, timings, and token counts—never full prompts or raw model completions.
- **Explicit Raw Output Mode:** Setting `artifacts.includeRawOutputs: true` in `suite.yaml` includes redacted model outputs in `cases[].rawOutput` inside `report.json`. Teams enabling this flag should store generated artifacts in access-controlled CI storage with short retention windows.

---

## 3. Transport Hardening

- **Bounded Timeouts:** Every provider request runs under a `context.WithTimeout` derived from `execution.timeout`.
- **Bounded Response Bodies:** The HTTP adapter enforces a strict read ceiling (`maxResponseBytes`, default `1 MiB` via `io.LimitReader`) to prevent memory exhaustion from misbehaving or malicious endpoints.
- **Artifact Checksums:** SHA-256 digests (`sha256:...`) recorded in `report.json` and `dist/SHA256SUMS` provide content-integrity verification and detect accidental drift.
- **Patched Go Toolchain (`go1.27.4`):** `go.mod` pins `go 1.27.4` (resolving standard library `net/http` advisory `GO-2026-6859` present in `go1.27.3` and `crypto/x509` advisory `GO-2026-6809` present in `go1.27.2`). Both `govulncheck ./...` and third-party module scans report `0` vulnerabilities.

---

## 4. Optional Cryptographic Bundle Binding & DSSE Attestations

When integrating with downstream model-admission or supply-chain verification pipelines (such as [`ai-model-provenance-gate`](https://github.com/devenes/ai-model-provenance-gate)), `llm-release-gate run` supports native artifact binding and evaluation-time cryptographic signing:

- **Bundle Manifest Verification (`--bundle-manifest`):** Recomputes RFC 8785 (JCS) canonical hashes for both `bundle_id` (`bundle-identity/v1`) and `manifest_digest`, rejecting tampered manifests before execution (`exit 2`), and binds `candidate.metadata.model_bundle_id`.
- **Evaluation-Time DSSE Signing (`--signing-key`, `--signing-key-id`, `--attestation-output`):** Validates the evaluator PEM private key (Ed25519, ECDSA P-256/P-384/P-521, or RSA) pre-flight and emits a **DSSE v1.0** envelope wrapping an **in-toto Statement v1** (`evaluation-evidence/v1`) cryptographically binding the model bundle digest, report digest, suite/dataset digests, and gate outcome.
- **Key Hygiene:** Private signing keys are read directly from disk paths supplied via `--signing-key` and are never written to reports, stdout, or stderr.
