GO        ?= go
BIN       ?= bin
COVER_OUT ?= artifacts/coverage.out
COVER_MIN ?= 85

.PHONY: all build test lint fuzz-smoke conformance dev docs release-snapshot verify-suite vendor-suite secrets-scan cover

all: build test

build:
	@mkdir -p $(BIN)
	CGO_ENABLED=0 $(GO) build -trimpath -o $(BIN)/emgp-gateway ./cmd/emgp-gateway

test:
	$(GO) test -race ./...

lint:
	@command -v golangci-lint >/dev/null || { echo "install golangci-lint: https://golangci-lint.run/"; exit 1; }
	gofmt -l cmd internal tools | tee /tmp/gofmt.out
	@test ! -s /tmp/gofmt.out
	$(GO) vet ./...
	golangci-lint run ./...

fuzz-smoke:
	$(GO) test ./internal/mcp -fuzz=FuzzParseRequest -fuzztime=20s
	$(GO) test ./internal/config -fuzz=FuzzLoadConfig -fuzztime=20s
	$(GO) test ./internal/protocol -fuzz=FuzzTransportHeaders -fuzztime=20s
	$(GO) test ./internal/identity/jwt -fuzz=FuzzParseJWT -fuzztime=20s
	$(GO) test ./internal/identity/jwks -fuzz=FuzzParseJWKS -fuzztime=20s

conformance: build
	bash conformance/harness.sh

dev: build
	bash scripts/dev.sh

docs:
	@ls docs docs/adr

# Dry run. --snapshot already skips publish; --skip=sign avoids keyless cosign (no OIDC).
release-snapshot:
	goreleaser release --snapshot --clean --skip=sign,publish

verify-suite:
	bash scripts/verify-suite.sh
	python3 scripts/suite_vendor.py verify
	python3 -m unittest discover -s scripts -p 'test_suite_vendor.py' -v

# Refresh only in a dedicated vendor-update branch/PR. TAG must be an immutable release tag.
vendor-suite:
	@test -n "$(TAG)" || { echo "usage: make vendor-suite TAG=vX.Y.Z" >&2; exit 2; }
	python3 scripts/suite_vendor.py vendor --tag "$(TAG)"

secrets-scan:
	bash scripts/secrets-scan.sh

cover:
	@mkdir -p artifacts
	$(GO) test ./... -covermode=atomic -coverpkg=./... -coverprofile=$(COVER_OUT)
	python3 scripts/check-coverage.py $(COVER_OUT)
