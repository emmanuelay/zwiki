BINARY_NAME=zwiki
INSTALL_DIR ?= $(HOME)/.local/bin
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.DEFAULT_GOAL := help

help: ## Show available commands
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-10s %s\n", $$1, $$2}'

build: ## Build the binary
	go build -ldflags "-X main.version=$(VERSION)" -o $(BINARY_NAME) ./cmd/zwiki

install: build ## Build and symlink the binary into $(INSTALL_DIR) (default ~/.local/bin)
	@mkdir -p $(INSTALL_DIR)
	ln -sfn $(CURDIR)/$(BINARY_NAME) $(INSTALL_DIR)/$(BINARY_NAME)
	@echo "Installed: $(INSTALL_DIR)/$(BINARY_NAME) -> $(CURDIR)/$(BINARY_NAME)"

uninstall: ## Remove the symlink from $(INSTALL_DIR)
	rm -f $(INSTALL_DIR)/$(BINARY_NAME)

run: build ## Build and run on the example wiki in ./tests
	./$(BINARY_NAME) -port 1337 ./tests

test: ## Run all tests (with the race detector)
	go test -race ./...

lint: ## Run go vet (CI also runs staticcheck and govulncheck)
	go vet ./...

export: build ## Export the example wiki to ./zwiki-site (which must not exist yet)
	./$(BINARY_NAME) export -out zwiki-site ./tests

vendor-codemirror: ## Rebuild web/vendor/codemirror/codemirror.js (needs npm)
	cd tools/codemirror && npm install --no-audit --no-fund && npm run build

develop: ## Run with hot reload (ARGS override, e.g. make develop ARGS="-port 8080 ~/wiki")
	@command -v air >/dev/null 2>&1 || { $(MAKE) doctor; exit 1; }
	air -- $(ARGS)

doctor: ## Check that required tools are installed
	@echo "Checking dependencies..."
	@command -v go >/dev/null 2>&1 && echo "  go: $$(go version)" || echo "  go: NOT INSTALLED"
	@command -v air >/dev/null 2>&1 && echo "  air: installed" || echo "  air: NOT INSTALLED (go install github.com/air-verse/air@latest)"

.PHONY: help build install uninstall run test lint export vendor-codemirror develop doctor
