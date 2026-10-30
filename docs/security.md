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
- **Artifact Checksums:** SHA-256 digests (`sha256:...`) recorded in `report.json` and `dist/SHA256SUMS` identify file content integrity and detect accidental drift; they are content hashes, not cryptographic signatures or SLSA provenance attestations.
- **Patched Go Toolchain (`go1.27.3`):** `go.mod` pins `go 1.27.3` (resolving standard library `crypto/x509` advisory `GO-2026-6809` present in `go1.27.2`). Both `govulncheck ./...` and third-party module scans report `0` vulnerabilities.
