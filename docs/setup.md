# Setup

[Back to the README](../README.md)

## Settings file

romance keeps its files in one data folder:

- Linux and macOS: `~/.local/share/romance`, or `romance` inside `$XDG_DATA_HOME` if you set it
- Windows: `%LocalAppData%\romance`

**Settings** shows where it is. In the desktop app, **Open folder** there opens it.

On first run it creates `config.toml` there. Restart romance after editing it.
You can also choose your ROM folder in romance: on the first page, or later in **Settings**. Type
its path, or use **Browse** to find it. That takes effect at once.

| Setting | What it does |
| --- | --- |
| `library` | Your ROM folder. On Windows, use single quotes: `'D:\ROMs'` |
| `listen` | The address romance listens on, normally `127.0.0.1:8080` |
| `allowed_hosts` | Extra names you use to reach romance, such as `["nas.local"]` |
| `esde_media` | Your `downloaded_media` folder, if it isn't in the usual place |
| `[folders]` | Folder names romance doesn't recognise, such as `"My Game Boy games" = "gb"` |

Keys for artwork sources are in this file too, but the Settings page is the easier place to
[add them](artwork.md#keys).

## Options

| Option | What it does |
| --- | --- |
| `-library ~/roms` | Use this ROM folder instead of the one in `config.toml`. You can't change it in Settings then |
| `-data ~/romance-data` | Keep romance's files somewhere else |
| `-listen 127.0.0.1:9000` | Use this address instead of the one in `config.toml` |
| `-server` | Only run the server: no window, tray icon, **Quit** button or log file |
| `-version` | Print the version, then exit |

## On a NAS or server

Download the Linux file from the [latest release](https://github.com/adthing/romance/releases/latest):
`linux-amd64` for Intel and AMD processors, `linux-arm64` for ARM. Unpack it, start `./romance`
with `-server`, then open its address in a browser.

**There is no login.** By default only the computer running romance can connect. To open it
to your network, set `listen` to `"0.0.0.0:8080"`. Anyone who can reach that address can then
use romance and see the names of folders on its computer, so don't open it to the internet. If you reach it by a name, add the name to
`allowed_hosts`.

Always use `-server` here, so that nobody else can quit romance.

If your card is in another computer than the one running romance, export to
[a zip file](export.md#download-a-zip).

## Desktop app

- Closing the window leaves romance running. Opening it again brings the window back.
- On Windows, romance has an icon beside the clock while it runs. Click it to open a window, or
  right-click it to quit. If you don't see it, look behind the **^** arrow. You can drag it out.
- On Windows, **Browse** opens the usual window for choosing a folder. Elsewhere, and from
  another computer, romance lists the folders on a page.
- **Quit** stops it, and asks first if an export is running. Any romance window
  still open then stops working.
- Your ROMs can be on a server: choose the shared folder. Your choices are kept on
  the computer running romance. Never let two copies use one data folder.
- The log is `romance.log` in the data folder. With `-server` it only goes to the terminal.
- The Mac and Windows apps are untested.

### Allow the app

The Windows app isn't signed, so Windows may block it the first time. If a blue window says
Windows protected your PC, choose **More info**, then **Run anyway**. Only do this for one you
downloaded from the [releases page](https://github.com/adthing/romance/releases).

To check a download, compare its SHA-256 with the one in `SHA256SUMS` on the same page.

## Delete data

romance keeps your choices and artwork when a ROM disappears, in case it comes back.
**Delete data** on the Settings page removes what you no longer want. It lists what would be
deleted and asks you to confirm.

- **Missing game data**: artwork, choices and history for games whose files are gone.
- **Cached files**: lists downloaded from LaunchBox and libretro. romance gets them again when
  it needs them.
- **All romance data**: everything, including `config.toml` with your keys, and your own
  frontends and themes. romance then starts again as if new. Files in the data folder that
  aren't romance's stay.

None of these touch your ROMs or your cards.
