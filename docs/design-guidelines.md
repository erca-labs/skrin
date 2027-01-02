# Skrin Design & UX Guidelines

Use this document alongside [brand.md](brand.md) whenever designing or building a new screen, flow, or component. It captures the product direction, UX principles, layout rules, and quality checks that keep Skrin simple and useful.

## Product positioning

> "It's like the selfhosted Google Drive. Just what you need. Super simple without all the bloat."

Every design decision is measured against that sentence. If a control, card, badge, or page doesn't serve finding, storing, syncing, or sharing files safely, leave it out.

## Core principles

Grounded in Apple's Human Interface Guidelines, the 60-30-10 colour rule, and the *Never just design pretty little apps* critique:

1. **Purpose** — Do one job well: calm personal and family file storage and sync. Resist feature creep (no workspace suite, chat, promos, or fake metrics).
2. **Usability over showcase aesthetics** — Never copy Dribbble-style mockups that hide controls, lower text contrast, rely on mystery icons, or push real content below the fold. Ask: *who is this for, how will they actually use it, and is every action obvious without guessing?*
3. **Agency** — Keep people in control. Show clear status (sync, upload, search, errors), keep actions reversible (Trash, Version history, clear conflict choices), and confirm permanent deletions.
4. **Responsibility** — Be honest about privacy and reachability. Clearly distinguish `Private` vs. `Shared`, explain when share links work only on LAN/Tailscale, and show expiry/password state plainly.
5. **Familiarity** — Follow established file-browser conventions people already know (Finder, Google Drive, iCloud Drive): clickable breadcrumbs, clear list/grid views, plain labels (`Folders`, `Upload`, `Share link`, `Restore`).
6. **Flexibility** — Design genuinely for both desktop and ~390 px phones. Never shrink a tall desktop layout until files fall off the mobile screen.

## What we take from best-in-class apps

| Reference | Lesson applied to Skrin |
| --- | --- |
| **iCloud Drive** | Extreme restraint, generous space, obvious recovery (`Trash`), near-zero learning curve. |
| **Google Drive** | Fast, obvious search and one clear primary action — without the cross-product clutter. |
| **Dropbox** | Snappy file management, clear personal vs. shared separation, clean context menus. |
| **Proton Drive** | Quiet trust and sharing cues (small lock/link icons), plain-English share/expiry dialogs. |
| **ownCloud Infinite Scale (oCIS)** | Top-level **Spaces / Volumes** keep permissions sane; speed itself is UX. |
| **Nextcloud** | Cautionary tale: cramming mail, chat, boards, and plugins into one bar creates cognitive overload. |
| **Notion** | Open canvas (~70–80% content), fixed narrow left sidebar (~224–240 px), collapsible groups, bottom-anchored account/settings, secondary row actions revealed quietly on demand. |

## Colour discipline (60-30-10)

Tokens live in [resources/css/app.css](../resources/css/app.css) using CSS `light-dark()`. Never use raw hex values or `dark:` classes in components.

