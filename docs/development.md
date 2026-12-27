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

## Build the app

    make                 # ./romance
    make install-linux   # adds romance to your applications menu
    make app-mac         # dist/romance.app (MAC_ARCH=amd64 for an Intel Mac)
    make app-windows     # dist/romance.exe

All of these work from Linux. To make the files on the releases page, in `dist/release`:

    make package-linux package-windows VERSION=v0.1.0
    make package-mac VERSION=v0.1.0   # needs a Mac

## Publish a release

GitHub Actions tests every push to `main` and every pull request on Linux, macOS and Windows,
and builds the packages. You can download them from the run for 7 days.

To publish, push a tag. Its name is the version:

    git tag v0.1.0
    git push origin v0.1.0

The same tests run again, then the packages go on the releases page. If anything fails,
nothing is published. A tag such as `v0.2.0-rc.1` makes a prerelease, which the latest-release
link ignores.
