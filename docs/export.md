# Export

[Back to the README](../README.md)

1. Make a set, from single games, whole systems, a filter, or a mix.
2. Add a device: the folder where its card is mounted, and its frontend. Connected removable
   drives are suggested.
3. Set up the card once, preview, then export.

## Sets

A set is a list of games and whole systems. You choose which sets go on each device. A set can
also:

- take **only games that match** a filter, such as Game Boy Advance role-playing games rated 80%
  or more. It follows your library: a game that starts or stops matching is added to or removed
  from the card at the next export, and the preview shows it first.
- take **one version of each game**, from the region you prefer if there is one. Otherwise it
  takes a worldwide version, then another region. Betas and bad dumps come last, and later
  revisions first. To use another version, add it to the set from its own page.

Games you add to a set yourself are always kept. Taking a game out of a set that uses one
version of each takes out all its versions.

A set isn't a NextUI collection, which is a playlist shown on the device. romance doesn't create
those.

## Frontends

| Frontend | ROMs | Artwork |
| --- | --- | --- |
| NextUI | `Roms/Name (TAG)` | `.media/*.png` |
| MinUI | `Roms/Name (TAG)` | `.res/*.png`, 300 pixels wide |
| ES-DE | `ROMs/gb` | `ES-DE/downloaded_media`, `gamelist.xml` |
| Cocoon (untested) | same as ES-DE | same as ES-DE |

For Cocoon, link the ES-DE folder in Cocoon's settings.

The **Export** page lists your devices, then every frontend. Open a frontend to see where your
own games would go, and its folder for each console. If yours isn't there,
[describe it](frontends.md).

## Manuals

To copy [manuals](artwork.md#manuals) too, tick **Include game manuals** on the device. The
choice appears for ES-DE, Cocoon and your own frontends that have a place for them. ES-DE keeps
them in `ES-DE/downloaded_media/gb/manuals`. Unticking it removes them from the card at the next
export.

## What changes on a card

- romance records what it writes in a `.romance` folder on the card.
- It only removes files listed there that haven't changed since.
- It never overwrites a file it didn't write.
- ES-DE's `gamelist.xml` is the exception: missing details are filled in, and your own edits are
  kept.
- BIOS files and saves aren't exported.

## Download a zip

If romance runs on another computer than the one your card is in, choose **Download a zip** for
the device instead of a card folder. The preview then has a **Download zip** button. Extract the
zip at the top of the card, so that its folders join the ones already there.

Since romance can't see that card:

- the zip always has every selected game, even those already on the card
- games you took out of your sets stay on the card until you delete them
- for ES-DE and Cocoon, extracting replaces each `gamelist.xml`, with any edits you made on the
  device. Skip those files to keep yours.

If a download fails partway, your browser says so and **Activity** says why. Start it again from
the preview.
