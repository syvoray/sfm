# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors

GO_TOOL := go tool -modfile=tools.mod

VERSION ?= dev
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
LDFLAGS := -X github.com/syvoray/sfm/server/internal/buildinfo.Version=$(VERSION) \
           -X github.com/syvoray/sfm/server/internal/buildinfo.Commit=$(COMMIT)

.PHONY: generate test test-live build lint check-generated license-check

generate:
	$(GO_TOOL) oapi-codegen -config internal/httpapi/oapi-codegen.yaml ../api/openapi.yaml
	$(GO_TOOL) sqlc generate

test:
	go test -race -count=1 ./...

# Capability tests against a real provider; see internal/ai/live_test.go for the variables.
test-live:
	go test -tags live -count=1 -run TestLive -v ./internal/ai/

.PHONY: eval
eval: ## Score the classification against a live model (never in CI). Needs SFM_EVAL_BASE_URL and SFM_EVAL_MODEL.
	go test -tags live -count=1 -run TestEvalClassification -v ./internal/evalset/

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/sfm ./cmd/sfm

lint:
	go vet ./...
	$(GO_TOOL) golangci-lint run

# Regenerates, then fails when that changed anything against the git index or left new files.
check-generated: generate
	@git diff --quiet -- . ../api && test -z "$$(git ls-files --others --exclude-standard -- . ../api)" || { \
	  git status --short -- . ../api; \
	  echo "generated code is out of date: run 'make server-generate' and commit"; exit 1; }

ALLOWED_LICENSES := Apache-2.0,MIT,BSD-2-Clause,BSD-3-Clause,ISC,Zlib,MPL-2.0

license-check:
	$(GO_TOOL) go-licenses check ./... --ignore github.com/syvoray/sfm --allowed_licenses=$(ALLOWED_LICENSES)
