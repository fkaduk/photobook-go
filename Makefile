APP_NAME ?= photobook-go
BINARY ?= build/$(APP_NAME)

.PHONY: all build ci clean check e2e-install e2e-install-ci fmt fmt-check mod-check mod-tidy run stop test test-e2e test-e2e-ui vet vendor-htmx dep-versions dep-upgrade
.NOTPARALLEL: check ci

all: build

build:
	mkdir -p $$(dirname $(BINARY))
	go build -trimpath -o $(BINARY) ./cmd/web

run: stop
	@{ until curl --silent --fail http://localhost:4000/ >/dev/null; do sleep 0.1; done; xdg-open http://localhost:4000 >/dev/null 2>&1; } &
	find cmd internal ui -type f | entr -r -d -n sh -c '$(MAKE) --no-print-directory build && exec ./$(BINARY)'

stop:
	pkill -f "[b]uild/$(APP_NAME)" || true
	pkill -f "[g]o run ./cmd/web" || true

clean:
	rm -rf build

check: fmt-check mod-check test vet

ci: check test-e2e

fmt:
	gofmt -s -w cmd internal ui
	go tool gotmplfmt -w ui/html
	npm run format:js
	sqruff --parsing-errors fix internal/db/schema.sql

fmt-check:
	@out=$$(gofmt -s -l cmd internal ui); if [ -n "$$out" ]; then echo "gofmt: these files need formatting:"; printf '%s\n' "$$out"; exit 1; fi
	@out=$$(go tool gotmplfmt -l ui/html); if [ -n "$$out" ]; then echo "gotmplfmt: these files need formatting:"; printf '%s\n' "$$out"; exit 1; fi
	npm run format:js:check
	sqruff --parsing-errors lint internal/db/schema.sql
	node --check playwright.config.js
	node --check tests/e2e/setup.spec.js
	node --check tests/e2e/import.spec.js
	node --check tests/e2e/assign.spec.js
	node --check tests/e2e/layout.spec.js
	node --check tests/e2e/cover.spec.js
	node --check tests/e2e/edit.spec.js
	node --check ui/static/js/import.js
	node --check ui/static/js/edit.js
	node --check ui/static/js/assign.js
	node --check ui/static/js/layout.js
	node --check ui/static/js/cover.js

mod-check:
	go mod tidy -diff

test:
	CGO_ENABLED=1 go test -race ./...

e2e-install:
	npm ci
	npm exec -- playwright install chromium

e2e-install-ci:
	npm ci
	npm exec -- playwright install --with-deps chromium

test-e2e: build
	rm -f build/e2e.db build/e2e.db-shm build/e2e.db-wal
	rm -rf build/e2e-setup build/e2e-import
	npm run test:e2e

test-e2e-ui: build
	rm -f build/e2e.db build/e2e.db-shm build/e2e.db-wal
	rm -rf build/e2e-setup build/e2e-import
	npm run test:e2e:ui

vet:
	go vet ./...

dep-versions:
	go list -m -u all

dep-upgrade:
	go get -u ./...

mod-tidy:
	go mod tidy

vendor-htmx:
	npm ci
	npm run vendor:htmx
