# Skrin

[![Skrin on a computer and phone, showing a Documents folder](docs/skrin.webp)](https://erca-labs.github.io/skrin/)

Calm, self-hosted personal and family file sync and backup for Mac, browser, and phone.

[Website](https://erca-labs.github.io/skrin/) · [Docs](https://erca-labs.github.io/skrin/docs/introduction/) · [Download for Mac](https://github.com/erca-labs/skrin/releases/latest) · [Container image](https://github.com/erca-labs/skrin/pkgs/container/skrin) · [AGPL-3.0](LICENSE) · [![CI](https://github.com/erca-labs/skrin/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/erca-labs/skrin/actions/workflows/ci.yml)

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

Each server release publishes an image to `ghcr.io/erca-labs/skrin:latest`. The Mac app
has its own versions, in [GitHub Releases](https://github.com/erca-labs/skrin/releases/latest).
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

**Admin → Server** shows which version is running and whether there is a newer one. Skrin
asks GitHub for that once a day, or again after an hour if it got no answer, and sends
nothing about your server. It never updates itself.
Set `SKRIN_UPDATE_CHECKS=false` to turn the check off. The [changelog](CHANGELOG.md) says
what's new.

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

Skrin backs up its database every day to `.backups/skrin.sqlite` in the data folder
(or the state folder, if you [keep them apart](#data-on-a-nas)), while it runs. A new copy takes the place of the last one only after it has passed
SQLite's check, and the six before it are kept next to it with their date (UTC) in the
name. **Status** shows when the last one was made, and you can get a message if they stop.
Make one yourself at any time, for example before an upgrade:

```bash
docker compose exec skrin ./app database:backup
```

These copies are on the same disk as Skrin, so copy the data folder, and the state folder if
you have one, to another machine or disk too, with a tool such as restic. You need all of these to start over:

- `app.key` — encryption key (required to decrypt stored secrets and tokens)
- `.backups/` — the database backups. Don't rely on a copy of `skrin.sqlite` itself: taken while Skrin runs, it can be broken
- `.skrin-syncthing/` — Syncthing device identity and folder state
- `users/` and `shared/` — your plain user and shared folders on disk

If something else already backs up the database, set `SKRIN_DATABASE_BACKUPS=false`.

#### Restore

On a new machine, first put the files above back in the folders they came from and make them
belong to `10001:10001`.

If you set `DATABASE_URL`, don't use the command below, since it may put the backup where
Skrin doesn't look. Stop Skrin, move the file in `DATABASE_URL` and any `-wal` and `-shm`
files next to it aside, copy `.backups/skrin.sqlite` to that path, and start Skrin.

Otherwise, stop Skrin, put the backup in place of the database, and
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

Files of accounts and folders made after the backup stay in `users/` and `shared/`, but
Skrin no longer shows them. New accounts and folders never take over those directories, so
you can copy what you need from them by hand.

### Data on a NAS

SQLite can break on NFS and other network shares. If the data folder is on one, mount a
folder on a local disk as well, and set `SKRIN_STATE_DIR` to it in `compose.yaml`:

```yaml
volumes:
    - /path/to/nas/skrin:/data
    - ./state:/state
environment:
    SKRIN_STATE_DIR: /state
```

`app.key`, `skrin.sqlite`, `.backups/` and `.skrin-syncthing/` are then kept there. Both
folders must belong to `10001:10001`. Leave `DATABASE_URL` unset, or the database is
where that says instead.

If Skrin has already run with its database in the data folder, it refuses to start until
you move it. If you set `DATABASE_URL`, first stop Skrin, remove that setting, and make
sure the database is called `skrin.sqlite` in the data folder: rename it if not, with any
`-wal` and `-shm` files next to it. Skrin doesn't look for other names, and would start
empty. Then stop Skrin, change `compose.yaml` as above, and run:

```bash
docker compose stop
docker compose run --rm skrin sh -c 'cd /data && old="before-move-$(date +%s)" && new=/state/.moving &&
  if [ -e /state/skrin.sqlite ]; then echo "/state already has a database"; exit 1; fi &&
  rm -rf "$new" /state/skrin.sqlite-* && mkdir "$new" && cp -p skrin.sqlite* "$new"/ &&
  for f in app.key .backups .skrin-syncthing; do
    [ ! -e "$f" ] || [ -e "/state/$f" ] || cp -a "$f" "$new"/ || exit 1
  done &&
  for f in app.key .backups .skrin-syncthing skrin.sqlite-wal skrin.sqlite-shm skrin.sqlite; do
    [ ! -e "$new/$f" ] || mv "$new/$f" /state/ || exit 1
  done &&
  rmdir "$new" && mkdir "$old" && mv skrin.sqlite* "$old"/'
docker compose up -d
```

If the command fails, for example because the disk is full, fix that and run it again.
The old database is kept in `before-move-…` in the data folder, which you can delete when
all is well.

## Landing page

`site/` is the public landing page: a small React app, separate from Skrin itself.
`npm run dev:site` previews it. `npm run build:site` writes `site/dist`, plain
files with the page's HTML already in `index.html`, so any static web server can
serve it.

Every merge deploys GitHub Pages when `site/` changes. A version tag publishes
`ghcr.io/erca-labs/skrin-site`. Windows sync does not exist yet, so the page asks search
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
