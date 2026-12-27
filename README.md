# romance

A small ROM manager for retro handhelds. It reads your ROM folder, helps you
choose artwork and details for each game, and exports the games you pick to
your devices' SD cards.

One program, no database, no Docker. Your ROM folder is only ever read.

## Run

You need Go 1.26.8 or newer.

    make
    ./romance -library ~/roms

romance opens in its own window. To run only the server, for example on a NAS, add
`-server` and open http://127.0.0.1:8080 yourself.

It runs on Linux, macOS and Windows. The macOS and Windows versions haven't been
tried on a real computer yet. To build one from Linux:

    CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o romance-mac .
    CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o romance.exe .

romance keeps its files in `~/.local/share/romance`, or `%LocalAppData%\romance` on
Windows (change it with `-data`).
On first run it creates `config.toml` there, where you can set the library
folder. Restart after editing it. On Windows, put paths in single quotes, such as
`'D:\ROMs'`.

Add optional ScreenScraper, IGDB and SteamGridDB keys on the Settings page. They are
saved in `config.toml`, take effect at once, and are never shown again.

There is no login. By default only your own computer can connect; set `listen`
to open it to your network, and use `-server` so that nobody else can quit it.

### As a desktop app

To start romance without a terminal, build the app for the computer your SD cards
plug into:

    make install-linux   # adds romance to your applications menu
    make app-mac         # dist/romance.app (MAC_ARCH=amd64 for an Intel Mac)
    make app-windows     # dist/romance.exe

The Mac and Windows apps are untested, and aren't signed: the first time, the system
may ask you to allow them.

- The window needs Chrome, Chromium, Edge or Brave. Without one, romance opens in a
  tab of your default browser.
- Closing the window leaves romance running. Opening it again brings the window back.
  **Quit** stops it, and asks first if an export is running.
- Your ROMs can be on a server: set `library` to the shared folder. Your choices are
  kept on the computer running romance. Never let two copies use one data folder.
- The log is `romance.log` in the data folder. With `-server` it only goes to the terminal.

### Deleting data

romance keeps your choices and artwork when a ROM disappears, in case it comes back.
**Delete data** on the Settings page removes what you no longer want. Each action
first lists what it would delete, and asks you to confirm:

- **Missing game data**: the artwork, choices and history romance kept for games whose
  files are already gone.
- **Cached files**: the lists downloaded from LaunchBox and libretro. romance gets them
  again when it needs them.
- **All romance data**: everything, including `config.toml` with your keys, and your own
  frontends and themes. romance then starts again as if new. Files in the data folder
  that aren't romance's stay.

None of these touch your ROMs or your cards.

## Your ROM folder

Both layouts work, with or without a `Roms` folder on top:

- NextUI and MinUI: `Game Boy (GB)/`, artwork in `.media` or `.res`
- ES-DE: `gb/`, artwork in `downloaded_media`

Existing artwork is imported as your first choice. A folder with a `.cue` or
`.m3u` counts as one game.

For DOS, IBM PC, ScummVM, Wii U, PS3 and PS Vita, each game must be a single file,
such as a `.zip` or `.wua`. Folders of loose game files are skipped, and the scan
says which.

## Issues

Each scan also looks for games that may not work. When it finds some, there is a link
above the game list to the **Issues** page, which explains each type and how to fix it:

- **Won't work**: a `.cue` or `.m3u` that names a missing file, empty or wrong files,
  files that must be unpacked first (`.ecm`, `.ape`), and games in another console's folder.
- **May not work**: files smaller than the game says it is, names that differ in capitals,
  disc images without a `.cue`, names a memory card can't store, and disc folders not named
  after their game. The last one is only checked if a device uses NextUI or MinUI, or you
  have no devices yet.
- **Worth a look**: games marked `[b]`, a bad copy, and identical files.

It also lists what the scan left out, such as folders it didn't recognise. romance never
changes your ROMs: fix the files yourself, then scan again. **Ignore** hides an issue until
the game's files change. An export's preview lists the selected games with issues, but you
can still export them.

Content is checked for NES, Game Boy, Game Boy Color, Game Boy Advance and Genesis games
that aren't zipped. This finds obvious damage, not every bad copy.

## Sources

| Source | Finds | Key |
| --- | --- | --- |
| Hasheous | Nothing itself: it recognises ROMs by content, so LaunchBox, IGDB and SteamGridDB look up the right game | No |
| libretro thumbnails | Covers, screenshots, title screens, logos | No |
| LaunchBox | The same, with regions, and descriptions | No |
| IGDB | Covers, screenshots, descriptions | Yes |
| ScreenScraper | Covers, screenshots, title screens, logos, descriptions, manuals | Yes |
| SteamGridDB | Covers and logos made by fans | Yes |

Hasheous is sent hashes of your ROMs, and ScreenScraper also their names and sizes. LaunchBox
downloads one list of about 110 MB on first use, then once a month if it changed.
SteamGridDB covers are only chosen for you if Hasheous recognised the game and
nothing else had a cover.

