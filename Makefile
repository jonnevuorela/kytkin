GO ?= go
PNPM ?= pnpm
VERSION ?= dev
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: test test-go test-web vet fmt build build-go build-web build-desktop-ui build-decky mock

test: test-go test-web

test-go:
	cd protocol && $(GO) test ./...
	cd servicespec && $(GO) test ./...
	cd wol && $(GO) test ./...
	cd hub && $(GO) test ./...
	cd node && $(GO) test ./...

test-web:
	$(PNPM) -r typecheck

vet:
	cd protocol && $(GO) vet ./...
	cd servicespec && $(GO) vet ./...
	cd wol && $(GO) vet ./...
	cd hub && $(GO) vet ./...
	cd node && $(GO) vet ./...

fmt:
	cd protocol && $(GO) fmt ./...
	cd servicespec && $(GO) fmt ./...
	cd wol && $(GO) fmt ./...
	cd hub && $(GO) fmt ./...
	cd node && $(GO) fmt ./...

build: build-go build-web build-decky

build-go:
	mkdir -p bin
	cd hub && CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o ../bin/kytkin-hub .
	cd node && CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o ../bin/kytkin-node .

build-web:
	$(PNPM) --filter @kytkin/web build

build-desktop-ui:
	$(PNPM) --filter @kytkin/desktop build:ui

build-decky:
	$(PNPM) --filter @kytkin/decky build

mock: build-go
	KYTKIN_TOKEN=dev KYTKIN_CATALOG_DIR=$(PWD)/services ./bin/kytkin-hub --mock
