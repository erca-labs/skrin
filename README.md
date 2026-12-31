<p align="center">
  <img src="resources/images/brand/app-icon.svg" width="76" height="76" alt="Skrin icon" />
</p>

<h1 align="center">skrin</h1>

<p align="center">
  Calm, self-hosted personal and family file sync &amp; backup for Mac, browser, and phone.
</p>

<p align="center">
  <a href="https://erca-labs.github.io/skrin/">Website</a> ·
  <a href="https://erca-labs.github.io/skrin/docs/introduction/">Docs</a> ·
  <a href="https://github.com/erca-labs/skrin/releases/latest">Mac app</a> ·
  <a href="https://github.com/erca-labs/skrin/pkgs/container/skrin">Container image</a> ·
  <a href="LICENSE">AGPL-3.0</a>
</p>

<p align="center">
  <a href="https://github.com/erca-labs/skrin/actions/workflows/ci.yml">
    <img src="https://github.com/erca-labs/skrin/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI" />
  </a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="site/src/pictures/desk-dark.webp" />
    <img src="site/src/pictures/desk-light.webp" width="820" alt="Skrin web app showing a Documents folder" />
  </picture>
</p>

Plain folders on disk are the source of truth, synced between your Mac, browser, and phone over direct LAN or Tailscale. Built with **Laravel for Go**, **Inertia**, **React**, **TypeScript**, **Tailwind CSS v4**, and **SQLite**.

## Development

```bash
cp .env.example .env
npm install
npm run dev
```

Visit `http://localhost:8000` for the starter view and `http://localhost:8000/design`
for the component gallery in both light and dark modes.

## Self-hosting

### Data folder permissions

The container runs as non-root user `10001:10001`. Create the data directory before
starting Docker Compose so Docker does not create `./data` owned by `root`:

```bash
mkdir -p data && sudo chown -R 10001:10001 data
docker compose up -d
```

Prebuilt images are published to `ghcr.io/erca-labs/skrin:latest` (and signed
Mac app releases to [GitHub Releases](https://github.com/erca-labs/skrin/releases/latest)).
See the [Docker Compose guide](https://erca-labs.github.io/skrin/docs/setup/docker/)
for a ready-to-use `compose.yaml`.

`compose.yaml` exposes port `8080` for the web UI and `22000/tcp` + `22000/udp`
for direct LAN or Tailscale Syncthing transfers.

### Reverse proxy & HTTPS

When running behind Caddy, Nginx, or Traefik, set `APP_URL` to your `https://`
origin and set `TRUSTED_PROXIES` to your proxy's IP or CIDR (for example,
`127.0.0.1,172.16.0.0/12`). Without `TRUSTED_PROXIES`, Skrin ignores
`X-Forwarded-*` headers, `/install` prints `http://` addresses, and all visitors
share one IP for password-protected share rate limits.

Ensure your proxy passes WebSocket upgrades and allows at least 4 MiB request
bodies for chunked `tus` uploads.

### Upgrades

Skrin runs as a single container and applies SQLite migrations automatically on
startup:

```bash
docker compose exec skrin ./app database:backup
docker compose pull && docker compose up -d
# or if building locally:
docker compose up -d --build
```

### Locked out

If the owner can't sign in (forgotten password, lost passkey, or single sign-on
down), print a single-use reset link from the server:

```bash
docker compose exec skrin ./app owner:reset
```

The link works once, for an hour, and setting a new password with it signs the
owner out everywhere else. It uses `APP_URL` for the address. The command never
takes a password, so none ends up in your shell history. Other people get a reset
link from the owner, under **Admin → People**.

### Backups

Skrin backs up its database every day to `.backups/skrin.sqlite` in the data folder,
while it runs. A new copy takes the place of the last one only after it has passed
SQLite's check, and the six before it are kept next to it with their date (UTC) in the
name. **Status** shows when the last one was made, and you can get a message if they stop.
Make one yourself at any time, for example before an upgrade:

```bash
docker compose exec skrin ./app database:backup
```

These copies are on the same disk as Skrin, so copy the data folder to another machine
or disk too, with a tool such as restic. You need all of these to start over:

- `app.key` — encryption key (required to decrypt stored secrets and tokens)
- `.backups/` — the database backups. Don't rely on a copy of `skrin.sqlite` itself: taken while Skrin runs, it can be broken
- `.skrin-syncthing/` — Syncthing device identity and folder state
- `users/` and `shared/` — your plain user and shared folders on disk

If something else already backs up the database, set `SKRIN_DATABASE_BACKUPS=false`.

#### Restore

On a new machine, first put the files above back in the data folder and make it
belong to `10001:10001`. Then stop Skrin, put the backup in place of the database, and
start again:

```bash
docker compose stop
docker compose run --rm skrin sh -c 'cd "${SKRIN_STATE_DIR:-/data}" &&
  old="before-restore-$(date +%s)" && mkdir "$old" &&
  { [ ! -e skrin.sqlite ] || mv skrin.sqlite* "$old"/; } &&
  cp .backups/skrin.sqlite skrin.sqlite'
docker compose up -d
```

To go further back, copy one of the dated files instead. The database from before the
restore is in `before-restore-…`, which you can delete when all is well.

A restore brings back accounts, folder names, access, share links and paired Macs as
they were. It doesn't touch files in `users/` and `shared/`. What people changed in Skrin
after the backup, such as a new account or link, has to be done again.

If `SKRIN_DATA_DIR` lives on NFS or a NAS, set `SKRIN_STATE_DIR` to a fast local
volume so `app.key`, `skrin.sqlite`, and `.skrin-syncthing/` stay on local disk.

## Landing page

`site/` is the public landing page: a small React app, separate from Skrin itself.
`npm run dev:site` previews it. `npm run build:site` writes `site/dist`, plain
files with the page's HTML already in `index.html`, so any static web server can
serve it.

Every merge publishes `ghcr.io/erca-labs/skrin-site` and deploys GitHub Pages
when `site/` changes. Windows sync does not exist yet, so the page asks search
engines to leave it out.

## Checks

```bash
go test ./...
go vet ./...
npm test
npm run types:check
npm run check
npm run build
npm run build:site
```

See [docs/brand.md](docs/brand.md) and [docs/spec.md](docs/spec.md).

## Licence

Skrin is free software under the [GNU Affero General Public License v3.0](LICENSE).
If you change it and let others use it over a network, you must offer them your source
code.
