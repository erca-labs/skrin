import { docHref } from '../path';
import type { DocPage } from '../types';
import { DocAside, DocCode, DocHeading, DocTable } from '../ui';

const restoreScript = `docker compose stop
docker compose run --rm skrin sh -c 'cd "\${SKRIN_STATE_DIR:-/data}" &&
  old="before-restore-$(date +%s)" && mkdir "$old" &&
  { [ ! -e skrin.sqlite ] || mv skrin.sqlite* "$old"/; } &&
  cp .backups/skrin.sqlite skrin.sqlite'
docker compose up -d`;

export const operationPages: DocPage[] = [
    {
        slug: 'operations/backups',
        section: 'Operations',
        navTitle: 'Backups & restore',
        title: 'Backups & restore',
        description:
            'Understand Skrin’s daily verified SQLite backups, what to copy off-site with restic, and how to restore on a new machine.',
        keywords: ['backup', 'restore', 'sqlite', 'restic', 'app.key', 'quick_check', '.backups', 'disaster recovery'],
        headings: [
            { id: 'built-in-backups', title: 'Built-in daily SQLite backups', level: 2 },
            { id: 'what-to-back-up', title: 'What to copy off-site', level: 2 },
            { id: 'restore', title: 'Restore on a new machine', level: 2 },
            { id: 'external-backups', title: 'Disabling built-in backups', level: 2 },
        ],
        content: (
            <>
                <p>
                    Skrin keeps your files in ordinary folders and backs up its SQLite database safely while running.
                    Because those backups stay on the same disk, you should also snapshot your data folder to another
                    disk or machine (for example with <code>restic</code>).
                </p>

                <DocHeading id="built-in-backups">Built-in daily SQLite backups</DocHeading>
                <p>
                    Every hour, <code>box</code> runs <code>database:backup --daily</code>. Whenever the latest backup
                    is more than a day old, Skrin uses SQLite&apos;s online backup API to write a fresh copy, verifies
                    it with <code>PRAGMA quick_check</code>, and only then replaces <code>.backups/skrin.sqlite</code>.
                </p>
                <ul>
                    <li>
                        The <strong>six previous copies</strong> are kept next to it with their UTC timestamp in the
                        filename (<code>skrin-&lt;date&gt;-&lt;time&gt;.sqlite</code>).
                    </li>
                    <li>
                        <strong>Admin → Server</strong> shows when the last backup succeeded and alerts you if it stops
                        or fails integrity checks.
                    </li>
                </ul>
                <p>Run a manual backup at any time (for example right before an upgrade):</p>
                <DocCode label="Terminal">{`docker compose exec skrin ./app database:backup`}</DocCode>

                <DocHeading id="what-to-back-up">What to copy off-site</DocHeading>
                <p>To rebuild your Skrin server from scratch, include all of these paths in your off-site backup:</p>
                <DocTable
                    headers={['Path', 'Why you need it']}
                    rows={[
                        [<code key="k">app.key</code>, 'Encryption key required to decrypt stored secrets and tokens.'],
                        [
                            <code key="b">.backups/</code>,
                            'Consistent, verified database backups. Do not rely on copying live skrin.sqlite while Skrin runs.',
                        ],
                        [
                            <code key="s">.skrin-syncthing/</code>,
                            'Syncthing device identity, certificates, and folder sync state.',
                        ],
                        [<code key="u">users/</code>, 'All plain private folders on disk.'],
                        [<code key="sh">shared/</code>, 'All plain shared folders on disk.'],
                    ]}
                />

                <DocAside variant="danger" title="Never rely on a raw copy of live skrin.sqlite">
                    <p>
                        SQLite runs in WAL mode. Copying <code>skrin.sqlite</code> directly while Skrin is running can
                        produce a corrupt snapshot. Always back up <code>.backups/</code> instead.
                    </p>
                </DocAside>

                <DocHeading id="restore">Restore on a new machine</DocHeading>
                <ol>
                    <li>
                        Restore the files listed above into your data directory (and state directory if split with{' '}
                        <code>SKRIN_STATE_DIR</code>) and ensure ownership is <code>10001:10001</code>.
                    </li>
                    <li>Stop Skrin, swap the backup copy into place, and start Skrin again:</li>
                </ol>
                <DocCode label="Terminal">{restoreScript}</DocCode>
                <p>
                    To roll back further, copy one of the dated files inside <code>.backups/</code> instead. The
                    previous database is moved into <code>before-restore-…</code>, which you can delete once everything
                    looks right.
                </p>
                <p>
                    A restore brings back accounts, folder names, access rules, share links, and paired Macs as they
                    were when the backup ran. It does not touch files inside <code>users/</code> or <code>shared/</code>
                    .
                </p>

                <DocHeading id="external-backups">Disabling built-in backups</DocHeading>
                <p>
                    If an external tool or Kubernetes CronJob already runs SQLite online backups to{' '}
                    <code>.backups/skrin.sqlite</code>, set <code>SKRIN_DATABASE_BACKUPS=false</code> so Skrin does not
                    duplicate the work.
                </p>
            </>
        ),
    },
    {
        slug: 'operations/upgrades',
        section: 'Operations',
        navTitle: 'Upgrades',
        title: 'Upgrades',
        description: 'Upgrade Skrin safely with automatic SQLite migrations and zero-downtime handover.',
        keywords: [
            'upgrade',
            'update',
            'version',
            'changelog',
            'SKRIN_UPDATE_CHECKS',
            'migrate',
            'migrations',
            'zero downtime',
            'handover',
            'docker pull',
        ],
        headings: [
            { id: 'docker-upgrade', title: 'Upgrading with Docker Compose', level: 2 },
            { id: 'new-versions', title: 'Finding out about new versions', level: 2 },
            { id: 'how-handover-works', title: 'Automatic migrations & handover', level: 2 },
        ],
        content: (
            <>
                <p>Skrin runs as a single container and applies SQLite migrations automatically on startup.</p>

                <DocHeading id="docker-upgrade">Upgrading with Docker Compose</DocHeading>
                <p>Take a quick database backup before pulling the new version:</p>
                <DocCode label="Terminal">{`docker compose exec skrin ./app database:backup
docker compose pull && docker compose up -d`}</DocCode>
                <p>If you build the image locally from the repository instead:</p>
                <DocCode label="Terminal">{`git pull
docker compose up -d --build`}</DocCode>

                <DocHeading id="new-versions">Finding out about new versions</DocHeading>
                <p>
                    <strong>Admin → Server</strong> shows which version is running and whether there is a newer one,
                    with a link to what&apos;s new. Skrin asks GitHub&apos;s public list of releases once a day, or
                    again after an hour if it got no answer, and sends nothing about your server. It never updates
                    itself. Set <code>SKRIN_UPDATE_CHECKS=false</code> to turn the check off.
                </p>
                <p>
                    The server and the Mac app have separate version numbers, so they don&apos;t need to match. Read the{' '}
                    <a href="https://github.com/erca-labs/skrin/blob/main/CHANGELOG.md">server&apos;s changelog</a> or{' '}
                    <a href="https://github.com/erca-labs/skrin/blob/main/macos/CHANGELOG.md">the Mac app&apos;s</a>.
                </p>

                <DocHeading id="how-handover-works">Automatic migrations &amp; handover</DocHeading>
                <p>
                    During rolling deploys where two containers briefly overlap (for example on Kubernetes), a lock file
                    inside the state directory ensures only one <code>box</code> runs Syncthing, the queue worker, and
                    scheduled cleanups. The new instance begins serving web pages immediately and takes over background
                    work as soon as the old one stops.
                </p>
                <DocAside variant="tip">
                    <p>
                        Check <strong>Admin → Server</strong> after upgrading to confirm sync is running, the version
                        updated, and no problems appeared.
                    </p>
                </DocAside>
            </>
        ),
    },
    {
        slug: 'operations/cli-and-recovery',
        section: 'Operations',
        navTitle: 'CLI & account recovery',
        title: 'CLI & account recovery',
        description:
            'Recover a locked-out owner account and run maintenance commands directly inside the Skrin container.',
        keywords: [
            'cli',
            'commands',
            'owner:reset',
            'locked out',
            'reset password',
            'database:backup',
            'trash:purge',
            'uploads:purge',
            'sync:reconcile',
        ],
        headings: [
            { id: 'locked-out', title: 'Recovering a locked-out owner', level: 2 },
            { id: 'member-reset', title: 'Resetting another person’s password', level: 2 },
            { id: 'commands', title: 'Command reference', level: 2 },
        ],
        content: (
            <>
                <p>
                    All maintenance commands are built into the single <code>./app</code> binary inside the container.
                    Run them with <code>docker compose exec skrin ./app &lt;command&gt;</code>.
                </p>

                <DocHeading id="locked-out">Recovering a locked-out owner</DocHeading>
                <p>
                    If the owner forgets their password, loses their passkey, or single sign-on is unavailable, print a
                    single-use reset link from the server:
                </p>
                <DocCode label="Terminal">{`docker compose exec skrin ./app owner:reset`}</DocCode>
                <ul>
                    <li>
                        The link works <strong>once</strong> and expires after <strong>1 hour</strong>.
                    </li>
                    <li>
                        It uses <code>APP_URL</code> for the address (or open the <code>/reset/…</code> path directly on
                        the address you use).
                    </li>
                    <li>
                        Setting a new password signs the owner out of all other browser sessions and remember cookies.
                        Paired Macs keep syncing.
                    </li>
                    <li>The command never accepts a password argument, so secrets stay out of your shell history.</li>
                </ul>

                <DocHeading id="member-reset">Resetting another person&apos;s password</DocHeading>
                <p>
                    Other accounts get a single-use reset link (valid for 24 hours, shown once) from the owner under{' '}
                    <strong>Admin → People</strong>.
                </p>

                <DocHeading id="commands">Command reference</DocHeading>
                <DocTable
                    headers={['Command', 'Schedule in box', 'Description']}
                    rows={[
                        [
                            <code key="box">box</code>,
                            'Default entrypoint',
                            'Prepares data dir, runs migrations, serves web app, supervises Syncthing, queue worker, and scheduled jobs.',
                        ],
                        [
                            <code key="or">owner:reset</code>,
                            'Manual',
                            'Prints a single-use 1-hour password reset link for the server owner.',
                        ],
                        [
                            <code key="db">database:backup [--daily]</code>,
                            'Every hour (--daily)',
                            'Backs up SQLite online to .backups/skrin.sqlite and verifies with PRAGMA quick_check.',
                        ],
                        [
                            <code key="sr">sync:reconcile</code>,
                            'Every minute',
                            'Aligns Syncthing devices and folders with Skrin’s database (and scans unwatched folders).',
                        ],
                        [
                            <code key="ac">alerts:check</code>,
                            'Every minute',
                            'Checks server health rules and delivers pending owner webhook/ntfy notifications.',
                        ],
                        [
                            <code key="uc">updates:check [--daily]</code>,
                            'Every hour (--daily)',
                            'Asks GitHub for the newest server release, with --daily only when the last answer is a day old.',
                        ],
                        [
                            <code key="tp">trash:purge</code>,
                            'Startup + every 24h',
                            'Permanently deletes Trash items, soft-deleted folders, and removed accounts older than 30 days.',
                        ],
                        [
                            <code key="up">uploads:purge</code>,
                            'Startup + every 24h',
                            'Deletes abandoned tus uploads and orphaned staging files inactive for 7 days.',
                        ],
                        [
                            <code key="th">thumbnails:purge</code>,
                            'Startup + every 24h',
                            'Deletes stale cached thumbnails and previews whose source file changed or disappeared.',
                        ],
                    ]}
                />
            </>
        ),
    },
    {
        slug: 'operations/troubleshooting',
        section: 'Operations',
        navTitle: 'Troubleshooting',
        title: 'Troubleshooting',
        description: 'Quick fixes for common self-hosting, reverse proxy, upload, and Mac sync issues.',
        keywords: [
            'troubleshoot',
            'error',
            'fix',
            'permission denied',
            '413',
            'http',
            'logs',
            'syncthing',
            'nas',
            'offline',
        ],
        headings: [
            { id: 'permissions', title: 'Permission denied on /data', level: 2 },
            { id: 'http-links', title: 'Links show http:// behind HTTPS', level: 2 },
            { id: 'upload-fails', title: 'Large uploads fail around 1–4 MiB', level: 2 },
            { id: 'mac-sync', title: 'Mac cannot connect or stays offline', level: 2 },
            { id: 'nas-slow', title: 'Direct NAS changes take time to appear', level: 2 },
            { id: 'logs', title: 'Reading logs safely', level: 2 },
        ],
        content: (
            <>
                <DocHeading id="permissions">Permission denied on /data</DocHeading>
                <p>
                    The container runs as user <code>10001:10001</code>. If Docker created <code>./data</code> on first
                    launch, it is owned by <code>root</code>. Fix ownership and restart:
                </p>
                <DocCode label="Terminal">{`docker compose down
sudo chown -R 10001:10001 data
docker compose up -d`}</DocCode>

                <DocHeading id="http-links">Links show http:// behind HTTPS</DocHeading>
                <p>
                    Make sure both <code>APP_URL</code> (with <code>https://</code>) and <code>TRUSTED_PROXIES</code>{' '}
                    are set to your reverse proxy&apos;s IP or CIDR range. Without <code>TRUSTED_PROXIES</code>, Skrin
                    ignores <code>X-Forwarded-Proto</code>. See{' '}
                    <a href={docHref('setup/reverse-proxy')}>Reverse proxy &amp; HTTPS</a>.
                </p>

                <DocHeading id="upload-fails">Large uploads fail around 1–4 MiB</DocHeading>
                <p>
                    Browser uploads are sent in 4 MiB <code>tus</code> <code>PATCH</code> chunks (server limit 16 MiB).
                    Increase your reverse proxy&apos;s maximum request body size (for example{' '}
                    <code>client_max_body_size 16m;</code> in Nginx).
                </p>

                <DocHeading id="mac-sync">Mac cannot connect or stays offline</DocHeading>
                <ul>
                    <li>
                        Verify port <code>22000/tcp</code> and <code>22000/udp</code> are published in Docker and open
                        on your host firewall or Tailscale ACL.
                    </li>
                    <li>
                        If you paired using a hostname that only forwards HTTP, set{' '}
                        <code>SKRIN_SYNCTHING_ADDRESSES</code> to a reachable direct address (e.g.{' '}
                        <code>tcp://skrin.ts.net:22000,quic://skrin.ts.net:22000</code>).
                    </li>
                    <li>
                        Check <strong>Admin → Server</strong> to see whether the device is connected directly, through a
                        relay, or unreachable.
                    </li>
                </ul>

                <DocHeading id="nas-slow">Direct NAS changes take time to appear</DocHeading>
                <p>
                    Changes made through Skrin or synced devices appear within seconds. Files written directly to an
                    NFS/SMB share from another machine are picked up by the daily rescan (to let NAS disks sleep). If
                    the filesystem does not support watching, <code>sync:reconcile</code> scans once a minute.
                </p>

                <DocHeading id="logs">Reading logs safely</DocHeading>
                <p>
                    Inspect logs with <code>docker compose logs -f skrin</code>. For structured logs with levels and
                    searchable fields, set <code>LOG_FORMAT=json</code>.
                </p>
                <DocAside variant="note" title="Secrets are never logged">
                    <p>
                        Skrin logs route patterns such as <code>/reset/{'{token}'}</code> instead of full URLs, so reset
                        links, invites, and share slugs stay out of logs. Keep default log settings and do not turn on
                        framework request debug logging in production.
                    </p>
                </DocAside>
            </>
        ),
    },
];