### Manuals

ScreenScraper has PDF manuals for many games. A search lists them on the game's page
without downloading them: **Read** opens one, and **Use this** chooses it for export.
You can also add your own PDF there, up to 100 MB.

To get many at once, tick **Also download manuals** when you find artwork for several games. They
are large and count towards your ScreenScraper quota. As with covers, one is chosen for you
only if romance is sure of it, and never over a choice you made.

PDFs in the `manuals` folders of ES-DE's `downloaded_media` are copied in when you scan
your library, like the artwork there.

## Edit details

To write a game's title, description, genre and so on yourself, open the game and choose
**Edit details**. Your text is added as one more choice, so you can go back to any
other. On an ES-DE card, details you changed in ES-DE itself are still kept.

## Filter games

**Filter**, above the game list, narrows it by genre, region, number of players and
rating. The region comes from the ROM's name, such as "(USA)"; the rest comes from the
details in use, so games without them don't match. **Make a set of these** turns the
filter into a set.

## Versions of a game

Games on the same system are versions of each other if their names only differ by tags,
such as "(USA)" and "(Europe) (Rev 1)", or if Hasheous recognised them as the same
game, which also finds names that changed by region. Discs of one game, hacks and arcade
games are never treated as versions. A game's page lists its other versions, and
**Several versions** above the game list shows them all.

## Compare covers

Scraping never replaces a cover you already have. It adds choices to the game's
page and marks the game "New choices". If you are happy with what was chosen, open
**New choices** above the game list and press **Keep current choices**: it clears the mark
for every game listed, so filter first to do one system at a time. Games where a cover or
details were found but none was chosen stay marked.

To see every cover
side by side, open **Compare covers** above the game list. You can also pick one
region there, such as Japanese covers. Each
cover shows its size in pixels and its file size, as do the choices on a game's page.

## Export

1. Make a set, from single games, whole systems, a filter, or a mix.
2. Add a device: the folder where its card is mounted, and its frontend. Removable
   drives that are connected are suggested.
3. Set up the card once, preview, then export.

If romance runs on another computer than the one your card is in, choose **Download a zip**
for the device instead of a card folder. The preview then has a **Download zip** button.
Extract the zip at the top of the card, so that its folders join the ones already there. Since
romance can't see that card:

- the zip always has every selected game, even those already on the card
- games you took out of your sets stay on the card until you delete them
- for ES-DE and Cocoon, extracting replaces each `gamelist.xml`, with any edits you made on
  the device. Skip those files to keep yours.

If a download fails partway, your browser says so and **Activity** says why. Start it again
from the preview.

A set can also:

- take **only games that match** a filter, such as Game Boy Advance role-playing games
  rated 80% or more. It follows your library: a game that starts or stops matching is
  added to or removed from the card at the next export, and the preview shows it first.
- take **one version of each game**, from the region you prefer if there is one. Otherwise
  it takes a worldwide version, then another region. Betas and bad dumps come last, and
  later revisions first. To use another version, add it to the set from its own page.

Games you add to a set yourself are always kept. Taking a game out of a set that uses
one version of each takes out all its versions.

A set only decides which games go on a device. It isn't the same as a NextUI
collection, which is a playlist shown on the device; romance doesn't create those.

| Frontend | ROMs | Artwork |
| --- | --- | --- |
| NextUI | `Roms/Name (TAG)` | `.media/*.png` |
| MinUI | `Roms/Name (TAG)` | `.res/*.png`, 300 pixels wide |
| ES-DE | `ROMs/gb` | `ES-DE/downloaded_media`, `gamelist.xml` |
| Cocoon (untested) | same as ES-DE | same as ES-DE |

To copy manuals too, tick **Include game manuals** on the device. The choice appears for
ES-DE, Cocoon and your own frontends that have a place for them. ES-DE keeps them in
`ES-DE/downloaded_media/gb/manuals`. Unticking it removes them from the card at the next export.

The **Export** page lists your devices, then every frontend. Open a frontend to see
where your own games would go, and its folder for each console.

romance records what it writes in a `.romance` folder on the card. It only
removes files listed there that haven't changed since, and never overwrites a
file it didn't write. ES-DE's `gamelist.xml` is the exception: missing details
are filled in, and your own edits are kept. BIOS files and saves aren't exported.

### Your own frontend

If yours isn't in the table, open **Export**, then **Add a frontend**. You say
where its ROMs and artwork go and what it calls each console. The page shows where
some of your own games would end up. Then choose it for a device.

Each one is a `.toml` file in the `frontends` folder inside the data folder. To share
it, use the download link on its page. To use one someone shared, open **Add a frontend**
and import it, or put it in that folder yourself. Saving on the page rewrites the file, without your comments.

- `roms`: the folder holding the console folders. ROM files always keep their
  names and subfolders, because save files depend on them.
