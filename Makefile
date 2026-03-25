GO ?= go
GOFMT ?= gofmt
GOCACHE ?= $(CURDIR)/.gocache
GOMODCACHE ?= $(CURDIR)/.gomodcache
NPM ?= npm
WEB_DIR ?= $(CURDIR)/web

.PHONY: fmt test build web-install web-test web-build

fmt:
	$(GOFMT) -w ./cmd ./internal

web-install:
	cd $(WEB_DIR) && $(NPM) install

web-test:
	cd $(WEB_DIR) && $(NPM) test

web-build:
	cd $(WEB_DIR) && $(NPM) run build

test: web-test
	GOCACHE=$(GOCACHE) GOMODCACHE=$(GOMODCACHE) $(GO) test ./...

build: web-build
	GOCACHE=$(GOCACHE) GOMODCACHE=$(GOMODCACHE) $(GO) build ./...
