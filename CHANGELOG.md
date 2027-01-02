# Changelog: server

What's new in the Skrin server, the container image `ghcr.io/erca-labs/skrin`. The Mac app has [its own versions and changelog](macos/CHANGELOG.md).

## Unreleased

- Open browser pages update live as files, folders, shares, trash, conflicts, and devices change — from a paired Mac or another browser tab — with calm notices for remote changes.
- Paired Macs hear about new, shared, or removed folders right away instead of waiting up to a minute.
- **Admin → Server** is easier to read: everything is in one narrow column, disks show how full they are, and unfinished uploads and the last sync problem show only when there are any.
- Files that are still being copied from a device no longer show up as `.syncthing.….tmp` in a folder.

## 0.3.9 (2027-01-01)

- **Admin → Server** shows which version is running and whether there is a newer one, and the sidebar hints at it. Skrin asks GitHub once a day, and sends nothing about your server. Turn it off with `SKRIN_UPDATE_CHECKS=false`.
- The server and the Mac app now have separate version numbers and changelogs.
- Files that you delete in Finder on a synced Mac are in Trash, where you can restore them or delete them permanently. Before, they were only in Version history.
- Deleting from Trash permanently also deletes the file's earlier copies, and so does the cleanup after 30 days.
- Earlier copies of a file follow it when you rename or move it in Skrin.

## 0.3.8 (2027-01-01)

**Before you upgrade:** if you set `SKRIN_STATE_DIR` but not `DATABASE_URL`, Skrin stops at startup and says how to move the database. Nothing is lost. See "Data on a NAS" in the README.

- The database is kept in `SKRIN_STATE_DIR` when that is set.
- Uploading or restoring a file never replaces one that is already there.
- New accounts and folders never open a directory with old files in it, for example after an older database is restored.
- Share links and drop links stop working when the person who made them loses access to the folder.
- A Mac that was paired before can pair again.
- The launch screen shows while a page is slow to arrive, instead of a black screen.

## 0.3.7 (2026-12-31)

- The same as 0.3.6, built on other machines.

## 0.3.6 (2026-12-31)

- First public release.
