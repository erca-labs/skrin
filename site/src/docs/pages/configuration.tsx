import { docHref } from '../path';
import type { DocPage } from '../types';
import { DocCode, DocHeading, DocStep, DocSteps, DocTable, DocTabs } from '../ui';

export const configurationPages: DocPage[] = [
    {
        slug: 'configuration/oidc',
        section: 'Configuration',
        navTitle: 'Single sign-on (OIDC)',
        title: 'Single sign-on (Pocket ID & OIDC)',
        description:
            'Connect Skrin to Pocket ID or any OpenID Connect provider so family members can sign in with passkeys.',
        keywords: ['oidc', 'oauth', 'sso', 'pocket id', 'pocket-id', 'passkey', 'login', 'callback', 'signup'],
        headings: [
            { id: 'pocket-id', title: 'Setup with Pocket ID', level: 2 },
            { id: 'configure', title: 'Configure Skrin', level: 2 },
            { id: 'endpoints', title: 'Custom endpoints & scopes', level: 2 },
            { id: 'recovery', title: 'If SSO is down', level: 2 },
        ],
        content: (
            <>
                <p>
                    Skrin supports optional OAuth 2.0 / OpenID Connect login and works with <strong>Pocket ID</strong>{' '}
                    out of the box. You can configure it via environment variables or inside{' '}
                    <strong>Admin → Server</strong>.
                </p>

                <DocHeading id="pocket-id">Setup with Pocket ID</DocHeading>
                <DocSteps>
                    <DocStep title="Create an OIDC client in Pocket ID">
                        <p>
                            Create a new client named <strong>Skrin</strong> and register this exact callback URL:
                        </p>
                        <DocCode label="Callback URL">{`https://skrin.example.com/auth/oidc/callback`}</DocCode>
                        <p>
                            Copy the <strong>Client ID</strong>, <strong>Client Secret</strong>, and your Pocket ID
                            issuer URL (for example <code>https://id.example.com</code>).
                        </p>
                    </DocStep>

                    <DocStep title="Add the credentials to Skrin">
                        <p>Configure Skrin via environment variables or the admin UI:</p>
                        <DocTabs
                            label="OIDC configuration method"
                            items={[
                                {
                                    id: 'env',
                                    label: 'Environment variables',
                                    content: (
                                        <DocCode label="compose.yaml environment">{`APP_URL: https://skrin.example.com
OIDC_PROVIDER_NAME: Pocket ID
OIDC_ISSUER_URL: https://id.example.com
OIDC_CLIENT_ID: your-client-id
OIDC_CLIENT_SECRET: your-client-secret
OIDC_ALLOW_SIGNUP: 'true'`}</DocCode>
                                    ),
                                },
                                {
                                    id: 'ui',
                                    label: 'Admin UI',
                                    content: (
                                        <p>
                                            Open <strong>Admin → Server</strong> as the owner, scroll to{' '}
                                            <strong>Single sign-on</strong>, fill in the issuer URL, client ID, and
                                            secret, and click test before saving.
                                        </p>
                                    ),
                                },
                            ]}
                        />
                    </DocStep>

                    <DocStep title="Test sign-in">
                        <p>
                            Open a private browser window and click <strong>Sign in with Pocket ID</strong> on the login
                            page. Existing accounts with a matching email are linked automatically.
                        </p>
                    </DocStep>
                </DocSteps>

                <DocHeading id="configure">Configuration notes</DocHeading>
                <ul>
                    <li>
                        <strong>Automatic signup:</strong> set <code>OIDC_ALLOW_SIGNUP=false</code> if you want only
                        pre-invited or existing accounts to sign in through SSO.
                    </li>
                    <li>
                        <strong>Redirect URI:</strong> leave <code>OIDC_REDIRECT_URI</code> blank unless your public
                        callback differs from <code>&lt;APP_URL&gt;/auth/oidc/callback</code>.
                    </li>
                    <li>
                        <strong>Blocked accounts:</strong> blocked or removed accounts are still denied access even if
                        they authenticate successfully at your OIDC provider.
                    </li>
                </ul>

                <DocHeading id="endpoints">Custom endpoints &amp; scopes</DocHeading>
                <p>
                    Skrin discovers endpoints automatically from <code>OIDC_ISSUER_URL</code>. If your provider does not
                    expose standard discovery metadata, override them explicitly:
                </p>
                <DocCode label=".env">{`OIDC_AUTHORIZE_URL=https://id.example.com/authorize
OIDC_TOKEN_URL=https://id.example.com/api/oidc/token
OIDC_USERINFO_URL=https://id.example.com/api/oidc/userinfo
OIDC_SCOPES="openid profile email"`}</DocCode>

                <DocHeading id="recovery">If SSO is down</DocHeading>
                <p>
                    Password and passkey sign-in continue to work alongside SSO. If the owner is completely locked out,
                    print a single-use reset link from the server with <code>owner:reset</code> — see{' '}
                    <a href={docHref('operations/cli-and-recovery')}>CLI &amp; account recovery</a>.
                </p>
            </>
        ),
    },
    {
        slug: 'configuration/notifications',
        section: 'Configuration',
        navTitle: 'Status & alerts',
        title: 'Status & alerts',
        description:
            'Monitor server health under Admin → Server and receive calm ntfy or webhook notifications when something needs attention.',
        keywords: ['alerts', 'notifications', 'ntfy', 'webhook', 'status', 'health', 'monitoring', 'disk', 'backup'],
        headings: [
            { id: 'status-page', title: 'The Admin → Server status page', level: 2 },
            { id: 'webhooks', title: 'Setting up ntfy or webhooks', level: 2 },
            { id: 'thresholds', title: 'What triggers a message', level: 2 },
            { id: 'privacy', title: 'Privacy and retries', level: 2 },
        ],
        content: (
            <>
                <p>
                    Skrin checks server health once a minute inside the <code>box</code> process. When everything is
                    healthy, <strong>Admin → Server</strong> stays quiet with a single status line.
                </p>

                <DocHeading id="status-page">The Admin → Server status page</DocHeading>
                <p>
                    Only the owner can view <strong>Admin → Server</strong> (<code>/admin</code>). Problems appear
                    first, followed by:
                </p>
                <ul>
                    <li>
                        <strong>Sync:</strong> whether Syncthing is running, since when, and any folders that cannot
                        sync.
                    </li>
                    <li>
                        <strong>Disk space:</strong> free space on the files disk (and the state disk separately when
                        split with <code>SKRIN_STATE_DIR</code>).
                    </li>
                    <li>
                        <strong>Unfinished uploads:</strong> count and total size of incomplete resumable uploads.
                    </li>
                    <li>
                        <strong>Database backup:</strong> when the last backup completed and whether it passed
                        SQLite&apos;s <code>PRAGMA quick_check</code>.
                    </li>
                    <li>
                        <strong>Devices:</strong> every active paired device, its owner, last seen time, and whether it
                        connects directly, through a relay, or not at all.
                    </li>
                </ul>

                <DocHeading id="webhooks">Setting up ntfy or webhooks</DocHeading>
                <p>
                    Open <strong>Admin → Server → Messages</strong> and paste one webhook URL:
                </p>
                <DocTabs
                    label="Notification format"
                    items={[
                        {
                            id: 'ntfy',
                            label: 'ntfy',
                            content: (
                                <>
                                    <p>
                                        Any <code>ntfy</code> topic URL receives plain-text notifications with{' '}
                                        <code>Title</code>, <code>Priority</code>, <code>Tags</code>, and{' '}
                                        <code>Click</code> headers pointing straight to <strong>Admin</strong>.
                                    </p>
                                    <DocCode label="Example URL">{`https://ntfy.example.com/skrin-alerts`}</DocCode>
                                </>
                            ),
                        },
                        {
                            id: 'generic',
                            label: 'Generic JSON webhook',
                            content: (
                                <>
                                    <p>
                                        Other webhook endpoints receive a JSON payload containing <code>text</code>,{' '}
                                        <code>content</code>, <code>kind</code>, <code>state</code>, <code>title</code>,{' '}
                                        <code>message</code>, <code>time</code>, and <code>url</code>.
                                    </p>
                                    <DocCode label="Example payload">{`{
  "text": "…",
  "content": "…",
  "kind": "backup",
  "state": "started",
  "title": "…",
  "message": "…",
  "time": "2026-12-31T08:00:00Z",
  "url": "https://skrin.example.com/admin"
}`}</DocCode>
                                </>
                            ),
                        },
                    ]}
                />
                <p>
                    Use <strong>Send a test message</strong> to verify delivery (rate-limited to 5 tests per 10
                    minutes). Because webhook URLs may contain secret tokens, Skrin stores them encrypted, displays only
                    the host in the browser, and never logs them.
                </p>

                <DocHeading id="thresholds">What triggers a message</DocHeading>
                <DocTable
                    headers={['Condition', 'When it alerts', 'When it clears']}
                    rows={[
                        [
                            'Sync unreachable',
                            'Syncthing does not answer for 10 minutes (only when sync is configured).',
                            'Answers again.',
                        ],
                        [
                            'Low disk space',
                            'Free space drops below the smaller of 10% and 20 GB (or SKRIN_MIN_FREE_SPACE on the files disk when higher).',
                            'Free space rises at least 20% above the limit.',
                        ],
                        [
                            'Device away',
                            'A paired device has not been seen for 14 days.',
                            'Seen again, or device/person removed or blocked.',
                        ],
                        [
                            'Database backup',
                            'Backup is older than 36 hours, fails quick_check (after 5 minutes settled), or disappears after having existed.',
                            'A fresh valid backup is present.',
                        ],
                    ]}
                />

                <DocHeading id="privacy">Privacy and retries</DocHeading>
                <ul>
                    <li>
                        Messages use fixed sentences and a link to <strong>Admin</strong> — never file names, folder
                        names, device names, email addresses, or raw Syncthing errors.
                    </li>
                    <li>
                        You receive <strong>one message when a problem starts</strong> and{' '}
                        <strong>one when it is solved</strong>. Brief blips that resolve before the waiting time send
                        neither.
                    </li>
                    <li>
                        Failed deliveries retry with exponential backoff: 1, 2, 4, … minutes, capped at 1 hour apart.
                    </li>
                    <li>Redirects are not followed and delivery times out after 10 seconds.</li>
                </ul>
            </>
        ),
    },
];
