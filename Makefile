# DevTakeoff build targets. Go package lists exclude web/node_modules.
GO       ?= go
BIN      ?= bin/devtakeoff
VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
PKGS      = $(shell $(GO) list ./... | grep -v /node_modules/)
LDFLAGS   = -s -w -X main.version=$(VERSION)
# Cross-compiled release binaries (served by DEVTAKEOFF_RELEASE_DIR).
RELEASE_DIR ?= release
PLATFORMS   ?= linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64

.PHONY: all web build build-go release test run lint fmt

all: build

# Install frontend dependencies and build the dashboard into web/dist.
web:
	cd web && npm ci && npm run build

# Full build: dashboard + static Go binary (pure Go SQLite, no CGO).
build: web build-go

# Go binary only (embeds whatever is already in web/dist).
build-go:
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/devtakeoff

# Release binaries devtakeoff_<os>_<arch>[.exe] + SHA256SUMS in $(RELEASE_DIR)/.
# Embeds whatever is in web/dist (run `make web` first). Never touches $(BIN).
release:
	mkdir -p $(RELEASE_DIR)
	rm -f $(RELEASE_DIR)/devtakeoff_* $(RELEASE_DIR)/SHA256SUMS
	@set -e; for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; ext=; \
		if [ "$$os" = windows ]; then ext=.exe; fi; \
		echo "release: $$os/$$arch"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch $(GO) build -trimpath -ldflags "$(LDFLAGS)" \
			-o $(RELEASE_DIR)/devtakeoff_$${os}_$${arch}$$ext ./cmd/devtakeoff; \
	done
	cd $(RELEASE_DIR) && if command -v sha256sum >/dev/null 2>&1; then sha256sum devtakeoff_*; \
		else shasum -a 256 devtakeoff_*; fi > SHA256SUMS
	@cat $(RELEASE_DIR)/SHA256SUMS

test:
	$(GO) test -race $(PKGS)

run: build-go
	./$(BIN)

lint:
	$(GO) vet $(PKGS)
	@test -z "$$(gofmt -l cmd internal web/embed.go examples)" || (gofmt -l cmd internal web/embed.go examples; exit 1)

fmt:
	gofmt -w cmd internal web/embed.go examples
