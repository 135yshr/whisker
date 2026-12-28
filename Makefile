.PHONY: all build test test-update lint vet generate clean install wasm test-wasm docs examples site cover hooks help

all: build

## build: Build the whisker compiler
build:
	go build -o whisker ./cmd/whisker

## install: Install whisker to $GOPATH/bin
install:
	go install ./cmd/whisker

## test: Run all tests
# internal/cli is run after the others, alone: beside them on 4 cores it takes
# twice as long, near the 30 minutes go test gives a package, and the whole run
# is no shorter.
test:
	pkgs=$$(go list ./...) || exit 1; status=0; \
	go test -timeout 30m $$(echo "$$pkgs" | grep -v '/internal/cli$$') || status=1; \
	go test -timeout 30m ./internal/cli || status=1; \
	exit $$status

## test-update: Update golden files
test-update:
	go test ./compiler/ -update

## lint: Run golangci-lint (install with: go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0)
lint:
	golangci-lint run ./...

## vet: Run go vet
vet:
	go vet ./...

## generate: Run go generate (requires stringer)
generate:
	go install golang.org/x/tools/cmd/stringer@v0.53.0
	go generate ./...

## wasm: Build the playground's WebAssembly into static/playground
wasm:
	scripts/build-wasm.sh

## test-wasm: Run the playground's tests as WASM (needs node on the PATH)
test-wasm:
	PATH="$$PATH:$$(go env GOROOT)/lib/wasm" GOOS=js GOARCH=wasm go test ./cmd/playground/

## docs: Copy docs/ into content/doc for Hugo
docs:
	scripts/sync-docs.sh

## examples: Run examples/*.wsk in the playground's WebAssembly and compare with their .out files
examples: wasm
	node scripts/check-examples.js

## site: Build everything the site needs and serve it with Hugo
site: docs wasm
	hugo server

## cover: Run tests with coverage report
cover:
	go test ./... -coverprofile=coverage.out
	go tool cover -html=coverage.out -o coverage.html

## clean: Remove build artifacts
clean:
	rm -f whisker coverage.out coverage.html

## hooks: Run make test before every git push (needs z3 4.13.3 or a later 4.13)
# Git then reads its hooks from .githooks alone. It stops rather than leave
# hooks of your own unrun: those in another hooks directory, or in .git/hooks.
hooks:
	@set -e; \
	current=$$(git config core.hooksPath || true); \
	if [ -n "$$current" ] && [ "$$current" != .githooks ]; then \
	  echo "make hooks: Git reads its hooks from $$current. Move them to .githooks first." >&2; exit 1; \
	fi; \
	own=$$(ls "$$(git rev-parse --git-common-dir)/hooks" 2>/dev/null | grep -v '\.sample$$' || true); \
	if [ -n "$$own" ]; then \
	  echo "make hooks: .git/hooks has hooks of your own ($$own), which Git would stop running. Move them to .githooks first." >&2; exit 1; \
	fi; \
	git config core.hooksPath .githooks; \
	echo "make hooks: git push now runs make test first."

## help: Show this help
help:
	@echo "Usage: make [target]"
	@echo ""
	@sed -n 's/^## //p' $(MAKEFILE_LIST) | column -t -s ':'
