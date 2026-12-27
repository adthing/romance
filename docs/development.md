# Development

[Back to the README](../README.md)

You need Go 1.26.8 or newer. There is no Node build.

    make run          # build and start the server only; pass flags with ARGS="..."
    make reload       # rebuild and restart it, from another terminal
    make check        # formatting, vet and all tests
    make test-short   # skip the 25,000-game test
    make sdcard       # a fake NextUI card to export to
    make help         # everything else

`make run` uses your real data folder. To try things safely, give it another one:

    make run ARGS="-data /tmp/romance-dev -library /path/to/roms"

[`CLAUDE.md`](../CLAUDE.md) describes the code layout, the design, and the rules every change must
keep.

## Add to romance

- **A source**: implement `Scraper` in `internal/scrape`.
- **A built-in frontend**: add a `Preset` in `internal/export/preset.go`. Try it first as
  [your own frontend](frontends.md), which needs no code.

## Build for another system

From Linux, without the app packaging:

    CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o romance-mac .
    CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o romance.exe .
