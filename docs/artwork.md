# Artwork and manuals

[Back to the README](../README.md)

## Sources

| Source | Finds | Key |
| --- | --- | --- |
| Hasheous | Nothing itself: it recognises ROMs by content, so LaunchBox, IGDB and SteamGridDB look up the right game | No |
| libretro thumbnails | Covers, screenshots, title screens, logos | No |
| LaunchBox | The same, with regions, and descriptions | No |
| IGDB | Covers, screenshots, descriptions | Yes |
| ScreenScraper | Covers, screenshots, title screens, logos, descriptions, manuals | Yes |
| SteamGridDB | Covers and logos made by fans | Yes |

- LaunchBox downloads one list of about 110 MB on first use, then once a month if it changed.
- SteamGridDB covers are only chosen for you if Hasheous recognised the game and nothing else
  had a cover.

**What is sent:** Hasheous gets hashes of your ROMs. ScreenScraper gets hashes, names and sizes.
IGDB and SteamGridDB get the game's title, or its ID if Hasheous recognised it.

## Keys

Add keys on the **Settings** page. They take effect at once, are saved in `config.toml`, and are
never shown again.

- **IGDB**: create an application in the [Twitch console](https://dev.twitch.tv/console)
- **SteamGridDB**: copy the key from your
  [preferences](https://www.steamgriddb.com/profile/preferences/api)
- **ScreenScraper**: see [screenscraper.fr](https://www.screenscraper.fr)

## Choose covers

Scraping never replaces a cover you already have. It adds choices to the game's page and marks
the game "New choices".

- **Compare covers**, above the game list, shows every cover side by side. You can pick one
  region, such as Japanese covers. Each cover shows its size in pixels and its file size.
- If you are happy with what was chosen, open **New choices** above the game list and press
  **Keep current choices**. This clears the mark for every game listed, so filter first to do
  one system at a time. Games where a cover or details were found but none was chosen stay
  marked.

## Manuals

ScreenScraper has PDF manuals for many games. A search lists them on the game's page without
downloading them: **Read** opens one, and **Use this** chooses it for export. You can also add
your own PDF there, up to 100 MB.

To get many at once, tick **Also download manuals** when you scrape several games. They are large
and count towards your ScreenScraper quota. As with covers, one is chosen for you only if romance
is sure of it, and never over a choice you made.

PDFs in the `manuals` folders of ES-DE's `downloaded_media` are copied in when you scan.

To put manuals on a card, see [Export](export.md#manuals).
