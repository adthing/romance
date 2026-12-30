# romance

romance is a small ROM manager for retro handhelds. It reads your ROM folder, helps you
choose artwork and details for each game, and exports the games you pick to your devices'
SD cards.

![The Games page, showing covers for every console](screenshot.png)

It is one program, with no database and no Docker. Your ROMs are only ever read, never
changed.

## What it does

- **Finds artwork, descriptions and manuals** from five sources, two of them without a key
- **Keeps every choice**, so you can compare covers side by side and go back to an earlier one
- **Points out games that may not work**, such as damaged or missing files
- **Groups versions of a game**, so you can export only the one from your region
- **Exports a different set of games to each device**, and shows what will change first
- **Leaves your own files on the card alone**, including saves
- **Can look like** a GameCube, PS1, PS2, Xbox or Wii, or use your own CSS

It exports to **NextUI**, **MinUI**, **ES-DE** and **Cocoon** (not tried on a device yet).
For anything else, you can [describe your own frontend](docs/frontends.md).

## Install

Download the [latest release](https://github.com/adthing/romance/releases/latest) for your
computer:

- **Windows**: `windows-amd64.zip`, or `windows-arm64.zip` for an ARM processor. Unzip it and
  open `romance.exe`.
- **Linux**: `linux-amd64.tar.gz`, or `linux-arm64.tar.gz` for an ARM processor. Unpack it and
  run `./install.sh` to add romance to your applications menu, or just run `./romance`.
- **Mac**: there is no download, but you can [build the app](docs/development.md#on-a-mac)
  yourself.

The Windows app isn't signed, so the first time you may have to
[allow it](docs/setup.md#allow-the-app). The Windows and Mac apps haven't been tried on a real
computer yet.

romance opens in its own window if you have Chrome, Chromium, Edge or Brave, and otherwise in
a tab of your default browser. On first run, choose your ROM folder: type its
path, or use **Browse** to find it.

To run it on a NAS or another computer, see [Setup](docs/setup.md#on-a-nas-or-server). To
compile it yourself, see [Development](docs/development.md#build-the-app).

## First steps

1. Choose your ROM folder, and romance scans it. **Scan library** looks for changes later. NextUI, MinUI and ES-DE folder names all work, and
   artwork you already have is kept.
2. **Scrape** looks for artwork and details. Add keys in **Settings** to use more sources.
3. In **Sets**, choose the games you want on a device.
4. In **Export**, add your device: its card and its frontend.
5. Set up the card, preview the changes, then export.

## Learn more

- [Setup](docs/setup.md): settings, running on a server, the desktop app, deleting data
- [Your games](docs/library.md): folders, issues, filters, versions, editing details
- [Artwork and manuals](docs/artwork.md): sources, keys, what is sent to them
- [Export](docs/export.md): sets, devices, zip downloads, what changes on a card
- [Your own frontend](docs/frontends.md): the `.toml` file, with a Cannoli example
- [Themes](docs/themes.md): CSS variables and classes
- [Development](docs/development.md): build, test and add to romance

## Thanks

romance builds on the work of others. Thank you to:

- [RomM](https://github.com/rommapp/romm), the main inspiration. If you want a full server
  with several users and games you can play in the browser, use it.
- [minui-artwork-scraper-pak](https://github.com/josegonzalez/minui-artwork-scraper-pak), for
  showing how to find artwork for handhelds
- [NextUI](https://nextui.loveretro.games), [MinUI](https://github.com/shauninman/MinUI),
  [ES-DE](https://es-de.org), [Cocoon](https://github.com/KansoMirai/CocoonFE) and
  [Cannoli](https://cannoli.dev), the frontends that make these devices a joy to use
- [Hasheous](https://hasheous.org),
  [libretro thumbnails](https://github.com/libretro-thumbnails/libretro-thumbnails),
  [LaunchBox Games Database](https://gamesdb.launchbox-app.com), [IGDB](https://www.igdb.com),
  [ScreenScraper](https://www.screenscraper.fr) and [SteamGridDB](https://www.steamgriddb.com),
  and everyone who adds artwork and details to them

[Resources](docs/resources.md) lists what each one was used for. romance isn't affiliated
with any of them.

## Licence

romance is free software under the [GNU Affero General Public License v3](LICENSE). It
includes the work of others, listed in [THIRD-PARTY.txt](THIRD-PARTY.txt).
