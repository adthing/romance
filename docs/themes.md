# Themes

[Back to the README](../README.md)

romance looks like a GameCube by default. PS1, PS2, Xbox and Wii styles also come with it. Choose
one in **Settings**.

## Make your own

1. Put a `.css` file in the `themes` folder inside the [data folder](setup.md#settings-file).
2. Choose it in **Settings**.

A theme loads after the default styles, so it only needs what you want to change. This is enough
to start:

```css
:root {
  --shell: #7a1f2b;
  --accent: #a32638;
  --radius: 4px;
}
```

The default colours follow the system's light or dark mode. To support both in your theme, use
`light-dark(#light, #dark)`.

The [built-in styles](../internal/web/themes) are examples you can copy. A file called `ps1.css`,
`ps2.css`, `xbox.css` or `wii.css` in your folder replaces that built-in style.

## Variables

Set these on `:root`.

| Variable | What it changes |
| --- | --- |
| `--bg`, `--surface` | The page, and panels on it |
| `--text`, `--muted` | Text, and less important text |
| `--line` | Lines between things |
| `--edge` | Outlines of buttons and fields |
| `--accent`, `--accent-text` | Links and what is selected, and text on that colour |
| `--shell`, `--shell-text` | The top bar |
| `--go`, `--go-text` | The main button, and what an export will add |
| `--stop` | Deleting, and what won't work or doesn't fit |
| `--new`, `--new-text` | New choices |
| `--warn-bg`, `--error-bg` | Backgrounds of warnings and errors |
| `--radius` | Rounded corners |
| `--cover` | Cover size |
| `--font` | Font |

## Classes

**Page**

- `<body>` has `.page-games`, `.page-game`, `.page-sets` and so on
- `.topbar`, `.brand`, `.nav`, `.quit` (the Quit button)
- `.main`, `.sidebar`, `.toolbar`, `.panel`

**Games**

- `.views`: the lists of games to switch between
- `.listbar`: the bar above the games. It needs a background, because games scroll under it
- `.filters`: the filters in use
- `.grid`, `.card`, `.cover`, `.cover-tags`, `.card-info`, `.card-title`, `.card-meta`

**One game**

- `.game-head`, `.texts`
- `.picker`, `.option`, `.selected`: choices of artwork and details
- `.versions`: a link to a game's versions
- `.edit`: the details form
- `.manual-list`: a game's manuals

**Sets, devices, frontends and issues**

- `.set-row`: a set, device, frontend, issue or folder
- `.part`: devices and frontends on the Export page
- `.how`: how a built-in frontend works
- `.folders`: a frontend's console folders
- `.manuals`: the choice to include manuals on a device
- `.issues`: a type of issue and its games
- `.issue`: what is wrong with one game
- `.issue-scan`

**Buttons, labels and messages**

- `button`, `.button`, `.primary` (the main action), `.danger`
- `.tag`, `.tags`, `.tag-new`, `.chip`, `.badge`
- `.notice`, `.notice-new`, `.notice-warn`, `.notice-error`
- `.rows`, `.fields` and `.rule` (short fields side by side)

**Space meter**

- `.blocks`, with `.used`, `.new` (about to be copied) and `.over` (doesn't fit) on its squares.
  Keep the three easy to tell apart.

## Backdrops

Style `body::before` as a fixed layer with `z-index: -1`.
