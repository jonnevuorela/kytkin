GO ?= go
PNPM ?= pnpm
VERSION ?= dev
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: test test-go test-web vet fmt build build-go build-web build-desktop-ui build-decky mock

test: test-go test-web

test-go:
	cd protocol && $(GO) test ./...
	cd state && $(GO) test ./...
	cd wol && $(GO) test ./...
	cd master && $(GO) test ./...
	cd slave && $(GO) test ./...

test-web:
	$(PNPM) -r typecheck

vet:
	cd protocol && $(GO) vet ./...
	cd state && $(GO) vet ./...
	cd wol && $(GO) vet ./...
	cd master && $(GO) vet ./...
	cd slave && $(GO) vet ./...

fmt:
	cd protocol && $(GO) fmt ./...
	cd state && $(GO) fmt ./...
	cd wol && $(GO) fmt ./...
	cd master && $(GO) fmt ./...
	cd slave && $(GO) fmt ./...

build: build-go build-web build-decky

build-go:
	mkdir -p bin
	cd master && CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o ../bin/wolf-master .
	cd slave && CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o ../bin/wolf-slave .

build-web:
	$(PNPM) --filter @wolf-control/web build

build-desktop-ui:
	$(PNPM) --filter @wolf-control/desktop build:ui

build-decky:
	$(PNPM) --filter @wolf-control/decky build

mock: build-go
	WOLF_TOKEN=dev WOLF_IDLE_TIMEOUT=20s ./bin/wolf-master --mock
