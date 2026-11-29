SHELL := /bin/sh
VERSION ?= 0.1.0-dev
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
LDFLAGS := -X github.com/froeschke/serve/internal/version.Version=$(VERSION) -X github.com/froeschke/serve/internal/version.Commit=$(COMMIT)

.PHONY: build test check fmt vet install clean

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/serve ./cmd/serve

test:
	go test ./...

fmt:
	gofmt -w .

vet:
	go vet ./...

check: fmt vet test build

install:
	go install -ldflags "$(LDFLAGS)" ./cmd/serve

clean:
	rm -rf bin
