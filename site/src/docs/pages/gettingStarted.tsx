import { ArrowUpCircle, FolderOpen, HardDrive, KeyRound, Laptop, Link2, ShieldCheck, Users } from 'lucide-react';

import deskDark from '../../pictures/desk-dark.webp';
import deskLight from '../../pictures/desk-light.webp';
import { docHref } from '../path';
import type { DocPage } from '../types';
import { DocAside, DocCard, DocCardGrid, DocHeading, DocShot, DocTable } from '../ui';

export const gettingStartedPages: DocPage[] = [
    {
        slug: 'introduction',
        section: 'Get started',
        navTitle: 'Introduction',
        title: 'Introduction',
        description:
            'Skrin is a calm, self-hosted file sync and backup app for your Mac, browser, and phone — built on plain folders on disk.',
        keywords: ['overview', 'what is skrin', 'start', 'home', 'intro', 'syncthing', 'self-hosted'],
        headings: [
            { id: 'what-you-manage', title: 'What you manage', level: 2 },
            { id: 'how-it-works', title: 'How Skrin works', level: 2 },
            { id: 'quick-start', title: 'Quick start', level: 2 },
            { id: 'next-steps', title: 'Where to go next', level: 2 },
        ],
        content: (
            <>
                <p>
                    Think of Skrin as a self-hosted Google Drive with only what you need: keep your important folders on
                    your own server, sync them with your Mac, open them from any browser, and share links with family or
                    friends — without an office suite, chat, or bloat.
                </p>

                <DocShot
                    light={deskLight}
                    dark={deskDark}
                    size={[2120, 1473]}
                    alt="Skrin web app with a folder of documents open"
                    caption="Plain folders on your server, browsable in any desktop or mobile browser."
                />

                <DocHeading id="what-you-manage">What you manage</DocHeading>
                <p>
                    Everything in Skrin is organized around four straightforward concepts. There are no device IDs,
                    folder hashes, or relay addresses to copy in normal use.
                </p>

                <DocCardGrid>
                    <DocCard
                        icon={<FolderOpen size={17} strokeWidth={1.8} aria-hidden="true" />}
                        title="Folders"
                        description="Private or shared top-level folders stored as ordinary directories on disk. Browse in list or grid view, preview files, and keep 30 days of versions and Trash."
                    />
                    <DocCard
                        icon={<Laptop size={17} strokeWidth={1.8} aria-hidden="true" />}
                        title="Devices"
                        description="Paired Macs (and browsers on phones and other computers) connected with a short-lived pairing code or skrin:// link."
                    />
                    <DocCard
                        icon={<Link2 size={17} strokeWidth={1.8} aria-hidden="true" />}
                        title="Shares & Drop links"
                        description="Revocable links for viewing and downloading files, or upload-only drop links so people without an account can send you files."
                    />
                    <DocCard
                        icon={<Users size={17} strokeWidth={1.8} aria-hidden="true" />}
                        title="Accounts & Roles"
                        description="Separate accounts for family members with email/password, passkeys, or optional single sign-on via Pocket ID and OIDC."
                    />
                </DocCardGrid>

                <DocHeading id="how-it-works">How Skrin works</DocHeading>
                <p>
                    Skrin runs as a <strong>single container</strong>. Inside that container, one binary supervises
                    SQLite, the web interface, background cleanups, daily database backups, and a local{' '}
                    <strong>Syncthing</strong> process that handles encrypted device-to-server transfers.
                </p>
                <ul>
                    <li>
                        <strong>Plain files on disk are the source of truth.</strong> If you ever stop using Skrin, all
                        your files are already sitting in normal folders on both your server and your Mac.
                    </li>
                    <li>
                        <strong>Privacy-first sync defaults.</strong> Local LAN discovery is on, anonymous usage
                        reporting is always off, and public discovery, public relays, and UPnP are off unless you turn
                        them on.
                    </li>
                    <li>
                        <strong>Safe by default.</strong> Deletes go to 30-day Trash, overwrites keep version history
                        for 30 days, and offline edits on two devices keep both copies for you to resolve.
                    </li>
                </ul>

                <DocAside variant="note" title="Status & scope">
                    <p>
                        The laptop app is available for <strong>macOS 13+</strong> (Apple Silicon and Intel). Windows
                        support is planned. Phones and other computers use the web app (installable to your home screen
                        as a PWA); automatic phone camera-roll upload is not included.
                    </p>
                </DocAside>

                <DocHeading id="quick-start">Quick start</DocHeading>
                <DocCardGrid cols={3}>
                    <DocCard
                        icon={<HardDrive size={17} strokeWidth={1.8} aria-hidden="true" />}
                        title="1. Run with Docker"
                        description="Create the data folder, set ownership to 10001:10001, and start the single container."
                        href={docHref('setup/docker')}
                    />
                    <DocCard
                        icon={<ShieldCheck size={17} strokeWidth={1.8} aria-hidden="true" />}
                        title="2. Add HTTPS"
                        description="Place Skrin behind Caddy, Nginx, or Traefik and set APP_URL and TRUSTED_PROXIES."
                        href={docHref('setup/reverse-proxy')}
                    />
                    <DocCard
                        icon={<Laptop size={17} strokeWidth={1.8} aria-hidden="true" />}
                        title="3. Connect your Mac"
                        description="Install the menu bar app from Devices and choose which folders to sync."
                        href={docHref('clients/macos')}
                    />
                </DocCardGrid>

                <DocHeading id="next-steps">Where to go next</DocHeading>
                <DocCardGrid>
                    <DocCard
                        icon={<KeyRound size={17} strokeWidth={1.8} aria-hidden="true" />}
                        title="Single sign-on with Pocket ID"
                        description="Sign in with passkeys through Pocket ID or any OpenID Connect provider."
                        href={docHref('configuration/oidc')}
                    />
                    <DocCard
                        icon={<ArrowUpCircle size={17} strokeWidth={1.8} aria-hidden="true" />}
                        title="Backups & restore"
                        description="Understand daily SQLite backups, what to snapshot off-site, and how to restore."
                        href={docHref('operations/backups')}
                    />
                </DocCardGrid>
            </>
        ),
    },
    {
        slug: 'concepts',
        section: 'Get started',
        navTitle: 'Core concepts',
        title: 'Core concepts',
        description:
            'Understand how Skrin stores files on disk, separates private and shared folders, and keeps changes reversible.',
        keywords: ['disk layout', 'box', 'folders', 'roles', 'viewer', 'editor', 'blocked', 'removed', 'privacy'],
        headings: [
            { id: 'disk-layout', title: 'Storage layout on disk', level: 2 },
            { id: 'folders-and-roles', title: 'Folders and sharing roles', level: 2 },
            { id: 'accounts-and-privacy', title: 'Accounts, blocking, and privacy', level: 2 },
            { id: 'safety-net', title: 'Trash, versions, and conflicts', level: 2 },
            { id: 'sync-model', title: 'How syncing stays quiet', level: 2 },
        ],
        content: (
            <>
                <p>
                    Skrin uses plain words in the interface: your instance is called the <strong>server</strong>, and
                    every top-level storage space is called a <strong>folder</strong>. Internally, the server stores
                    your files as ordinary directories alongside a small SQLite database for metadata.
                </p>

                <DocHeading id="disk-layout">Storage layout on disk</DocHeading>
                <p>
                    By default, everything lives inside <code>SKRIN_DATA_DIR</code> (<code>/data</code> in Docker). If
                    your files sit on a NAS or NFS mount, you can move Skrin&apos;s internal state to a fast local disk
                    with <code>SKRIN_STATE_DIR</code>.
                </p>

                <DocTable
                    headers={['Path', 'Location', 'Purpose']}
                    rows={[
                        [
                            <code key="u">users/&lt;id&gt;/</code>,
                            'Data dir',
                            'User home storage and personal folder data.',
                        ],
                        [
                            <code key="uf">users/&lt;id&gt;-&lt;folder&gt;/</code>,
                            'Data dir',
                            'Additional private folders created by a user.',
                        ],
                        [
                            <code key="sh">shared/&lt;id&gt;/</code>,
                            'Data dir',
                            'Shared folders owned by a user and shared with members.',
                        ],
                        [
                            <code key="key">app.key</code>,
                            'State dir',
                            'Encryption key used to protect stored secrets and tokens. Back this up.',
                        ],
                        [
                            <code key="db">skrin.sqlite</code>,
                            'State dir',
                            'Metadata database (accounts, folder names, shares, pairing tokens).',
                        ],
                        [
                            <code key="bk">.backups/</code>,
                            'State dir',
                            'Daily verified SQLite backup (skrin.sqlite) plus the six previous dated copies.',
                        ],
                        [
                            <code key="st">.skrin-syncthing/</code>,
                            'State dir',
                            'Syncthing device identity, certificates, and folder sync state.',
                        ],
                        [
                            <code key="th">.skrin-thumbs/</code>,
                            'State dir',
                            'Rebuildable cache of 320 px thumbnails and HEIC previews.',
                        ],
                    ]}
                />

                <DocHeading id="folders-and-roles">Folders and sharing roles</DocHeading>
                <p>
                    Any signed-in person can create multiple <strong>private</strong> folders (such as{' '}
                    <code>Desktop</code> or <code>Documents</code>) and <strong>shared</strong> folders (such as{' '}
                    <code>Family</code>).
                </p>
                <ul>
                    <li>
                        <strong>Viewer:</strong> read-only access in the browser, HTTP API, and the official Mac app
                        (which configures Syncthing as <code>receiveonly</code>).
                    </li>
                    <li>
                        <strong>Editor:</strong> read and write access to files inside the shared folder.
                    </li>
                    <li>
                        <strong>Folder owner:</strong> manages members, creates single-use invite links, and can move
                        the folder to Trash (recoverable for 30 days).
                    </li>
                </ul>

                <DocAside variant="caution" title="Syncthing permission note">
                    <p>
                        Because Syncthing has no per-device write permission inside a single <code>sendreceive</code>{' '}
                        folder, a shared folder that contains at least one Editor runs as <code>sendreceive</code> on
                        the server. Skrin enforces Viewer read-only access in the web app, HTTP API, and official{' '}
                        <code>skrin-agent</code>, but the underlying Syncthing server cannot block writes from a
                        modified or third-party Syncthing client paired to a Viewer account on a folder that also has
                        Editors.
                    </p>
                </DocAside>

                <DocHeading id="accounts-and-privacy">Accounts, blocking, and privacy</DocHeading>
                <p>
                    The server owner manages accounts under <strong>Admin → People</strong>.
                </p>
                <ul>
                    <li>
                        <strong>Blocked:</strong> locks the person out immediately, ends their sessions, revokes reset
                        links and unused pairing codes, pauses their share/drop links, and removes their devices from
                        Syncthing until unblocked. Nothing is deleted.
                    </li>
                    <li>
                        <strong>Removed:</strong> locks the person out like a block and cancels invites they sent. Their
                        account and private folders stay intact for <strong>30 days</strong> so you can undo it. After
                        30 days, <code>trash:purge</code> deletes the account, its private folders, and any shared
                        folder nobody else is in. Shared folders with other members pass to an editor (or remaining
                        member).
                    </li>
                    <li>
                        <strong>Owner privacy boundary:</strong> in the Skrin interface, the server owner cannot open
                        other people&apos;s private folders, shared folders they are not a member of, or other
                        people&apos;s trashed folders. Because files are plain on disk, anyone with direct shell access
                        to the server disk can still read them.
                    </li>
                </ul>

                <DocHeading id="safety-net">Trash, versions, and conflicts</DocHeading>
                <p>
                    Skrin hides Syncthing&apos;s internal files (<code>.stversions/</code>, <code>.stfolder/</code>,{' '}
                    <code>.stignore</code>, and <code>.sync-conflict-*</code>) from normal browsing and presents them in
                    dedicated views:
                </p>
                <ul>
                    <li>
                        <strong>Trash:</strong> deleted files and soft-deleted folders are kept for 30 days before{' '}
                        <code>trash:purge</code> removes them permanently.
                    </li>
                    <li>
                        <strong>History & Versions:</strong> overwritten files keep earlier versions for 30 days.
                        Restoring a version saves a copy next to the current file so nothing is overwritten silently.
                    </li>
                    <li>
                        <strong>Conflicts:</strong> when a file is edited on two devices while offline, both copies are
                        kept and surfaced in <strong>Conflicts</strong> until you choose which one to keep.
                    </li>
                </ul>

                <DocHeading id="sync-model">How syncing stays quiet</DocHeading>
                <p>
                    On the server, Syncthing uses filesystem watching (2-second delay) with a daily fallback rescan (
                    <code>86400s</code>) so NAS disks can spin down and sleep. If a filesystem does not support
                    watching, <code>sync:reconcile</code> triggers a scan once a minute instead. On Macs,{' '}
                    <code>skrin-agent</code> watches locally and rescans hourly.
                </p>
            </>
        ),
    },
];
