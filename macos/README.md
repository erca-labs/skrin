# Skrin for macOS (Menu Bar App)

A lightweight native SwiftUI `MenuBarExtra` app (macOS 13+) that bundles and supervises `skrin-agent`, shows live sync status in the menu bar, opens synced folders in Finder, handles `skrin://pair?...` deep links, and supports Launch at Login.

## Install

Open **Devices** in your Skrin web app. **Download for Mac** gets a disk image: open it, drag Skrin to Applications, and allow it once under System Settings, Privacy & Security, **Open Anyway**. Or paste the line from the same page into Terminal, which skips those steps:

```sh
curl -fsSL https://<your-skrin>/install-mac | sh
```

It works on Apple Silicon and Intel. Then create a pairing code on the same page, and either click **Open Skrin app** (`skrin://pair?...`) or paste the server URL and code into the menu bar popover.

The app has no Apple certificate, so macOS blocks a copy downloaded in a browser until you allow it. It doesn't block one fetched with `curl`.

Both come from the address in `SKRIN_MAC_RELEASES`, which the Docker image sets to `https://github.com/erca-labs/skrin/releases/latest/download`. Without it, Devices shows how to build the app instead.

## What it does

- Menu bar icon reflects live state (`Synced`, `Paused`, `Offline`, `Not paired`)
- Click any synced folder to show it in Finder
- Pause or resume sync with the switch at the top
- Choose which folders to keep on the Mac in the Folders window (**Manage…**), where you also add folders and move them
- Uses Liquid Glass on macOS 26 and later, and the usual menu look before that
- Registers the `skrin://` URL scheme for one-click pairing from the browser
- Launches at login via `SMAppService` (macOS 13+)
- Runs with no Dock icon (`LSUIElement = true`)
- Looks for a new version every day with [Sparkle](https://sparkle-project.org), and restarts into it when no Skrin window is open

## Status page

The app talks to `skrin-agent` on `127.0.0.1:47190`, and the same address has a small status page. To open it in a browser, sign in as `skrin` with the password in `~/Library/Application Support/skrin/popover-127.0.0.1:47190.password`. The password changes every time the agent starts.

## Build it yourself

You need macOS 13 or newer, Xcode Command Line Tools (`xcode-select --install`), and Go 1.27+ (`brew install go`). With tools older than Xcode 26 the app builds without Liquid Glass.

```sh
sh scripts/build-macos-app.sh
cp -R dist/Skrin.app /Applications/Skrin.app
open /Applications/Skrin.app
```

A build of your own never updates itself.

The icon comes from `resources/images/brand/app-icon.svg`. After changing that, run `node scripts/build-mac-icon.mjs`.

## Release a new version

The app has its own version numbers, apart from the server's. In [CHANGELOG.md](CHANGELOG.md), give the *Unreleased* section the new number and today's date, and add an empty one above it. When that is on `main`, [mac-release.yml](../.github/workflows/mac-release.yml) builds and signs the app and waits for approval on GitHub, where you can download it and try it first. Then it publishes the app with those notes and makes the tag, such as `mac-v0.3.9`. Never push that tag by hand. Changes to the app on any branch are built too, but not published.

Releases are served directly from GitHub Releases:

| Asset | For |
| --- | --- |
| `releases/latest/download/Skrin.dmg` | The download buttons |
| `releases/latest/download/Skrin.zip` | The line for Terminal |
| `releases/latest/download/appcast.xml` | Installed apps, which look for updates here |
| `releases/download/mac-v0.3.9/Skrin.zip` | The update itself |

The app's release must stay the one that GitHub calls *latest*, so server releases are published without that mark. Never delete 0.3.8 (`v0.3.8`) before there is a newer release of the app.

Versions before 0.3.6 trust another key, so they have to be replaced by hand.

The GitHub repository needs these secrets:

| Name | Value |
| --- | --- |
| `MAC_CERTIFICATE` | The self-made signing certificate (`.p12`), base64-encoded |
| `MAC_CERTIFICATE_PASSWORD` | Its password |
| `SPARKLE_PRIVATE_KEY` | The key that signs updates. Its public half is `SUPublicEDKey` in [Info.plist](Info.plist). |

Keep a backup of them. Without the Sparkle key, installed apps refuse new versions. Without the certificate, macOS asks everyone for folder access again.
