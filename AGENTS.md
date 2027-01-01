# Skrin

A calm, self-hosted personal and family file sync & backup app for Mac, browser,
and phone, built with Laravel for Go, Inertia, React, TypeScript, Tailwind CSS v4,
and SQLite. Plain folders on disk are the source of truth; the transfer engine
sits behind `internal/engine`.

## Language

Everything in this repository and in the app is written in English. Only the
name is Swedish (*skrin* — keepsake box).

## Documents

- `docs/brand.md` is the brand. Read it before changing copy, colours, type, or
  the mark.
- `docs/design-guidelines.md` holds the UX/UI rules, 60-30-10 colour discipline,
  layout patterns, and feature review checklist. Read it before designing or
  building new screens.
- `GLOSSARY.md` defines the domain terms.
- `docs/spec.md` describes the v1 scope and architecture.

## Project layout

- `main.go` — minimal entry point calling `laravel.Run(bootstrap.Options())`.
- `bootstrap/app.go` — application wiring: routes, middleware, SQLite, views,
  and migrations.
- `routes/` — `web.go` (Inertia pages) and `api.go` (stateless API endpoints).
- `handlers/` — thin, resource-oriented HTTP/Inertia handler packages.
- `database/migrations/` and `database/schema/` — SQLite schema.
- `internal/engine/` — `SyncEngine` interface keeping transfer engines
  (Syncthing / rclone) isolated from UI and handlers.
- `resources/css/app.css` — locked-down `light-dark()` brand tokens.
- `resources/js/components/ui/` — domain-agnostic shadcn (`radix-nova`)
  primitives.
- `resources/js/components/` — Skrin components (`Wordmark`, `Shell`, etc.).
- `resources/js/pages/` — Inertia React pages; `Design/` serves `/design`
  outside production.
- `site/` — the landing page: its own React app, prerendered to static HTML,
  separate from the app and not in its image. `site/src/Page.tsx` puts the
  sections together; the pictures are real screenshots of the app.
- `tests/feature/` — Go HTTP feature tests using `tests.New(t)`.

## Releases

The server and the Mac app have separate versions. Add a line that users understand
under *Unreleased* in `CHANGELOG.md` (server) or `macos/CHANGELOG.md` (Mac app) for
every change they can notice.

To release, add a heading with the version number and date below *Unreleased*, so that its
lines belong to the version and an empty *Unreleased* stays on top. Merge that.
GitHub builds and tests it, waits for the owner's approval, and then publishes it and
makes the tag (`v1.2.3` for the server, `mac-v1.2.3` for the Mac app). Never push those
tags by hand.

- Server: `release.yml` publishes the container images and a GitHub release.
- Mac app: `mac-release.yml` publishes the signed app. Installed apps update to it.
- Only the newest build can be published. If something else is merged before the approval,
  first move any lines it added under *Unreleased* to the version and merge that. Then
  approve the build of the last merge.

## Commands

- Go tests: `go test ./...`
- Vet / format Go: `go vet ./...` and `gofmt -w .`
- Dev server: `npm run dev`
- Frontend tests: `npm test`
- Typecheck: `npm run types:check`
- Lint / format: `npm run check` / `npm run check:fix`
- Build: `npm run build`
- Landing page: `npm run dev:site` / `npm run build:site`

## Frontend design system

- Pages assemble components from `resources/js/components/`; primitives live in
  `resources/js/components/ui/` and know nothing about file sync.
- Colours, radii, text sizes, and shadows come from tokens in
  `resources/css/app.css`. Tailwind defaults are disabled (`--color-*: initial`,
  `--radius-*: initial`, `--shadow-*: initial`, `--text-*: initial`).
- No hex values in components and no `dark:` classes: each token uses
  `light-dark()`.
- Green and red mean sync/health state only, always paired with text or an icon.
- `/design` (not in production) shows every component in both colour schemes.
  Add new components there.

## Conventions

- Check installed framework docs (`go list -m -f '{{.Dir}}/docs' go.laravel.com`)
  before guessing Laravel for Go APIs.
- Keep plain files on disk authoritative; SQLite holds metadata, accounts,
  pairing tokens, shares, and rebuildable index/thumbnail caches.
