# Working on romance

romance is a single-user ROM manager: one Go binary with a server-rendered web
UI. `README.md` covers what it does; `init.md` holds the original goals.

## Commands

- `make check` before you finish: formatting, vet and all tests with `-race`.
- `make test-short` while working. One package: `go test ./internal/export`.
- `make run ARGS="-data /tmp/romance-dev -library /path/to/roms"` to try it.
  Always pass `-data`; the default folder holds the user's real choices and keys.
- `make reload` after a change, if the user has `make run` going: it rebuilds and
  restarts that server with the same flags. It interrupts running jobs, so don't
  use it during an export. Startup errors show in the user's terminal.
- `make sdcard` creates a fake NextUI card in `testdata/sdcard` to export to.

## Rules that must hold

- **Never write to the ROM library.** Open its files read-only.
- **On a card, only change or delete files listed in the manifest that are
  unchanged since romance wrote them.** Anything else is a conflict to report.
  `gamelist.xml` is the one exception: it is merged, keeping the user's edits.
- **Never rename an exported ROM file.** Save files are matched by its name.
- **Never delete candidates or history.** Users can return to any past choice.
  Scraping may fill an empty choice but never replace one.
- **Never expose credentials** in saved files, pages, logs or errors.
  ScreenScraper puts them in its image links, so `stripKeys` runs before saving. The Settings page
  says only whether a key is saved, never its value.
- There is no login. Keep the Host and cross-origin checks in `internal/web`,
  and the localhost default.
- No database, Docker or Node build. Ask before adding a dependency.

## Layout

- `main.go`: flags, startup, shutdown
- `reload.go`: the socket behind `make reload`
- `internal/systems`: consoles, folder names and scraper IDs
- `internal/config`: `config.toml`
- `internal/store`: data types, JSON files, in-memory index
- `internal/library`: scanning, multi-disc games, renames, importing existing art
- `internal/artwork`: checking, saving and converting images
- `internal/scrape`: `Scraper` interface, sources, name matching, batches
- `internal/export`: presets, planning (`plan.go`), copying (`apply.go`), card
  identity and manifest (`card.go`)
- `internal/jobs`: background work and progress
- `internal/web`: handlers, templates, CSS

## Words

- **Set**: romance's list of games and whole systems, assigned to devices to
  choose what is exported.
- **Collection**: NextUI's own feature, a playlist shown on the device
  (https://nextui.loveretro.games/customizing/custom-categories/). romance
  doesn't write these. Never use this word for a set.

## Easy to get wrong

- Values from the store are shared: don't modify them. Use `UpdateGame` and
  similar. Their callback runs with the store locked, so calling the store from
  inside it deadlocks.
- FAT ignores letter case, rounds times to 2 seconds and has no time zones. Use
  `card.resolve`, `key` and `sameTime` instead of comparing directly.
- Card access goes through `os.Root`, so paths can't escape the card.
- An export applies only if its plan still has the token the user approved.
  Anything that affects the result must be part of that token.
- An unreadable or unmounted library must not look like deleted games.
- `ErrStop` ends a source for the rest of a batch: use it for quotas and bad
  keys, not for one failed game.

## Conventions

- Tests use temporary folders and fake HTTP servers, never the network or a real
  library. Export tests compare the whole card tree.
- Forms are plain POST and redirect; pages must work without JavaScript.
- Class names and CSS variables listed in the README are used by people's themes.
  Don't rename them casually.
- Interface text is plain and short, and says what to do next.
- Cocoon stays marked `Untested` until someone tries it on a device.
