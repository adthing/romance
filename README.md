# romance

A small ROM manager for retro handhelds. It reads your ROM folder, helps you
choose artwork and details for each game, and exports the games you pick to
your devices' SD cards.

One program, no database, no Docker. Your ROM folder is only ever read.

## Run

You need Go 1.26.8 or newer.

    make
    ./romance -library ~/roms

Then open http://127.0.0.1:8080.

romance keeps its files in `~/.local/share/romance` (change it with `-data`).
On first run it creates `config.toml` there, where you can set the library
folder. Restart after editing it.

Add optional ScreenScraper, IGDB and SteamGridDB keys on the Settings page. They are
saved in `config.toml`, take effect at once, and are never shown again.

There is no login. By default only your own computer can connect; set `listen`
to open it to your network.

## Your ROM folder

Both layouts work, with or without a `Roms` folder on top:

- NextUI and MinUI: `Game Boy (GB)/`, artwork in `.media` or `.res`
- ES-DE: `gb/`, artwork in `downloaded_media`

Existing artwork is imported as your first choice. A folder with a `.cue` or
`.m3u` counts as one game.

For DOS, IBM PC, ScummVM, Wii U, PS3 and PS Vita, each game must be a single file,
such as a `.zip` or `.wua`. Folders of loose game files are skipped, and the scan
says which.

## Sources

| Source | Finds | Key |
| --- | --- | --- |
| Hasheous | Nothing itself: it recognises ROMs by content, so LaunchBox, IGDB and SteamGridDB look up the right game | No |
| libretro thumbnails | Covers, screenshots, title screens, logos | No |
| LaunchBox | The same, with regions, and descriptions | No |
| IGDB | Covers, screenshots, descriptions | Yes |
| ScreenScraper | Covers, screenshots, title screens, logos, descriptions | Yes |
| SteamGridDB | Covers and logos made by fans | Yes |

Hasheous is sent hashes of your ROMs, and ScreenScraper also their names and sizes. LaunchBox
downloads one list of about 110 MB on first use, then once a month if it changed.
SteamGridDB covers are only chosen for you if Hasheous recognised the game and
nothing else had a cover.

## Compare covers

Scraping never replaces a cover you already have. It adds choices to the game's
page and marks the game "New choices". To see every cover
side by side, open **Compare covers** above the game list. You can also pick one
region there, such as Japanese covers. Each
cover shows its size in pixels and its file size, as do the choices on a game's page.

## Export

1. Make a set, from single games, whole systems, or both.
2. Add a device: the folder where its card is mounted, and its frontend.
3. Set up the card once, preview, then export.

A set only decides which games go on a device. It isn't the same as a NextUI
collection, which is a playlist shown on the device; romance doesn't create those.

| Frontend | ROMs | Artwork |
| --- | --- | --- |
| NextUI | `Roms/Name (TAG)` | `.media/*.png` |
| MinUI | `Roms/Name (TAG)` | `.res/*.png`, 300 pixels wide |
| ES-DE | `ROMs/gb` | `ES-DE/downloaded_media`, `gamelist.xml` |
| Cocoon (untested) | same as ES-DE | same as ES-DE |

romance records what it writes in a `.romance` folder on the card. It only
removes files listed there that haven't changed since, and never overwrites a
file it didn't write. ES-DE's `gamelist.xml` is the exception: missing details
are filled in, and your own edits are kept. BIOS files and saves aren't exported.

## Themes

romance looks like a GameCube by default. PS1, PS2, Xbox and Wii styles also
come with it. Choose one in Settings.
To make your own, put `.css` files in the `themes` folder inside the data folder;
they appear in Settings too. A file called `ps1.css`, `ps2.css`, `xbox.css` or `wii.css`
replaces that built-in style.
A theme loads after the default styles.

- Variables on `:root`: `--bg`, `--surface`, `--text`, `--muted`, `--line`,
  `--accent`, `--accent-text`, `--warn-bg`, `--error-bg`, `--radius`, `--cover`
  (cover size), `--font`.
- More variables: `--shell` and `--shell-text` (top bar), `--edge` (outlines of
  buttons and fields), `--go` and `--go-text` (the main button), `--stop`
  (deleting), `--new` and `--new-text` (new choices).
- Classes: `.topbar`, `.brand`, `.nav`, `.main`, `.sidebar`, `.toolbar`, `.panel`,
  `.grid`, `.card`, `.cover`, `.card-title`, `.card-meta`, `.tag`, `.notice`,
  `.game-head`, `.picker`, `.option`, `.selected`, `.chip`, `.rows`.
- Buttons: `button`, `.button`, `.primary` (the main action), `.danger`.
- More classes: `.listbar` (the bar above the games, which needs a background
  because games scroll under it), `.cover-tags`, `.card-info`, `.tags`, `.badge`,
  `.tag-new`, `.notice-new`, `.notice-warn`, `.notice-error`, `.texts`,
  `.set-row` (a set or device).
- The space meter: `.blocks`, with `.used`, `.new` (about to be copied) and
  `.over` (doesn't fit) on its squares. Keep the three easy to tell apart.
- `<body>` has `.page-games`, `.page-game`, `.page-sets` and so on.

For a backdrop, style `body::before` as a fixed layer with `z-index: -1`. The
built-in styles in [`internal/web/themes`](internal/web/themes) are examples you
can copy.

## Development

    make run          # build and start; pass flags with ARGS="..."
    make reload       # rebuild and restart it, from another terminal
    make check        # formatting, vet and all tests
    make test-short   # skip the 25,000-game test
    make sdcard       # a fake NextUI card to export to
    make help         # everything else

To add a source, implement `Scraper` in `internal/scrape`. To add a frontend,
add a `Preset` in `internal/export/preset.go`. `CLAUDE.md` describes the code
layout and the rules every change must keep.
