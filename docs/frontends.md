# Your own frontend

[Back to the README](../README.md)

If romance doesn't support your frontend, describe it: where its ROMs and artwork go, and what
it calls each console.

1. Open **Export**, then **Add a frontend**, and fill in the form. The page shows where some of
   your own games would end up.
2. Choose the frontend for a device.

## Share and import

Each frontend is a `.toml` file in the `frontends` folder inside the
[data folder](setup.md#settings-file).

- To share yours, use the download link on its page.
- To use someone else's, open **Add a frontend** and import it, or put the file in that folder.

You can edit the file by hand. Saving on the page rewrites it, without your comments. A file with
a mistake stops the export, and romance says what is wrong.

## Settings

| Setting | What it does |
| --- | --- |
| `name` | The name shown in romance. Required |
| `roms` | The folder holding the console folders. Leave it out if they are at the top of the card |
| `art` | Where each picture goes, without `.png`. Leave it out for no artwork |
| `art_format` | `png` (the default), or `original` to keep pictures as downloaded |
| `art_width` | Resize PNG pictures to this many pixels wide, up to 4000 |
| `manual` | Where each PDF manual goes, without `.pdf`. Leave it out for no manuals |
| `gone` | What to do when a file romance copied is gone from the card. `leave` (the default) doesn't copy it again, for frontends that rename or move games. `copy` does |
| `[systems]` | The folder for each console, by its ES-DE name. At least one is required, and games for consoles that aren't listed are skipped |

Paths start from the top of the card and use `/`, without one in front. ROM files always keep
their names and subfolders, because save files depend on them.

### Names in `art` and `manual`

| Write | To get |
| --- | --- |
| `{system}` | The console's folder |
| `{subfolder}` | The folder the game is in, inside the console's folder |
| `{name}` | The ROM's name, without its extension |
| `{file}` | The ROM's name, with its extension |
| `{launch}` | The name of the file that starts the game |

Use at least one of `{name}`, `{file}` or `{launch}`, or every game would share one picture.
`{name}` and `{launch}` differ only for a game in a folder: `{name}` is the folder, `{launch}` its
`.m3u` or `.cue`.

### Console names

The example below has most of them. romance also knows `sgb`, `msx`, `amstradcpc`, `c64`, `c128`,
`vic20`, `plus4`, `pet` and `doom`.

## Example: Cannoli

This one is for [Cannoli](https://cannoli.dev). It follows Cannoli's documentation but is
**untested** on a device. Save it as `cannoli.toml` and import it, and use the Cannoli Root as the
device's card folder.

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
