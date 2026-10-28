BINARY_NAME := llm-release-gate
BUILD_DIR := bin
GO ?= go
GOLANGCI_LINT ?= golangci-lint
GOVULNCHECK ?= $(shell which govulncheck 2>/dev/null || echo $(shell $(GO) env GOPATH)/bin/govulncheck)

.PHONY: all build test test-race vet fmt fmt-check lint vulncheck validate-examples e2e check clean

all: check

build:
	@mkdir -p $(BUILD_DIR)
	$(GO) build -trimpath -o $(BUILD_DIR)/$(BINARY_NAME) ./cmd/llm-release-gate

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

e2e: build
	@rm -rf artifacts/ci-smoke
	./$(BUILD_DIR)/$(BINARY_NAME) run --suite examples/basic/suite.yaml --candidate examples/basic/candidate.yaml --baseline examples/basic/baselines/approved.json --output artifacts/ci-smoke/pass
	./$(BUILD_DIR)/$(BINARY_NAME) compare --baseline examples/basic/baselines/approved.json --candidate artifacts/ci-smoke/pass/report.json --suite examples/basic/suite.yaml --output artifacts/ci-smoke/compare
	./$(BUILD_DIR)/$(BINARY_NAME) ingest --source promptfoo --input testdata/promptfoo/valid-v3.json --output artifacts/ci-smoke/promptfoo

check: fmt-check vet test-race lint build validate-examples e2e

clean:
	rm -rf $(BUILD_DIR) artifacts/ coverage.out
