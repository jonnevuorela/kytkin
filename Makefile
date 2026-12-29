GO ?= go
PNPM ?= pnpm
VERSION ?= dev
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: test test-go test-web vet fmt build build-go build-web build-desktop-ui build-decky mock check-go check-node check-pnpm web-deps

check-go:
	@command -v "$(GO)" >/dev/null 2>&1 || { echo "error: go is not installed (needed for Go builds/tests)" >&2; exit 1; }
check-node:
	@command -v node >/dev/null 2>&1 || { echo "error: node is not installed (needed for web UI builds)" >&2; exit 1; }
check-pnpm:
	@command -v "$(PNPM)" >/dev/null 2>&1 || { echo "error: pnpm is not installed. Install pnpm, or run 'make build-go' and provide a prebuilt web panel via --web-dir." >&2; exit 1; }
web-deps: check-node check-pnpm
	$(PNPM) install --frozen-lockfile

test: test-go test-web

test-go: check-go
	cd protocol && $(GO) test ./...
	cd servicespec && $(GO) test ./...
	cd wol && $(GO) test ./...
	cd hub && $(GO) test ./...
	cd node && $(GO) test ./...

test-web: web-deps
	$(PNPM) -r typecheck

vet: check-go
	cd protocol && $(GO) vet ./...
	cd servicespec && $(GO) vet ./...
	cd wol && $(GO) vet ./...
	cd hub && $(GO) vet ./...
	cd node && $(GO) vet ./...

fmt: check-go
	cd protocol && $(GO) fmt ./...
	cd servicespec && $(GO) fmt ./...
	cd wol && $(GO) fmt ./...
	cd hub && $(GO) fmt ./...
	cd node && $(GO) fmt ./...

build: check-go check-node check-pnpm build-go build-web build-decky

build-go: check-go
	mkdir -p bin
	cd hub && CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o ../bin/kytkin-hub .
	cd node && CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o ../bin/kytkin-node .

build-web: web-deps
	$(PNPM) --filter @kytkin/web build

build-desktop-ui: web-deps
	$(PNPM) --filter @kytkin/desktop build:ui

build-decky: web-deps
	$(PNPM) --filter @kytkin/decky build

mock: build-go
	KYTKIN_TOKEN=dev KYTKIN_CATALOG_DIR=$(PWD)/services ./bin/kytkin-hub --mock
