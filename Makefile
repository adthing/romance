# Extra flags for `make run`, e.g. make run ARGS="-listen 127.0.0.1:9000"
# To try the window: make run ARGS="-server=false"
ARGS ?=
# Processor for the Mac app: arm64, or amd64 for Intel
MAC_ARCH ?= arm64
APPS := $(HOME)/.local/share/applications
ICONS := $(HOME)/.local/share/icons/hicolor/scalable/apps

.DEFAULT_GOAL := build
.PHONY: app-windows app-mac install-linux build run reload test test-short check fmt sdcard clean help

build: ## Build ./romance
	go build -o romance .

run: build ## Build and start romance, without its window
	./romance -server -socket romance.sock $(ARGS)

reload: build ## Rebuild and restart the romance started by make run
	@./romance -socket romance.sock -reload

app-windows: ## Build dist/romance.exe, a desktop app
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags "-H windowsgui" -o dist/romance.exe .

app-mac: ## Build dist/romance.app (MAC_ARCH=amd64 for Intel)
	rm -rf dist/romance.app
	mkdir -p dist/romance.app/Contents/MacOS
	CGO_ENABLED=0 GOOS=darwin GOARCH=$(MAC_ARCH) go build -o dist/romance.app/Contents/MacOS/romance .
	install -m 755 packaging/launch-mac.sh dist/romance.app/Contents/MacOS/launch
	cp packaging/Info.plist dist/romance.app/Contents/Info.plist

install-linux: build ## Add romance to your applications menu
	install -D -m 755 romance "$(HOME)/.local/bin/romance"
	install -D -m 644 internal/web/static/icon.svg "$(ICONS)/romance.svg"
	mkdir -p "$(APPS)"
	sed 's|@BIN@|$(HOME)/.local/bin/romance|' packaging/romance.desktop > "$(APPS)/romance.desktop"

test: ## Run every test with the race detector
	go test -race ./...

test-short: ## Skip the 25,000-game test
	go test -short ./...

check: ## Check formatting, vet, then run every test
	@out=$$(gofmt -l .); [ -z "$$out" ] || { echo "Run make fmt. Unformatted files:"; echo "$$out"; exit 1; }
	go vet ./...
	$(MAKE) test

fmt: ## Format the code
	gofmt -w .

sdcard: ## Create a fake NextUI card in testdata/sdcard
	testdata/make-sdcard.sh

clean: ## Remove the built program (keeps testdata/sdcard)
	rm -f romance

help: ## List these commands
	@awk -F ':.*## ' '/^[a-z-]+:.*## / {printf "  %-12s %s\n", $$1, $$2}' $(MAKEFILE_LIST)
