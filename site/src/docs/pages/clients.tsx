import { docHref } from '../path';
import type { DocPage } from '../types';
import { DocAside, DocCode, DocHeading, DocStep, DocSteps, DocTable, DocTabs } from '../ui';

export const clientPages: DocPage[] = [
    {
        slug: 'clients/web-and-mobile',
        section: 'Clients',
        navTitle: 'Web & mobile',
        title: 'Web & mobile',
        description:
            'Browse, preview, upload, and share files from any desktop or phone browser — including as an installable web app.',
        keywords: [
            'browser',
            'mobile',
            'phone',
            'iphone',
            'android',
            'pwa',
            'preview',
            'heic',
            'avif',
            'upload',
            'tus',
            'share',
            'drop link',
        ],
        headings: [
            { id: 'browsing', title: 'Browsing and previews', level: 2 },
            { id: 'uploads', title: 'Resumable uploads', level: 2 },
            { id: 'sharing', title: 'Share links and drop links', level: 2 },
            { id: 'mobile-pwa', title: 'Using Skrin on a phone', level: 2 },
            { id: 'passkeys', title: 'Passkeys and account security', level: 2 },
        ],
        content: (
            <>
                <p>
                    Phones, tablets, and computers without the Mac app use Skrin directly in the browser. Both desktop
                    and mobile layouts share the full set of features.
                </p>

                <DocHeading id="browsing">Browsing and previews</DocHeading>
                <p>
                    Switch between <strong>list</strong> and <strong>grid</strong> view, sort by name, date, or size
                    (folders first, numbers ordered naturally), and search instantly inside any folder. Your view choice
                    is remembered by your browser.
                </p>
                <DocTable
                    headers={['File type', 'Behavior']}
                    rows={[
                        [
                            'Photos (JPEG, PNG, GIF, WebP, HEIC/HEIF, AVIF)',
                            '320 px upright thumbnails in grid view. HEIC/HEIF previews are served as JPEG up to 2048 px; downloads are always the original.',
                        ],
                        ['PDF & video', 'Inline preview of the original file in the browser.'],
                        [
                            'Audio (MP3, M4A, AAC, WAV, FLAC, OGG, Opus)',
                            'Playable inline with seeking, as supported by your browser.',
                        ],
                        ['Plain text & Markdown (.txt, .md)', 'Displays the first 512 KB as safe plain text.'],
                        [
                            'HTML, SVG, XML, and scripts',
                            'Download only, so uploaded files can never execute as web pages.',
                        ],
                    ]}
                />

                <DocAside variant="note" title="Privacy-preserving thumbnails">
                    <p>
                        Thumbnails keep orientation and colour profiles for JPEG, WebP, and HEIC, and strip other
                        metadata such as GPS location. Decoding runs in a sandboxed, memory-capped short-lived worker.
                    </p>
                </DocAside>

                <DocHeading id="uploads">Resumable uploads</DocHeading>
                <p>
                    Drag and drop files into any folder you can edit, or tap the upload button on a phone. Browser
                    uploads use the resumable <strong>tus</strong> protocol in 4 MiB chunks so large files survive flaky
                    Wi-Fi.
                </p>
                <ul>
                    <li>
                        Maximum single file size is controlled by <code>SKRIN_MAX_UPLOAD_SIZE</code> (default{' '}
                        <code>10G</code>).
                    </li>
                    <li>
                        Abandoned uploads with no activity for 7 days are cleaned up automatically by{' '}
                        <code>uploads:purge</code>.
                    </li>
                </ul>

                <DocHeading id="sharing">Share links and drop links</DocHeading>
                <ul>
                    <li>
                        <strong>Share link:</strong> a revocable <code>/s/{'{slug}'}</code> link to let someone view and
                        download a file or folder. Optionally add a password and an expiry date.
                    </li>
                    <li>
                        <strong>Drop link:</strong> an upload-only share link so someone without an account can send
                        files straight into a folder you pick.
                    </li>
                </ul>
                <p>
                    Manage or revoke active links at any time under <strong>Shares</strong>. Remember that recipients
                    must be able to reach your server URL (see{' '}
                    <a href={docHref('setup/remote-access')}>Remote access &amp; Tailscale</a>).
                </p>

                <DocHeading id="mobile-pwa">Using Skrin on a phone</DocHeading>
                <p>
                    On iOS Safari or Android Chrome, use <strong>Add to Home Screen</strong> to install Skrin as a
                    full-screen web app with its own icon and launch screen. The mobile layout keeps files visible near
                    the top with a bottom tab bar and touch-friendly controls.
                </p>
                <p>
                    Note that Skrin does not automatically upload your phone&apos;s camera roll in the background; you
                    choose what to upload.
                </p>

                <DocHeading id="passkeys">Passkeys and account security</DocHeading>
                <p>
                    Open <strong>Account</strong> to add or remove passkeys, update your email or password, and inspect
                    or sign out of active browser sessions. Changing or resetting your password automatically signs you
                    out everywhere else.
                </p>
            </>
        ),
    },
    {
        slug: 'clients/macos',
        section: 'Clients',
        navTitle: 'Mac menu bar app',
        title: 'Mac menu bar app',
        description:
            'Install the native SwiftUI menu bar app on macOS 13+ to sync selected folders directly with your server.',
        keywords: [
            'mac',
            'macos',
            'app',
            'dmg',
            'curl',
            'install-mac',
            'menu bar',
            'agent',
            'pairing',
            'skrin://',
            'stignore',
            'sparkle',
            'windows',
        ],
        headings: [
            { id: 'install', title: 'Install on macOS', level: 2 },
            { id: 'pair', title: 'Pair with your server', level: 2 },
            { id: 'selective-sync', title: 'Choose folders to sync', level: 2 },
            { id: 'ignored-files', title: 'Pre-seeded .stignore rules', level: 2 },
            { id: 'updates', title: 'Updates & disconnecting', level: 2 },
            { id: 'build-from-source', title: 'Build from source', level: 2 },
        ],
        content: (
            <>
                <p>
                    Skrin for macOS is a lightweight native SwiftUI menu bar app (<code>macOS 13+</code>, Apple Silicon
                    and Intel) that bundles and supervises <code>skrin-agent</code> and Syncthing. It runs with no Dock
                    icon and supports Launch at Login.
                </p>

                <DocHeading id="install">Install on macOS</DocHeading>
                <p>
                    Open <strong>Devices</strong> in your Skrin web app and choose either method:
                </p>

                <DocTabs
                    label="Mac installation method"
                    items={[
                        {
                            id: 'terminal',
                            label: 'Terminal (recommended)',
                            content: (
                                <>
                                    <p>
                                        Replace <code>your-skrin.example.com</code> with your server address (or copy
                                        the exact command from <strong>Devices</strong>):
                                    </p>
                                    <DocCode label="Terminal">{`curl -fsSL https://your-skrin.example.com/install-mac | sh`}</DocCode>
                                    <p>
                                        Installing with <code>curl</code> skips macOS Gatekeeper&apos;s browser
                                        quarantine prompt.
                                    </p>
                                </>
                            ),
                        },
                        {
                            id: 'dmg',
                            label: 'Disk image (.dmg)',
                            content: (
                                <ol>
                                    <li>
                                        Click <strong>Download for Mac</strong> under <strong>Devices</strong>.
                                    </li>
                                    <li>
                                        Open the disk image and drag <strong>Skrin</strong> to Applications.
                                    </li>
                                    <li>
                                        Because the app does not yet have an Apple Developer certificate, allow it once
                                        under <strong>System Settings → Privacy &amp; Security → Open Anyway</strong>.
                                    </li>
                                </ol>
                            ),
                        },
                    ]}
                />

                <DocAside variant="note" title="Release source">
                    <p>
                        Both methods pull releases from <code>SKRIN_MAC_RELEASES</code> (set to{' '}
                        <code>https://github.com/erca-labs/skrin/releases/latest/download</code> in the Docker image).
                        If you leave it empty, <strong>Devices</strong> displays instructions for building the app
                        yourself instead.
                    </p>
                </DocAside>

                <DocHeading id="pair">Pair with your server</DocHeading>
                <DocSteps>
                    <DocStep title="Create a pairing code">
                        <p>
                            In the browser, go to <strong>Devices</strong> and create a new pairing code.
                        </p>
                    </DocStep>
                    <DocStep title="Open the Skrin app">
                        <p>
                            Click <strong>Open Skrin app</strong> to pair in one click via the <code>skrin://</code>{' '}
                            deep link, or paste your server URL and pairing code directly into the menu bar popover.
                        </p>
                    </DocStep>
                </DocSteps>

                <DocHeading id="selective-sync">Choose folders to sync</DocHeading>
                <p>New server folders stay unmapped until you pick where they belong on your Mac:</p>
                <ul>
                    <li>
                        Open <strong>Manage…</strong> from the menu bar popover to choose a local destination for any
                        server folder, or add an existing Mac folder as a new private or shared folder on the server.
                    </li>
                    <li>
                        Click any synced folder in the popover to reveal it in Finder, or toggle the switch at the top
                        to pause or resume sync.
                    </li>
                    <li>
                        The popover and Folders window show live status: <code>Indexing…</code>,{' '}
                        <code>Syncing… XX%</code>, <code>Up to date</code>, or <code>Paused</code>.
                    </li>
                </ul>

                <DocHeading id="ignored-files">Pre-seeded .stignore rules</DocHeading>
                <p>
                    When you map a folder on your Mac, Skrin automatically writes a starter <code>.stignore</code> file
                    to skip noisy macOS metadata:
                </p>
                <DocCode label=".stignore">{`.DS_Store
._*
.localized
.Spotlight-V100
.Trashes`}</DocCode>

                <DocHeading id="updates">Updates &amp; disconnecting</DocHeading>
                <ul>
                    <li>
                        <strong>Automatic updates:</strong> signed builds check <code>appcast.xml</code> daily with
                        Sparkle and restart into the update when no Skrin window is open. Self-built copies never
                        auto-update.
                    </li>
                    <li>
                        <strong>Safe disconnect:</strong> removing a folder always asks whether to unlink it from your
                        Mac only or move it to 30-day Trash on the server (owner only, with typed confirmation).
                    </li>
                    <li>
                        <strong>Windows:</strong> a Windows client is planned and not available yet.
                    </li>
                </ul>

                <DocHeading id="build-from-source">Build from source</DocHeading>
                <p>
                    On macOS 13+ with Xcode Command Line Tools and Go 1.27+, build and install the app directly from the
                    repository:
                </p>
                <DocCode label="Terminal">{`sh scripts/build-macos-app.sh
cp -R dist/Skrin.app /Applications/Skrin.app
open /Applications/Skrin.app`}</DocCode>
            </>
        ),
    },
];