- `art`: where each picture goes, without `.png`. It can use `{system}` (the console's
  folder), `{subfolder}`, `{name}` (the ROM's name), `{file}` (with its extension)
  and `{launch}` (the name of the file that starts the game). `{name}` and `{launch}` differ only for
  a game in a folder: `{name}` is the folder, `{launch}` its `.m3u` or `.cue`.
  Leave it out for no artwork.
- `art_format`: `png`, or `original` to keep pictures as downloaded.
- `art_width`: resize PNG pictures to this many pixels wide.
- `manual`: where each PDF manual goes, without `.pdf`, written like `art`. Leave it out for
  no manuals.
- `gone`: what to do when a file romance copied is gone from the card. `leave` doesn't
  copy it again, for frontends that rename or move games. `copy` does.
- `[systems]`: the folder for each console, by its ES-DE name. Games for consoles
  that aren't listed are skipped.

This one is for [Cannoli](https://cannoli.dev). It follows Cannoli's documentation but is
**untested** on a device. Save it as `cannoli.toml` and import it, and use the Cannoli Root as the
device's card folder:

```toml
name = "Cannoli"
roms = "Roms"
art = "Art/{system}/{name}"
art_format = "png"
manual = "Guides/{system}/{launch}/Manual"
gone = "leave"

[systems]
nes = "NES"
fds = "FDS"
gb = "GB"
gbc = "GBC"
snes = "SNES"
virtualboy = "VIRTUALBOY"
n64 = "N64"
gba = "GBA"
pokemini = "POKEMINI"
nds = "NDS"
n3ds = "3DS"
gc = "GC"
wii = "WII"
wiiu = "WIIU"
switch = "NSW"
sg-1000 = "SG1000"
mastersystem = "SMS"
genesis = "MD"
segacd = "SEGACD"
gamegear = "GG"
sega32x = "32X"
saturn = "SATURN"
dreamcast = "DC"
psx = "PS"
psp = "PSP"
ps2 = "PS2"
ps3 = "PS3"
psvita = "PSVITA"
atari2600 = "ATARI2600"
atari5200 = "ATARI5200"
atari7800 = "ATARI7800"
atarijaguar = "JAGUAR"
atarilynx = "LYNX"
pcengine = "PCE"
supergrafx = "SUPERGRAFX"
pcfx = "PCFX"
ngp = "NGP"
ngpc = "NGPC"
neogeo = "NEOGEO"
wonderswan = "WS"
wonderswancolor = "WSC"
arcade = "FBN"
intellivision = "INTELLIVISION"
colecovision = "COLECOVISION"
vectrex = "VECTREX"
pico8 = "PICO8"
amiga = "AMIGA"
dos = "DOS"
pc = "PC"
scummvm = "SCUMMVM"
```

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
  (deleting, and what won't work), `--new` and `--new-text` (new choices).
- Classes: `.topbar`, `.brand`, `.nav`, `.main`, `.sidebar`, `.toolbar`, `.panel`,
  `.grid`, `.card`, `.cover`, `.card-title`, `.card-meta`, `.tag`, `.notice`,
  `.game-head`, `.picker`, `.option`, `.selected`, `.chip`, `.rows`.
- Buttons: `button`, `.button`, `.primary` (the main action), `.danger`.
- More classes: `.views` (the lists of games to switch between), `.listbar` (the bar above the games, which needs a background
  because games scroll under it), `.cover-tags`, `.card-info`, `.tags`, `.badge`,
  `.tag-new`, `.notice-new`, `.notice-warn`, `.notice-error`, `.texts`,
  `.filters` (the filters in use above the games), `.versions` (a link to a game's versions),
  `.edit` (the details form), `.fields` and `.rule` (short fields side by side),
  `.issues` (a type of issue and its games), `.issue` (what is wrong with one game), `.issue-scan`,
  `.quit` (the Quit button in the top bar), `.set-row` (a set, device, frontend or issue), `.folders` (a frontend's console folders),
  `.part` (devices and frontends on the Export page), `.how` (how a built-in frontend works),
  `.manual-list` (a game's manuals), `.manuals` (the choice to include them on a device).
- The space meter: `.blocks`, with `.used`, `.new` (about to be copied) and
  `.over` (doesn't fit) on its squares. Keep the three easy to tell apart.
- `<body>` has `.page-games`, `.page-game`, `.page-sets` and so on.

For a backdrop, style `body::before` as a fixed layer with `z-index: -1`. The
built-in styles in [`internal/web/themes`](internal/web/themes) are examples you
can copy.

## Development

    make run          # build and start the server only; pass flags with ARGS="..."
    make reload       # rebuild and restart it, from another terminal
    make check        # formatting, vet and all tests
    make test-short   # skip the 25,000-game test
    make sdcard       # a fake NextUI card to export to
    make help         # everything else

To add a source, implement `Scraper` in `internal/scrape`. To build in a frontend,
add a `Preset` in `internal/export/preset.go`. `CLAUDE.md` describes the code
layout and the rules every change must keep.
