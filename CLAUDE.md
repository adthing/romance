# Working on romance

romance is a single-user ROM manager: one Go binary with a server-rendered web
UI. `README.md` introduces it to users, and `docs` has the details.

## Commands

- `make check` before you finish: formatting, vet and all tests with `-race`.
- `make test-short` while working. One package: `go test ./internal/export`.
- `make run ARGS="-data /tmp/romance-dev -library /path/to/roms"` to try it.
  Always pass `-data`; the default folder holds the user's real choices and keys.
  It runs with `-server`; add `-server=false` to try the window and Quit button.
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
  Scraping may fill an empty choice but never replace one. The one exception is
  Delete data on the Settings page, which the user previews and confirms.
- **Never expose credentials** in saved files, pages, logs or errors.
  ScreenScraper puts them in its image links, so `stripKeys` runs before saving. The Settings page
  says only whether a key is saved, never its value.
- There is no login. Keep the Host and cross-origin checks in `internal/web`,
  and the localhost default.
- No database, Docker or Node build. Ask before adding a dependency.

## Layout

- `main.go`: flags, startup, shutdown
- `app.go`, `app_unix.go`, `app_windows.go`: the desktop app: its window, a second
  launch, error dialogs. `pick_windows.go`: Windows' own folder window. `tray_windows.go`: the icon beside
  the clock, drawn from `icon.svg` into `packaging/romance.ico`. `packaging` also holds what the Mac and Linux apps need
- `reload.go`: the socket behind `make reload`
- `.github/workflows`: `ci.yml` tests and packages; `release.yml` runs it for a `v*` tag, then
  publishes. How to release is in `docs/development.md`
- `THIRD-PARTY.txt`: notices that packages must include. Update it when a dependency changes
- `internal/version`: the version, set by the Makefile
- `internal/systems`: consoles, folder names and scraper IDs
- `internal/config`: `config.toml`
- `internal/romname`: what ROM names say: regions, revisions, discs, and which are versions of one game
- `internal/store`: data types, JSON files, in-memory index, what a set contains (`rule.go`, `versions.go`)
- `internal/library`: scanning, multi-disc games, renames, importing existing art, finding
  issues (`check.go`)
- `internal/artwork`: checking and saving images and PDF manuals, converting images
- `internal/scrape`: `Scraper` interface, sources, name matching, batches
- `internal/export`: presets, users' own frontends (`layout.go`), planning (`plan.go`), copying (`apply.go`), zip downloads (`zip.go`), card
  identity and manifest (`card.go`)
- `internal/cleanup`: what Delete data on the Settings page would delete
- `internal/jobs`: background work and progress
- `internal/web`: handlers, templates, CSS

## Words

- **Set**: romance's list of games and whole systems, assigned to devices to
  choose what is exported.
- **Versions**: the same game from another region, revision or dump.
- **Collection**: NextUI's own feature, a playlist shown on the device
  (https://nextui.loveretro.games/customizing/custom-categories/). romance
  doesn't write these. Never use this word for a set.

## Design

The look borrows from the GameCube: an indigo shell, square tiles and memory
card blocks. Follow these rules when you add or change a page.

- **Colours mean something**, as on the controller. Use the variables in
  `app.css`, never a new colour:
  - `--go`, green like A: the page's one main action (`.primary`), and what an
    export will add. At most one `.primary` per page.
  - `--stop`, red like B: deleting, failing, or not fitting.
  - `--new`, yellow like the C stick: something new to look at. `--warn-bg` is for
    warnings. Something optional that isn't set up is not a warning.
  - `--accent`, indigo: links, and what is selected or in use.
  - Everything else is neutral.
- **The block meter is the one showpiece.** Use it only for space on a card, with
  real numbers and the same numbers in text beside it. Keep other pages quiet.
- **Content first.** What people came for goes above forms and settings. Fold
  "add" forms once there is something to list, and open them after an error.
- **Lists of things are rows** (`.set-row`): name and facts on the left, the next
  step on the right. The whole row opens the item.
- **Controls sit where they act** and never cover the content. Changing state
  shouldn't move what is below. Put choices with notes on one line each, in columns.
- **Titles** show the name, with tags such as "(USA)" muted. Use short system names
  on cards (`short`), full ones elsewhere.
- **Say which one.** Mark the new, wrong or missing item itself, not only the page.
- **Errors** keep what was typed, name the problem and say how to fix it.
- No gradients, decorative shadows, all-caps labels, looping animation, downloaded
  fonts, or Nintendo logos and artwork. The built-in console themes may use
  gradients, shadows and capitals to look the part; the rest still applies to them.
- Text needs a contrast of 4.5:1, and outlines of controls (`--edge`) 3:1.
- The built-in themes (`internal/web/themes`) override these variables, so check
  them too when you add a variable or change what a colour marks.
- Before you finish, look at the page in light, dark and at phone width (450px),
  with long names, nothing to show, an error, and without JavaScript.

## Easy to get wrong

- Values from the store are shared: don't modify them. Use `UpdateGame` and
  similar. Their callback runs with the store locked, so calling the store from
  inside it deadlocks.
- FAT ignores letter case, rounds times to 2 seconds and has no time zones. Use
  `card.resolve`, `key` and `sameTime` instead of comparing directly.
- Card access goes through `os.Root`, so paths can't escape the card.
- An export applies only if its plan still has the token the user approved.
  Anything that affects the result must be part of that token.
- Two games wrongly treated as versions means one is left off the card. Keep
  `romname.Key` strict: discs, hacks and arcade games are never versions.
- An unreadable or unmounted library must not look like deleted games.
- A missing or broken frontend file (`Preset.Problem`) must stop an export, never
  look like an empty one, and never make a device form fall back to another choice.
- A new file or folder in the data folder must be added to `owned` in
  `internal/cleanup`, or "All romance data" leaves it behind.
- `ErrStop` ends a source for the rest of a batch: use it for quotas and bad
  keys, not for one failed game.

- Raise `checkVersion` when `contentIssues` changes, or games already checked keep their
  old result. A check must not warn about good games: homebrew and unlicensed ones often
  have odd headers.

## Conventions

- Tests use temporary folders and fake HTTP servers, never the network or a real
  library. Export tests compare the whole card tree.
- Forms are plain POST and redirect; pages must work without JavaScript.
- Keep `README.md` short and for end users: what romance does, installing, first steps.
  Details go in the matching page in `docs`. Credit anything new we rely on in
  `docs/resources.md`, and thank it in the README.
- When you change what users see or a setting, update its page in `docs` in the same
  commit. For the UI or the built-in CSS (`app.css` or a theme) that includes
  `docs/themes.md`: theme authors rely on it for variables and class names.
- Class names and CSS variables listed in `docs/themes.md` are used by people's themes.
  Don't rename them casually.
- Interface text is plain and short, and says what to do next.
- Cocoon stays marked `Untested` until someone tries it on a device.
- Cannoli is only an example in `docs/frontends.md`, the same as
  `internal/export/testdata/cannoli.toml`. Once it has been tried on a device, build
  it in as a ready-made frontend. Check there: a disc folder that already has an
  `.m3u`, the artwork name it wants for one, and artwork for ROMs in subfolders.
