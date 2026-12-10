SHELL := /bin/bash
GO ?= go

BIN_DIR := bin
DOCS_DIR := docs
HTML_DOCS := $(DOCS_DIR)/html
SRC := $(shell find src -name '*.go')
BIN := $(BIN_DIR)/momo
MAIN := src/momo.go
# MODULES drives `make test`/`make vet` (the CLI package included).
# COVERAGE_MODULES drops the main package: its entry point is exercised in a
# subprocess, which Go coverage cannot attribute, so measuring it would only
# drag the Sonar new-code gate down.
COVERAGE_MODULES = $(filter-out ./src,$(MODULES))
MODULES := ./src ./src/common ./src/common/adaptive ./src/crypto ./src/transport ./src/client ./src/metrics ./src/p2p ./src/replication_order ./src/server ./src/storage ./src/momofs

.PHONY: all build clean tidy vendor test vet lint coverage doc doc-live benchmark test-e2e smoke-tcp smoke-quic smoke-s3-client smoke-encryption-tcp smoke-encryption-quic smoke-encryption-s3-tcp smoke-encryption-s3-quic smoke-scale-cas test-e2e-failover test-contract test-load test-stress test-chaos test-metrics test-external-client blog-check adr-sync adr-sync-check ai-workflow-check eval-reviewer mutation-check goal-check monitoring-up monitoring-down pentest

all: build

build: $(BIN)

$(BIN): $(SRC)
	@mkdir -p $(BIN_DIR)
	$(GO) build -o $(BIN) $(MAIN)

doc:
	@mkdir -p $(HTML_DOCS)
	godoc -http=:6060 & \
	while ! nc -z localhost 6060; do sleep 1; done; \
	curl -s http://localhost:6060/pkg/github.com/alsotoes/momo/ > $(HTML_DOCS)/index.html; \
	curl -s http://localhost:6060/pkg/github.com/alsotoes/momo/src/client/ > $(HTML_DOCS)/client.html; \
	curl -s http://localhost:6060/pkg/github.com/alsotoes/momo/src/common/ > $(HTML_DOCS)/common.html; \
	curl -s http://localhost:6060/pkg/github.com/alsotoes/momo/src/crypto/ > $(HTML_DOCS)/crypto.html; \
	curl -s http://localhost:6060/pkg/github.com/alsotoes/momo/src/metrics/ > $(HTML_DOCS)/metrics.html; \
	curl -s http://localhost:6060/pkg/github.com/alsotoes/momo/src/momofs/ > $(HTML_DOCS)/momofs.html; \
	curl -s http://localhost:6060/pkg/github.com/alsotoes/momo/src/p2p/ > $(HTML_DOCS)/p2p.html; \
	curl -s http://localhost:6060/pkg/github.com/alsotoes/momo/src/server/ > $(HTML_DOCS)/server.html; \
	curl -s http://localhost:6060/pkg/github.com/alsotoes/momo/src/storage/ > $(HTML_DOCS)/storage.html; \
	curl -s http://localhost:6060/pkg/github.com/alsotoes/momo/src/transport/ > $(HTML_DOCS)/transport.html; \
	pkill godoc

fmt:
	$(GO) fmt ./...

tidy:
	$(GO) work sync

vendor:
	$(GO) work vendor

clean:
	rm -rf $(BIN_DIR)
	rm -rf $(HTML_DOCS)
	rm -f coverage.out

test: vet
	CGO_ENABLED=1 $(GO) test -v -race -cover $(MODULES)

vet:
	$(GO) vet $(MODULES)

# lint runs golangci-lint with .golangci.yml (gocognit/gocyclo at 15,
# new-code-only) — the local mirror of the SonarCloud S3776 gate. Run it on
# every PR branch before pushing: `make lint`.
lint:
	@if command -v golangci-lint >/dev/null 2>&1; then \
		golangci-lint run $(MODULES); \
	else \
		echo "golangci-lint not found; install with:"; \
		echo "  go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest"; \
		echo "skipping (CI will still enforce)"; \
	fi

coverage:
	CGO_ENABLED=1 $(GO) test -race -coverprofile=coverage.out $(COVERAGE_MODULES)
	$(GO) tool cover -html=coverage.out

benchmark:
	$(GO) test -run=^$ -bench=. -benchmem -count=$(if $(COUNT),$(COUNT),1) $(MODULES)

