# The release that make tag publishes. Change it, then run make tag.
TAG := v0.1.0

# Extra flags for `make run`, e.g. make run ARGS="-listen 127.0.0.1:9000"
# To try the window: make run ARGS="-server=false"
ARGS ?=
# Processor for the Mac app: arm64, or amd64 for Intel
MAC_ARCH ?= arm64
# What -version says. Releases get it from their tag: make package-linux VERSION=v0.1.0
VERSION ?= dev
V := $(VERSION:v%=%)
LDFLAGS := -X romance/internal/version.Version=$(V)
RELEASE := -trimpath -ldflags "-s -w $(LDFLAGS)"
# macOS only accepts numbers: 0.1.0-rc.1 becomes 0.1.0, and dev 0.0.0
MAC_VERSION := $(if $(filter dev,$(V)),0.0.0,$(firstword $(subst -, ,$(V))))
# Every package must include these.
LICENCES := LICENSE THIRD-PARTY.txt

.DEFAULT_GOAL := build
.PHONY: app-windows app-mac install-linux package-linux package-windows package-mac build run reload test test-short check fmt sdcard tag clean help

build: ## Build ./romance
	go build -ldflags "$(LDFLAGS)" -o romance .

run: build ## Build and start romance, without its window
	./romance -server -socket romance.sock $(ARGS)

reload: build ## Rebuild and restart the romance started by make run
	@./romance -socket romance.sock -reload

app-windows: ## Build dist/romance.exe, a desktop app
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags "-H windowsgui $(LDFLAGS)" -o dist/romance.exe .

app-mac: ## Build dist/romance.app (MAC_ARCH=amd64 for Intel)
	rm -rf dist/romance.app
	mkdir -p dist/romance.app/Contents/MacOS dist/romance.app/Contents/Resources
	cp $(LICENCES) dist/romance.app/Contents/Resources/
	CGO_ENABLED=0 GOOS=darwin GOARCH=$(MAC_ARCH) go build -ldflags "$(LDFLAGS)" -o dist/romance.app/Contents/MacOS/romance .
	install -m 755 packaging/launch-mac.sh dist/romance.app/Contents/MacOS/launch
	sed 's|@VERSION@|$(MAC_VERSION)|' packaging/Info.plist > dist/romance.app/Contents/Info.plist

install-linux: build ## Add romance to your applications menu
	packaging/install.sh romance internal/web/static/icon.svg packaging/romance.desktop

# The files on the releases page, in dist/release.
package-linux: ## Package romance for Linux (amd64 and arm64)
	mkdir -p dist/release
	set -e; for arch in amd64 arm64; do \
		dir=dist/package/linux-$$arch; rm -rf $$dir; mkdir -p $$dir/romance; \
		CGO_ENABLED=0 GOOS=linux GOARCH=$$arch go build $(RELEASE) -o $$dir/romance/romance .; \
		install -m 755 packaging/install.sh $$dir/romance/; \
		install -m 644 internal/web/static/icon.svg packaging/romance.desktop $(LICENCES) $$dir/romance/; \
		tar -C $$dir --owner=0 --group=0 -czf dist/release/romance-$(V)-linux-$$arch.tar.gz romance; \
	done

package-windows: ## Package romance for Windows (amd64 and arm64)
	mkdir -p dist/release
	set -e; for arch in amd64 arm64; do \
		dir=dist/package/windows-$$arch; rm -rf $$dir; mkdir -p $$dir; \
		CGO_ENABLED=0 GOOS=windows GOARCH=$$arch go build -trimpath -ldflags "-s -w -H windowsgui $(LDFLAGS)" -o $$dir/romance.exe .; \
		rm -f dist/release/romance-$(V)-windows-$$arch.zip; \
		zip -qj dist/release/romance-$(V)-windows-$$arch.zip $$dir/romance.exe $(LICENCES); \
	done

package-mac: app-mac ## Package romance for every Mac (needs a Mac)
	mkdir -p dist/release dist/package/mac
	set -e; for arch in amd64 arm64; do \
		CGO_ENABLED=0 GOOS=darwin GOARCH=$$arch go build $(RELEASE) -o dist/package/mac/romance-$$arch .; \
	done
	lipo -create -output dist/romance.app/Contents/MacOS/romance dist/package/mac/romance-amd64 dist/package/mac/romance-arm64
	codesign --force --sign - dist/romance.app/Contents/MacOS/romance
	codesign --force --sign - dist/romance.app
	rm -f dist/release/romance-$(V)-mac.zip
	ditto -c -k --sequesterRsrc --keepParent dist/romance.app dist/release/romance-$(V)-mac.zip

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

tag: ## Tag the latest commit as TAG (top of this file) and push it to publish a release
	@echo "$(TAG)" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$$' || { echo "TAG is $(TAG). Name it like v0.1.0 or v0.1.0-rc.1"; exit 1; }
	@git fetch -q --tags origin main
	@! git rev-parse -q --verify "refs/tags/$(TAG)" >/dev/null || { echo "$(TAG) already exists. Change TAG at the top of the Makefile"; exit 1; }
	@[ "$$(git rev-parse HEAD)" = "$$(git rev-parse origin/main)" ] || { echo "This commit isn't the latest on GitHub's main. Push or pull first"; exit 1; }
	@echo "Tagging as $(TAG): $$(git log -1 --format='%h %s')"
	@git tag "$(TAG)"
	@git push origin "refs/tags/$(TAG)" || { git tag -d "$(TAG)"; exit 1; }

clean: ## Remove the built program (keeps testdata/sdcard)
	rm -f romance

help: ## List these commands
	@awk -F ':.*## ' '/^[a-z-]+:.*## / {printf "  %-15s %s\n", $$1, $$2}' $(MAKEFILE_LIST)
