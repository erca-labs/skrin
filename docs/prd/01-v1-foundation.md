# PRD 01 — Skrin v1 Foundation

## Goal

Turn the Skrin scaffold into a usable, calm self-hosted family file box on LAN /
Tailscale with plain files on disk, Syncthing supervised invisibly underneath,
resumable browser/PWA uploads, share links, and a bundled Mac menu-bar agent.

## Decisions

Locked in via design review (see [spec.md](../spec.md)):

- **Engine:** Syncthing supervised locally inside the same container/image, isolated behind `internal/engine.SyncEngine`.
- **Accounts:** Owner setup + invite-only family members (email + password; passkeys deferred).
- **Folders:** Private **My files** per member + named **Shared folders** with **Viewer** / **Editor** roles.
- **Mobile:** Responsive PWA with `tus` resumable uploads first.
- **Safety:** Built-in Trash + `.stversions` history. Hide `.stversions`, `.stfolder`, `.stignore`, and `.sync-conflict-*` from normal browsing; surface them in **History & Trash** and **Conflicts**.
- **Media:** Grid/list toggle + inline image, PDF, and video previews (no Photos timeline in v1).
- **Sharing:** View/download links + upload-only drop links (optional password + expiry). Warn calmly when remote access isn't configured (LAN/Tailscale-only v1).
- **Mac:** Tiny bundled menu-bar app (Go + local Syncthing sidecar) downloaded from Skrin and paired via QR / magic link.

## Slices

### Slice 1 — First-run setup, family accounts & folder permissions
- `/setup` owner creation, email + password login/logout, encrypted sessions.
- Invite links for adding household members.
- `users`, `invites`, `folders`, `folder_members` migrations.
- Safe `internal/storage` helper with strict path-traversal, symlink-escape, and macOS NFD/NFC checks.

### Slice 2 — Plain-disk file browser, previews & Trash
- Grid/list file browser for **My files** and **Shared folders** (respecting Viewer/Editor).
- Folder creation, rename, move, download, and soft-delete to Trash + restore.
- Inline previews for images, PDFs, and video; hide Syncthing internal files and conflict copies.
- Async thumbnail & metadata index cache (`file_meta` + queue jobs).

### Slice 3 — Resumable uploads (`tus`) & mobile PWA
- Mount `tusd` as a Go `net/http` handler behind auth and Viewer/Editor checks.
- Drag-and-drop upload queue with progress, cancel, and resume across flaky phone Wi-Fi.
- PWA manifest, icons (`apple-touch-icon.png`, `icon-192.png`, `icon-512.png`), and mobile polish.

### Slice 4 — Share links & upload drop links
- View/download and upload-only drop links with optional password, expiry, and revocation.
- Clear LAN/Tailscale notice in the share sheet when public remote access is not enabled.

### Slice 5 — Supervised Syncthing engine, Conflicts & History
- Implement `internal/engine/syncthing.go` + process supervisor inside the hub binary/container.
- Expose **History & Trash** (reading `.stversions` cleanly) and **Conflicts** (plain-English keep-both / pick-one resolver).
- Live WebSocket status feed (`"In the box · 2m ago"`, `"MacBook sleeping"`, pending bytes).

### Slice 6 — Pairing flow & bundled Mac menu-bar app (`cmd/agent`)
- Short-lived pairing tokens / QR code + `/downloads` serving the signed/built Mac bundle.
- Go menu-bar app wrapping a local Syncthing binary: one-click pairing, folder picker, pause toggle, last 5 synced files, and conflict shortcut.
- `Dockerfile` bundling Skrin + Syncthing + `/data` volume for single-container deployment.

## Acceptance Criteria for v1

- Fresh container boots with zero external DB or extra Syncthing container.
- Family member accepts invite, gets private **My files**, and accesses shared folder according to Viewer/Editor role.
- Files uploaded from phone PWA resume after temporary disconnect and appear as normal files on disk.
- Raw Syncthing files never appear in normal browsing; deleted/overwritten files can be restored from **History & Trash**.
- Mac pairs without the user ever copying a device ID, folder hash, IP, or port.
- All brand/contrast rules from [brand.md](../brand.md) hold across light and dark modes.
