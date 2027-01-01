# Skrin brand

Use this page for any copy or visual decision. For layout, UX structure,
60-30-10 colour discipline, and feature checklists, see
[design-guidelines.md](design-guidelines.md).

## The idea

*Skrin* is Swedish for keepsake box: the small chest at home where you keep the
things that matter — family photos, passports, recipes, tax PDFs. It is personal
and calm, never corporate. Plain files live as normal folders on disk, synced
between your Mac, browser, and phone.

## Mark and wordmark

- **Mark**: a soft rounded keepsake box on a 24 px grid divided by a gently
  asymmetric curved seam. Source: [mark.svg](../resources/images/brand/mark.svg),
  drawn in `currentColor`.
- **Colour**: one blue, lit from above, from `--mark-from` to `--mark-to`. The
  light falls over the whole box, not over each half. The same two colours work in
  light and dark. Never colour the mark with a status colour.
- **Wordmark**: "skrin" in lowercase, Geist SemiBold, tight tracking (`-0.035em`),
  beside the mark (`resources/js/components/Wordmark.tsx`). In running text, page
  titles, and headings the name is "Skrin".
- **App icon**: the mark at just over half the width of a white tile. Source:
  [app-icon.svg](../resources/images/brand/app-icon.svg).
  `scripts/build-app-icon.mjs` draws the PNGs in `public/`, and
  `scripts/build-mac-icon.mjs` the Mac app's icon. In the app the same tile
  is `AppTile`, on sign in and the other pages outside the app itself.
- **Launch screen**: the mark alone, centred on `--card`, in light and dark.
  `scripts/build-splash.mjs` draws the iPhone images in `public/splash/`.
  `public/opening.html` continues it while a page is slow to arrive.

Run the scripts again after changing the mark or its colours. The landing page
(`site/`) has its own copies of the mark, the folder, and the files (`site/src/Mark.tsx`,
`site/src/Files.tsx`, `site/public/favicon.svg`), as it is built without the app. The
Mac app has its own in `macos/Sources/SkrinMenuBar/SkrinTheme.swift`, with the colours it
shares with the app. In the Mac's menu bar the mark has no colour, like every icon there.

## Colour

Tokens live in [resources/css/app.css](../resources/css/app.css) and use CSS
`light-dark()`. Components use semantic token names and never raw hex values or
`dark:` classes.

The neutrals are nearly grey, so that the folders, the file icons, and the one thing
that is chosen are what has colour.

| Name | Token | Light | Dark | Use |
| --- | --- | --- | --- | --- |
| Ground | `--background` | `#f3f4f6` | `#0a0b0d` | Behind everything |
| Sheet | `--card` | `#ffffff` | `#141619` | The page, dialogs, fields |
| Floating | `--popover` | `#ffffff` | `#1f2227` | Menus, the selection bar, the tab bar |
| Panel | `--panel` | `#fafbfc` | `#17191d` | The open file, beside the list in the same sheet |
| Text | `--foreground` | `#16181d` | `#eff1f4` | Primary ink |
| Muted text | `--muted-foreground` | `#5c626d` | `#9ba2ae` | Secondary labels, timestamps |
| Quiet fill | `--muted` | ink at 5% | white at 6.5% | Rows under the pointer, calm notices |
| Hairline | `--border` | ink at 9% | white at 8% | Lines between rows on a phone |
| Form outline | `--input` | `#7c838f` | `#6d7480` | Input outlines |
| Blue | `--primary` | `#185fd2` | `#7db1ff` | Links, the current tab, checked boxes |
| Selected | `--selected` | `#e9f1fe` | blue at 17% | Selected rows, and the row of the open file |
| Main action | `bg-action` | ink | white | The one main button of a page |
| Quiet button | `--control` | `#ffffff` | white at 9% | Every other button, the current sidebar item |
| Synced / Up | `--up` / `--up-text` | `#1b7348` | `#6bcf9c` | Synced state only |
| Error / Down | `--down` / `--down-text` | `#c92a2a` / `#b42318` | `#ff8a80` | Sync or upload failure only |
| Alert fill | `--alert` | `#b42318` | `#9b1c1c` | Full-width error banner (`#ffffff` text) |

- Every text/surface pair meets WCAG AA (≥ 4.5:1 in both schemes, also on the quiet
  fill). Input outlines meet ≥ 3:1.
- Green and red mean sync/health state and nothing else. Status is always shown
  with text or an icon, never by colour alone.
- An offline laptop is a hollow neutral outline, not red — a sleeping Mac is
  not a failure.

## Icons

- **Folders** (`FolderGlyph`) are blue and have the mark's curve across the front.
- **Files** (`FileGlyph`) are sheets of paper with a small drawing in one colour that
  says what kind of file it is (`--kind-*`). Files of an unknown kind are blank.
  Paper stays light in the dark.
- Lists use both through `EntryIcon`, which shows a picture's thumbnail instead.
- **Devices** (`DeviceIcon`) are a computer or a phone of the same paper. The screen is
  lit in the folders' blue while the device is connected or in use, and grey otherwise.
  The words beside it say so too.
- Everything else is Lucide at a stroke of 1.75, in the colour of the text beside it.

## Type

- **Geist** (`@fontsource-variable/geist`) for everything in the app and on the
  landing page: 400 for text, 500 for names, labels, and buttons, 600 for titles.
  Large titles have tight tracking (`-0.035em` to `-0.05em`).
- System monospace stack only for shell commands and pairing codes
  (`tabular-nums` for file sizes and counts).
- No external font CDNs are loaded.
- Page titles are 33 px on a phone and 26 px on wider screens. The rest is 13 to
  16 px, and weight and colour do the work instead of more sizes.
- Form fields use `text-field` (`1rem`) on phones so iOS does not zoom on focus.

## Shape and depth

Three layers: the ground, the sheet that lies on it, and what floats above both.

- Sheet and dialogs: **16 px** radius (`rounded-xl`, `rounded-sheet` on a phone).
- Menus, notices, and tiles: **12 px** (`rounded-lg`).
- Buttons, inputs, and rows: **9 px** (`rounded-md`).
- Status dots, the tab bar, and the round button beside it: `rounded-full`.
- Depth comes from four shadows and nothing else: `shadow-control` on quiet buttons,
  `shadow-action` on the main button, `shadow-sheet` on the page, and `shadow-float`
  on what floats. Each has its own half-pixel edge, so none of them needs a border.
- Only the main button, the mark, folders, and paper have a gradient, and it is always
  light from above within one colour. Text, cards, and backgrounds are flat.

## Voice

The product is written in English.

1. **Calm and reassuring.** Say when files were last safe: `"Synced · 2 min ago"`, not technical sync metrics.
2. **No IT jargon in user-facing copy.** Never expose device IDs, folder hashes, relay addresses, or WebDAV URLs in main flows.
3. **Plain button labels:** `"Upload"`, `"Connect a Mac"`, `"Create share link"`, `"Restore"`.
4. **Errors say what happened and what to do:** `"Could not upload Passport scan.pdf. Check your connection and try again."`
5. No exclamation marks, no `"Oops"`, no hype.
