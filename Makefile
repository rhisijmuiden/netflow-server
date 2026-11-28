VERSION ?= $(shell cat VERSION)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
DATE    ?= $(shell date -u +%Y-%m-%d)
LDFLAGS := -s -w \
	-X github.com/rhisijmuiden/netflow-server/internal/version.Version=$(VERSION) \
	-X github.com/rhisijmuiden/netflow-server/internal/version.Commit=$(COMMIT) \
	-X github.com/rhisijmuiden/netflow-server/internal/version.Date=$(DATE)

.PHONY: all web build test deb clean

all: deb

web:
	cd web && npm ci && npm run build

build: web
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/netflow-server ./cmd/netflow-server

test:
	go vet ./...
	go test ./...
	cd web && npm run typecheck

deb: build
	VERSION=$(VERSION) scripts/build-deb.sh dist/netflow-server

clean:
	rm -rf dist internal/web/dist/assets
