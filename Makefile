BINARY    := gamesvr_exporter
MODULE    := game_exporter
VERSION   ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
COMMIT    := $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")
BUILD_DATE := $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")

LDFLAGS := -s -w \
  -X main.version=$(VERSION) \
  -X main.commit=$(COMMIT) \
  -X main.buildDate=$(BUILD_DATE)

GO      := go
DIST    := dist
GOFLAGS := CGO_ENABLED=0

# Build targets: OS/ARCH pairs
TARGETS := \
  linux/amd64   \
  linux/arm64   \
  linux/arm     \
  linux/386     \
  windows/amd64 \
  windows/386   \
  darwin/amd64  \
  darwin/arm64

.PHONY: all build build-all release clean test fmt vet help

## Default: build for the current platform
all: build

## build: compile for the current OS/ARCH
build:
	@echo ">> Building $(BINARY) $(VERSION) for current platform..."
	$(GOFLAGS) $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY)$(shell go env GOEXE) .
	@echo ">> Done: $(BINARY)$(shell go env GOEXE)"

## build-all: cross-compile for all target platforms
build-all: $(DIST)
	@$(foreach TARGET,$(TARGETS), \
	  $(eval OS   := $(word 1,$(subst /, ,$(TARGET)))) \
	  $(eval ARCH := $(word 2,$(subst /, ,$(TARGET)))) \
	  $(eval EXT  := $(if $(filter windows,$(OS)),.exe,)) \
	  $(eval OUT  := $(DIST)/$(BINARY)-$(VERSION).$(OS)-$(ARCH)$(if $(filter arm,$(ARCH))v7,)$(EXT)) \
	  echo ">> Building $(OS)/$(ARCH)..."; \
	  GOOS=$(OS) GOARCH=$(ARCH) $(if $(filter arm,$(ARCH)),GOARM=7,) \
	    CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" \
	    -o $(OUT) . || exit 1; \
	)
	@echo ">> All binaries built in $(DIST)/"

## release: build all platforms, package archives, generate checksums
release: clean $(DIST) build-all
	@echo ">> Packaging archives..."
	@for f in $(DIST)/$(BINARY)-$(VERSION).linux-*   \
	           $(DIST)/$(BINARY)-$(VERSION).darwin-*; do \
	  [ -f "$$f" ] || continue; \
	  base=$$(basename $$f); \
	  dir=$(DIST)/$${base%.}; \
	  mkdir -p $$dir; \
	  cp $$f $$dir/$(BINARY); \
	  cp README.md $$dir/ 2>/dev/null || true; \
	  cp LICENSE  $$dir/ 2>/dev/null || true; \
	  tar -czf $(DIST)/$$base.tar.gz -C $(DIST) $$(basename $$dir); \
	  rm -rf $$dir $$f; \
	  echo "   created $$base.tar.gz"; \
	done
	@for f in $(DIST)/$(BINARY)-$(VERSION).windows-*.exe; do \
	  [ -f "$$f" ] || continue; \
	  base=$$(basename $${f%.exe}); \
	  dir=$(DIST)/$$base; \
	  mkdir -p $$dir; \
	  cp $$f $$dir/$(BINARY).exe; \
	  cp README.md $$dir/ 2>/dev/null || true; \
	  cp LICENSE  $$dir/ 2>/dev/null || true; \
	  zip -qj $(DIST)/$$base.zip $$dir/*; \
	  rm -rf $$dir $$f; \
	  echo "   created $$base.zip"; \
	done
	@echo ">> Generating checksums..."
	@cd $(DIST) && sha256sum * > sha256sums.txt
	@echo ">> Release assets in $(DIST)/:"
	@ls -lh $(DIST)/

## test: run unit tests
test:
	$(GO) test -v -race ./...

## fmt: format source code
fmt:
	$(GO) fmt ./...

## vet: run go vet
vet:
	$(GO) vet ./...

## clean: remove build artifacts
clean:
	rm -rf $(DIST) $(BINARY) $(BINARY).exe
	@echo ">> Cleaned."

$(DIST):
	mkdir -p $(DIST)

## help: show this help
help:
	@echo "Usage: make [target]"
	@echo ""
	@grep -E '^##' Makefile | sed 's/## /  /'