- **60% dominant neutral** — The ground and the sheet that the page lies on (`--background`, `--card`), nearly grey in both schemes.
- **30% secondary support** — Quiet buttons, hover fills, hairlines, secondary metadata (`--control`, `--muted`, `--border`, `--muted-foreground`).
- **10% accent** — Blue `--primary` for links, the current tab, and what is selected, and the blue folders. **The main button is ink, not blue** (`Button`'s default variant), and there is one on a screen (e.g. `Upload`, `New folder`, form submit). Secondary buttons and passive metadata stay neutral.
- **Status colours** — Green (`--up`) and red (`--down` / `--alert`) mean sync or failure state only, always paired with words or an icon. An offline laptop is a hollow neutral dot, not red.
- **Contrast** — Every text/surface pair meets WCAG AA (≥ 4.5:1, also on `--muted`). Input borders meet ≥ 3:1 against cards. High-contrast button variants on solid alert fills must use `text-alert` (never `text-foreground`, which flips light in dark mode).

## Typography & personal assets

- **One font:** `Geist Variable` for everything. Do **not** add decorative serif/display defaults or monospace body copy. System monospace is used only for literal shell commands and pairing codes; numeric sizes/counts use `tabular-nums`.
- **Hand-made asset slot:** The owner does not have a hand-made drawing/photo yet. Leave a clearly marked placeholder slot only where intended — **never** generate AI illustrations, SVG doodles, stamps, or fake notebook textures.

## Layout & structure

### App shell
- **Desktop (`md:`+):** Narrow left sidebar straight on the ground: wordmark, `Folders` with every folder the person can open, then `Shares`, `Trash`, `Devices`, and at the bottom `Admin` (owner only), `Account`, user name and `Sign out`. A long list of folders scrolls between the rest. Everything about the whole server goes under `Admin`, as a tab or a section there, and everything about the signed-in person under `Account`; neither gets more entries in the sidebar. When there is a newer Skrin, `Admin` says *Update* at its right edge, and on a phone the menu's button has a blue dot. The page lies beside it as a raised, rounded sheet with generous padding.
- **Phone (~390 px):** Compact sticky top bar (wordmark, and a menu with `Admin`, `Account` and `Sign out`; a page inside a section, such as a folder, has `PhoneBar` there instead, with the way back and the page's own `···` menu), the page edge to edge, and a floating tab bar with 4 items above the home indicator. The page's main action is the round button beside the tab bar: wrap it in `PhoneAction`, and give the same button at the top of the page `max-md:hidden`. While files are selected, the selection bar takes the place of both.

### File lists & actions
- **Quiet rows:** Rows have no lines on desktop, and a rounded fill under the pointer (`TableRow interactive`) or when selected. On a phone a hairline tells them apart. The fill reaches 12 px outside the text, so that icons and names line up with the page title. **No boxes inside boxes:** the page is already a sheet, so separate sections inside it with headings and space instead of bordered cards. Empty lists use the flat `EmptyState`.
- **The open file:** A click on a file opens `FilePanel` at the right end of the sheet, beside the list, from 1024 px. Below that it's `FileSheet` over the list. Both have the file's kind and size, *Preview* when there is one, *Download*, *Share*, a `···` menu with the rest, and the file's versions. A double click previews the file straight away. Restoring a version never replaces the file: it saves a copy next to it, and says what the copy is called.
- **File icons:** Use `EntryIcon` for anything that is a file or a folder, without a box around it. See [brand.md](brand.md#icons).
- **Row labels:** `RowLabel` is the start of every row: the icon, the name, and a line of facts below it. Facts have space between them, never dots. On a wide screen a fact that all rows have gets a column of its own instead, and between 768 and 1024 px, where columns leave no room for names, the least important ones go back below the name.
- **One action in words:** When a list is there for one thing (*Copy link* in Shares, *Restore* in Trash, *Sign out* of a session), it's a blue text button (`variant="link"`) at the end of the row, not a white one: a column of those outweighs the names. On a phone it's in the `···` menu where the row has one. `RestoreActions` does this for what can be brought back.
- **Progressive disclosure on rows:** Avoid stacking 4–5 unlabelled icon buttons on every row. Use a single **`···` menu with plain text labels** (*Preview*, *Download*, *Rename*, *Move*, *Share link*, *Move to Trash*), while keeping row click obvious (open folder / open file). On a wide screen it shows on the row under the pointer. In a folder on a phone, rows have no menu: a file's actions are in its sheet, and a directory's are in the `···` menu at the top once it's open.
- **The open folder's own menu:** `FolderMenu`, the `···` beside the search, has *Select*, *Share link*, the view, the order where there are no headings to click, and what can be done with the open directory itself. New actions go there, not in the row of buttons.
- **Selecting:** `Select` in either menu, Ctrl/Cmd or Shift with a click, Ctrl/Cmd with A, or a long press. Checkboxes show only then, so that names line up with the title the rest of the time.
- **Keep files above the fold:** Primary actions (`Upload`, `New folder`, `Share link`, `People`) must stay compact enough — especially on ~390 px phones — that users immediately see their files without scrolling past tall promotional tiles.
- **List vs. Grid:** List view for scanning names, dates, and sizes; Grid view for visual media and photos. Remember the user's choice.
- **Breadcrumbs:** Interactive path trail above the title of a directory inside a folder; every level is clickable. The folder itself has none, since the sidebar shows where it is, and a phone has the way back in `PhoneBar`.

### Settings and status
- `SettingsSection` is a row with a topic and what it's set to now, and opens in place. `StatusGroup` and `StatusRow` show facts about the server the same way: the name with more about it below, and how it is at the right edge. `DiskRow` adds a bar for how full a disk is. None has lines on desktop, and `SettingsSection` and `StatusRow` have the lists' hairlines on a phone. *Server* is `max-w-2xl` wide, so that the right edge stays close to the names. A fact with nothing to tell, such as no unfinished uploads, is left out.
- Two pages that belong together, such as *Server* and *People*, switch with the same control as list and grid (`AdminHeader`).
- `PasswordInput` has the button that shows the password inside the field, so that all fields in a form are equally wide.

### Signed out
- Signing in, setup, invites and errors use `PlainLayout`, on the ground with the app tile. What a share link opens uses `PublicLayout`: the same sheet as in the app, edge to edge on a phone.

### Mobile rules (~390 px)
- Touch targets for buttons, row menus, and bottom nav must be at least ~40–44 px.
- Form fields use `text-field` (`1rem`) so iOS Safari never zooms on focus.
- Buttons and fields are `--control-height` tall: 40 px, and 34 px for a mouse on a wide screen. Don't set their heights one by one.
- Keep list items compact (icon, truncated name with the date below it, and the size at the right edge) instead of wrapping actions onto tall extra lines. Hairlines start at the name, not at the icon.
- Check balanced grids: never leave a lone orphan action card/tile sitting next to an empty slot.

## States & copy

- **Every list/table needs an empty state** explaining what belongs there and what the next click is (including `Folders` and shared folders in `ShareView`).
- **Every async action needs a visible loading state** (e.g. searching indicator in folder search, clear busy state on passkey/form buttons).
- **Plain error copy:** Say what happened and what to do next. Never show bare `"Error 404"` or generic `"Error"` / `"Submit"` labels.
- **Plain product wording:** Prefer straightforward file-storage terms (*folder*, *file*, *server*, *upload*, *sync*) over playful metaphors or IT jargon (no device IDs, folder hashes, relay addresses, or WebDAV URLs in main flows). No jokes, no exclamation marks, no hype.

## Anti-patterns (avoid)

- Adding menus, widgets, upgrade nags, fake avatars, or storage meters that aren't backed by real features.
- Overusing blue on secondary icons, badges, and passive chrome (breaks 60-30-10).
- Shadows, gradients, or borders beyond the ones in [brand.md](brand.md#shape-and-depth).
- Stacking unlabelled mystery icons down every row.
- Heavy rounded grey pill badges around plain text metadata (`editor`, `viewer`, `View`).
- Swapping in generic AI defaults (cream paper backgrounds, serif headline clichés, terminal-mono UI paragraphs, purple-blue gradients, emoji as icons, hand-drawn code doodles, or AI-generated imagery).
- Hiding or breaking core functionality differently between desktop and phone.

## Feature & PR design checklist

Before shipping any new page or UI change:

- [ ] Uses only semantic tokens from `resources/css/app.css` (no raw hex, no `dark:`).
- [ ] Follows 60-30-10: only **one** main button per screen.
- [ ] Every icon-only control has an `aria-label`, and row/secondary actions use labelled menus rather than clusters of mystery icons.
- [ ] No fake chrome, bloat, placeholder metrics, or unrequested metaphors.
- [ ] Empty, loading, and error states are handled in plain English.
- [ ] Verified in both **light and dark** colour schemes (including contrast on buttons inside alerts/banners).
- [ ] Checked at **desktop width** and **phone width (~390 px)**: files remain visible near the top, no orphan grid slots, no cramped wrapped rows, no accidental desktop-only/mobile-only gaps.
- [ ] New shared components are added to `/design`.

## References

- [Never just design pretty little apps (Prototypr)](https://blog.prototypr.io/never-just-design-pretty-little-apps-55580b0d83b2)
- [How the 60-30-10 rule saved the day (UX Collective)](https://uxdesign.cc/how-the-60-30-10-rule-saved-the-day-934e1ee3fdd8?gi=ab30f65bf8f0)
- [Apple Human Interface Guidelines — Design Principles](https://developer.apple.com/design/human-interface-guidelines/design-principles)