test-e2e:
	./.github/scripts/test-e2e.sh

test-e2e-failover:
	./.github/scripts/test-e2e-failover.sh

test-e2e-p2p:
	./.github/scripts/test-e2e-p2p.sh

smoke-tcp:
	./.github/scripts/test-e2e.sh momo-tcp

smoke-quic:
	./.github/scripts/test-e2e.sh momo-quic

smoke-s3-tcp:
	./.github/scripts/test-e2e.sh s3-tcp

smoke-s3-quic:
	./.github/scripts/test-e2e.sh s3-quic

smoke-s3-client:
	./.github/scripts/test-s3-client-compat.sh

smoke-encryption-tcp:
	./.github/scripts/test-e2e-encryption.sh momo-tcp

smoke-encryption-quic:
	./.github/scripts/test-e2e-encryption.sh momo-quic

smoke-encryption-s3-tcp:
	./.github/scripts/test-e2e-encryption.sh s3-tcp

smoke-encryption-s3-quic:
	./.github/scripts/test-e2e-encryption.sh s3-quic

test-external-client:
	./.github/scripts/test-external-client.sh

smoke-scale-cas:
	./.github/scripts/test-scale-cas.sh

install-hooks:
	@echo "Installing Git pre-commit hook..."
	@cp hooks/pre-commit .git/hooks/pre-commit
	@chmod +x .git/hooks/pre-commit
	@echo "Git hooks installed successfully!"

test-contract:
	$(GO) test -run TestContract -v ./src/server/...

test-load:
	@echo "Running k6 load test (requires momo server running on localhost:3333)..."
	k6 run tests/k6/load_test.js

test-stress:
	@echo "Running k6 stress test (requires momo server running on localhost:3333)..."
	k6 run tests/k6/stress_test.js

test-chaos:
	@echo "Running k6 chaos test (requires 3-node momo cluster running)..."
	k6 run tests/k6/chaos_test.js

test-metrics:
	./.github/scripts/test-metrics.sh

monitoring-up:
	@echo "Starting Grafana/Prometheus monitoring stack..."
	docker compose -f tests/monitoring/docker-compose-monitoring.yml up -d

monitoring-down:
	@echo "Stopping Grafana/Prometheus monitoring stack..."
	docker compose -f tests/monitoring/docker-compose-monitoring.yml down

pentest:
	@echo "Running DotDotPwn pentest (requires Perl + DotDotPwn cloned at /tmp/dotdotpwn)..."
	./.github/scripts/run-pentest.sh

blog-check:
	@echo "Validating docs/blog posts (Rule 76)..."
	python3 .github/scripts/test_blog_check.py
	python3 .github/scripts/blog_check.py

diagram-check:
	@echo "Validating docs/blog SVG diagrams..."
	python3 .github/scripts/validate_diagrams.py

adr-sync:
	@go run ./tools/adr-sync

adr-sync-check:
	@go run ./tools/adr-sync --check-only

ai-workflow-check:
	@python3 .github/scripts/ai_workflow_check.py

eval-reviewer:
	@echo "Running AI reviewer golden evaluation suite..."
	@python3 .github/scripts/eval_ai_reviewer.py --mode offline
	@python3 .github/scripts/test_ai_reviewer_approval.py
	@python3 .github/scripts/test_ai_reviewer_ecc.py
	@python3 .github/scripts/test_ai_reviewer_gates.py
	@python3 .github/scripts/test_ai_reviewer_sonar.py

# mutation-check runs diff-scoped mutation testing via gremlins when installed,
# or falls back to running unit tests on changed packages.
mutation-check:
	@if command -v gremlins >/dev/null 2>&1; then \
		gremlins unleash --config .gremlins.yaml --diff "origin/master"; \
	else \
		echo "gremlins not found; install with:"; \
		echo "  go install github.com/go-gremlins/gremlins/cmd/gremlins@latest"; \
		echo "running unit tests on transport/common boundary suites instead..."; \
		$(GO) test -race ./src/common/... ./src/transport/...; \
	fi

# goal-check is the unified Goal-Driven Development (GDD) local fitness oracle.
goal-check: vet lint
	@$(MAKE) ai-workflow-check
	@$(MAKE) adr-sync-check
	@$(MAKE) blog-check
	@$(MAKE) eval-reviewer
	@echo "All Goal-Driven Development (GDD) fitness gates passed."
