# codesage — Makefile
# Targets: build, build-all, test, cover, bench, vet, fmt, tidy, docker, plugin, install, clean, demo

NAME     := codesage
VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS  := -s -w -X github.com/codesage/codesage/internal/version.Version=$(VERSION) \
            -X github.com/codesage/codesage/internal/version.Commit=$(shell git rev-parse --short HEAD 2>/dev/null || echo none)
GO       ?= go
BIN      := bin
DIST     := dist
PLATFORMS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64 freebsd/amd64

.PHONY: all build build-all test cover bench vet fmt tidy docker plugin install clean demo

all: vet test build

## build: native single binary
build:
	$(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN)/$(NAME)$(shell $(GO) env GOEXE) ./cmd/$(NAME)

## build-all: cross-compile Linux/macOS/Windows x86+ARM (+freebsd) into dist/
build-all:
	@mkdir -p $(DIST)
	@for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; exe=""; \
		[ "$$os" = "windows" ] && exe=".exe"; \
		echo "==> $$os/$$arch"; \
		GOOS=$$os GOARCH=$$arch CGO_ENABLED=0 $(GO) build -trimpath -ldflags '$(LDFLAGS)' \
			-o $(DIST)/$(NAME)-$$os-$$arch$$exe ./cmd/$(NAME) || exit 1; \
	done
	@ls -lh $(DIST)

## test: run all unit tests with race detector
test:
	$(GO) test -race -count=1 ./...

## cover: run tests and enforce >= 70% total coverage
cover:
	$(GO) test -count=1 -coverprofile=coverage.out ./...
	@total="$$($(GO) tool cover -func=coverage.out | awk '/^total:/{gsub(/%/,"",$$3); print $$3}')"; \
	echo "total coverage: $$total%"; \
	awk -v c="$$total" 'BEGIN { if (c < 70) { print "FAIL: coverage below 70%"; exit 1 } }'
	$(GO) tool cover -html=coverage.out -o coverage.html
	@echo "HTML report: coverage.html"

## bench: run benchmarks
bench:
	$(GO) test -bench=. -benchmem -run='^$$' ./internal/... | tee bench.txt

## vet: static analysis
vet:
	$(GO) vet ./...

## fmt: format source
fmt:
	gofmt -l -w cmd internal pkg

## tidy: clean module file
tidy:
	$(GO) mod tidy

## docker: build scratch image (< 20MB)
docker:
	docker build --build-arg VERSION=$(VERSION) -t codesage:latest .

docker-size: docker
	docker images codesage:latest --format "{{.Repository}}:{{.Tag}} {{.Size}}"

## plugin: build the example Go plugin (linux/darwin only)
plugin:
	mkdir -p plugins/example/bin
	cd plugins/example && $(GO) build -buildmode=plugin -o bin/example.so .

## install: install via go install
install:
	$(GO) install -ldflags '$(LDFLAGS)' ./cmd/$(NAME)

## demo: run a self-demo on this repository
demo: build
	./$(BIN)/$(NAME) index .
	./$(BIN)/$(NAME) stats --root .
	./$(BIN)/$(NAME) query --root . "graph" -n 8
	./$(BIN)/$(NAME) graph --root . "Graph.AddSymbol" --callers --depth 2

## clean: remove build artifacts
clean:
	rm -rf $(BIN) $(DIST) coverage.out coverage.html bench.txt