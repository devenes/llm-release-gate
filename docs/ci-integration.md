# CI/CD Integration Guide

## 1. Standard Offline CI Pipeline

The default GitHub Actions workflow ([`.github/workflows/ci.yml`](../.github/workflows/ci.yml)) runs on every push and pull request to `main` with:
- Least-privilege permissions (`contents: read`).
- Zero cloud dependencies, zero GPUs, and zero hosted LLM API keys.
- Full verification: `gofmt`, `go vet`, unit/integration/E2E tests with `-race`, example suite validation, and CLI gate scenario execution.

---

## 2. Using `llm-release-gate` in Release Workflows

```yaml
- name: Validate release gate configuration
  run: |
    ./bin/llm-release-gate validate \
      --suite examples/basic/suite.yaml \
      --candidate examples/basic/candidate.yaml \
      --baseline examples/basic/baselines/approved.json

- name: Execute release gate against candidate
  run: |
    ./bin/llm-release-gate run \
      --suite examples/basic/suite.yaml \
      --candidate examples/basic/candidate.yaml \
      --baseline examples/basic/baselines/approved.json \
      --output artifacts/release-gate/
```

### Interpreting Exit Codes in CI
- **`0` (`PASS`):** Allow deployment or promotion to proceed.
- **`1` (`FAIL`):** Block release; inspect `artifacts/release-gate/report.md` for failed required assertions or regression deltas.
- **`2` (Invalid Input):** Fail fast due to broken YAML/JSONL configuration or incompatible schema.
- **`3` (`BLOCKED` / `NOT_RUN`):** Hold release; required evaluation evidence is incomplete (`LIMITED`) or baseline is `NOT_COMPARABLE`.
- **`4` (Internal Error):** Alert platform engineering.

---

## 3. Live Endpoint Integration Workflow

Live model evaluations that require real API credentials are isolated in [`.github/workflows/live-endpoint.yml`](../.github/workflows/live-endpoint.yml) and triggered exclusively via manual `workflow_dispatch`, preventing untrusted pull requests from accessing API secrets or incurring model inference costs.

---

## 4. Cross-Platform Release Packaging Workflow

Release candidate and tagged release builds are managed via [`.github/workflows/release.yml`](../.github/workflows/release.yml) and [`scripts/package-release.sh`](../scripts/package-release.sh):
- **Toolchain:** Explicitly selects patched Go `1.27.4` (`CGO_ENABLED=0`).
- **Pre-Packaging Gate:** Executes `gofmt`, `go vet`, `go test -race`, `govulncheck`, and E2E example verification before building release binaries.
- **Target Matrix:** Cross-compiles `darwin/arm64`, `darwin/amd64`, `linux/amd64`, `linux/arm64`, and `windows/amd64`.
- **Integrity Artifacts:** Produces `SHA256SUMS` and `manifest.json` (`llm-release-gate.manifest/v1`) recording exact commit SHA, build timestamp, Go version, file sizes, SHA-256 digests, and runtime verification status.
