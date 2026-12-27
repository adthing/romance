# Your games

[Back to the README](../README.md)

## Your ROM folder

Both of these layouts work, with or without a `Roms` folder on top:

- **NextUI and MinUI**: `Game Boy (GB)/`, with artwork in `.media` or `.res`
- **ES-DE**: `gb/`, with artwork and manuals in `downloaded_media`

Artwork you already have is imported as your first choice. A folder with a `.cue` or `.m3u`
counts as one game.

For DOS, IBM PC, ScummVM, Wii U, PS3 and PS Vita, each game must be a single file, such as a
`.zip` or `.wua`. Folders of loose game files are skipped, and the scan says which.

If romance doesn't recognise a folder, add it to `[folders]` in
[`config.toml`](setup.md#settings-file).

## Issues

Each scan also looks for games that may not work. If it finds some, a link above the game list
opens the **Issues** page, which explains how to fix each type:

- **Won't work**: a `.cue` or `.m3u` that names a missing file, empty or wrong files, files that
  must be unpacked first (`.ecm`, `.ape`), and games in another console's folder.
- **May not work**: files smaller than the game says it is, names that differ in capitals, disc
  images without a `.cue`, names a memory card can't store, and disc folders not named after
  their game. The last one is only checked if a device uses NextUI or MinUI, or if you have no
  devices yet.
- **Worth a look**: games marked `[b]`, a bad copy, and identical files.

It also lists what the scan left out, such as folders it didn't recognise.

romance never changes your ROMs: fix the files yourself, then scan again. **Ignore** hides an
issue until the game's files change. You can still export games with issues; the preview
lists them.

Content is checked for NES, Game Boy, Game Boy Color, Game Boy Advance and Genesis games that
aren't zipped. This finds obvious damage, not every bad copy.

## Filters

**Filter**, above the game list, narrows it by genre, region, number of players and rating. The
region comes from the ROM's name, such as "(USA)". The rest comes from the details in use, so
games without them don't match.

**Make a set of these** turns the filter into a [set](export.md#sets).

## Versions of a game

Games on the same system are versions of each other if:

- their names only differ by tags, such as "(USA)" and "(Europe) (Rev 1)", or
- Hasheous recognised them as the same game, which also finds names that changed by region.

Discs of one game, hacks and arcade games are never treated as versions. A game's page lists its
other versions, and **Several versions** above the game list shows them all.

## Edit details

To write a game's title, description, genre and so on yourself, open the game and choose **Edit
details**. Your text is added as one more choice, so you can always go back. On an ES-DE card,
details you changed in ES-DE itself are kept.
