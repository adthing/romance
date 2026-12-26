# Extra flags for `make run`, e.g. make run ARGS="-listen 127.0.0.1:9000"
ARGS ?=

.DEFAULT_GOAL := build
.PHONY: build run reload test test-short check fmt sdcard clean help

build: ## Build ./romance
	go build -o romance .

run: build ## Build and start romance
	./romance -socket romance.sock $(ARGS)

reload: build ## Rebuild and restart the romance started by make run
	@./romance -socket romance.sock -reload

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
