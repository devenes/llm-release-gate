BINARY_NAME := llm-release-gate
BUILD_DIR := bin
DIST_DIR := dist
GO ?= go
GOLANGCI_LINT ?= golangci-lint
GOVULNCHECK ?= $(shell which govulncheck 2>/dev/null || echo $(shell $(GO) env GOPATH)/bin/govulncheck)

VERSION ?= 0.1.0-dev
BUILD_TYPE ?= development
GIT_COMMIT := $(shell git rev-parse HEAD 2>/dev/null || echo unknown)
BUILD_DATE := $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")
PKG_IMPORT := github.com/devenes/llm-release-gate/internal/result
LDFLAGS := -s -w \
	-X $(PKG_IMPORT).ToolVersion=$(VERSION) \
	-X $(PKG_IMPORT).GitCommit=$(GIT_COMMIT) \
	-X $(PKG_IMPORT).BuildDate=$(BUILD_DATE) \
	-X $(PKG_IMPORT).BuildType=$(BUILD_TYPE)

.PHONY: all build test test-race vet fmt fmt-check lint vulncheck validate-examples e2e release-artifacts check clean

all: check

build:
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BUILD_DIR)/$(BINARY_NAME) ./cmd/llm-release-gate

test:
	$(GO) test -v ./...

test-race:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -s -w .

fmt-check:
	@unformatted=$$(gofmt -l .); \
	if [ -n "$$unformatted" ]; then \
		echo "The following files are not formatted with gofmt:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

lint: vet fmt-check
	@if command -v $(GOLANGCI_LINT) >/dev/null 2>&1; then \
		$(GOLANGCI_LINT) run ./...; \
	else \
		echo "golangci-lint not installed; skipping golangci-lint (go vet and fmt-check passed)"; \
	fi

vulncheck:
	@if [ -x "$(GOVULNCHECK)" ]; then \
		"$(GOVULNCHECK)" ./...; \
	else \
		echo "govulncheck not installed; skipping vulnerability scan"; \
	fi

validate-examples: build
	./$(BUILD_DIR)/$(BINARY_NAME) validate --suite examples/basic/suite.yaml --candidate examples/basic/candidate.yaml --baseline examples/basic/baselines/approved.json
	./$(BUILD_DIR)/$(BINARY_NAME) validate --suite examples/baseline-regression/suite.yaml --candidate examples/baseline-regression/candidate-pass.yaml --baseline examples/baseline-regression/baselines/approved.json

e2e: build
	@rm -rf artifacts/ci-smoke
	./$(BUILD_DIR)/$(BINARY_NAME) run --suite examples/basic/suite.yaml --candidate examples/basic/candidate.yaml --baseline examples/basic/baselines/approved.json --output artifacts/ci-smoke/pass
	./$(BUILD_DIR)/$(BINARY_NAME) compare --baseline examples/basic/baselines/approved.json --candidate artifacts/ci-smoke/pass/report.json --suite examples/basic/suite.yaml --output artifacts/ci-smoke/compare
	./$(BUILD_DIR)/$(BINARY_NAME) run --suite examples/baseline-regression/suite.yaml --candidate examples/baseline-regression/candidate-pass.yaml --baseline examples/baseline-regression/baselines/approved.json --output artifacts/ci-smoke/example-b-pass
	./$(BUILD_DIR)/$(BINARY_NAME) ingest --source promptfoo --input testdata/promptfoo/valid-v3.json --output artifacts/ci-smoke/promptfoo

release-artifacts:
	chmod +x scripts/package-release.sh
	VERSION=$${RELEASE_VERSION:-0.1.0-rc.1} BUILD_TYPE=$${RELEASE_BUILD_TYPE:-release-candidate} DIST_DIR=$(DIST_DIR) ./scripts/package-release.sh

check: fmt-check vet test-race lint vulncheck build validate-examples e2e

clean:
	rm -rf $(BUILD_DIR) artifacts/ coverage.out
