import { docHref } from '../path';
import type { DocPage } from '../types';
import { DocAside, DocBadge, DocCode, DocHeading, DocStep, DocSteps, DocTable, DocTabs } from '../ui';

const composeExample = `services:
  skrin:
    image: ghcr.io/erca-labs/skrin:latest
    restart: unless-stopped
    ports:
      - '8080:8080'
      - '22000:22000/tcp'
      - '22000:22000/udp'
    volumes:
      - ./data:/data
    environment:
      APP_URL: https://skrin.example.com
      TRUSTED_PROXIES: '127.0.0.1,172.16.0.0/12'
      SKRIN_PUBLIC_SHARES: 'false'`;

const composeLocalBuild = `services:
  skrin:
    build: .
    image: skrin:local
    restart: unless-stopped
    ports:
      - '8080:8080'
      - '22000:22000/tcp'
      - '22000:22000/udp'
    volumes:
      - ./data:/data
    environment:
      APP_URL: http://localhost:8080
      SKRIN_PUBLIC_SHARES: 'false'`;

const caddyConfig = `skrin.example.com {
    reverse_proxy 127.0.0.1:8080
}`;

const nginxConfig = `server {
    listen 443 ssl http2;
    server_name skrin.example.com;

    ssl_certificate     /path/to/fullchain.pem;
    ssl_certificate_key /path/to/privkey.pem;

    # Allow resumable tus PATCH chunks (client sends 4 MiB; server accepts up to 16 MiB).
    client_max_body_size 16m;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;

        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        # WebSocket upgrades
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
    }
}`;

const traefikConfig = `labels:
  - "traefik.enable=true"
  - "traefik.http.routers.skrin.rule=Host(\`skrin.example.com\`)"
  - "traefik.http.routers.skrin.entrypoints=websecure"
  - "traefik.http.routers.skrin.tls.certresolver=letsencrypt"
  - "traefik.http.services.skrin.loadbalancer.server.port=8080"`;

export const setupPages: DocPage[] = [
    {
        slug: 'setup/docker',
        section: 'Setup',
        navTitle: 'Docker Compose',
        title: 'Docker Compose',
        description:
            'Run Skrin as a single container with built-in Syncthing, SQLite, automatic migrations, and daily backups.',
        keywords: [
            'docker',
            'compose',
            'install',
            'self-host',
            '10001',
            'permissions',
            'ports',
            '22000',
            '8080',
            'setup',
        ],
        headings: [
            { id: 'prerequisites', title: 'Prerequisites', level: 2 },
            { id: 'install-steps', title: 'Step-by-step setup', level: 2 },
            { id: 'ports', title: 'Ports explained', level: 2 },
            { id: 'nas-storage', title: 'Using NFS or NAS storage', level: 2 },
            { id: 'first-run', title: 'First-run checklist', level: 2 },
        ],
        content: (
            <>
                <p>
                    Skrin ships as a single Docker image containing the web server, queue worker, thumbnail processor,
                    background cleanup scheduler, and a supervised Syncthing process. No extra database or sidecar
                    container is required.
                </p>

                <DocHeading id="prerequisites">Prerequisites</DocHeading>
                <ul>
                    <li>A Linux server, NAS, or home lab machine with Docker and Docker Compose v2.</li>
                    <li>
                        Disk space for your files and a small state folder (SQLite, <code>app.key</code>, thumbnails,
                        and daily backups).
                    </li>
                    <li>
                        Optional: a domain name and reverse proxy for HTTPS — see{' '}
                        <a href={docHref('setup/reverse-proxy')}>Reverse proxy &amp; HTTPS</a>.
                    </li>
                </ul>

                <DocHeading id="install-steps">Step-by-step setup</DocHeading>
                <DocSteps>
                    <DocStep title="Create the data directory with the right owner">
                        <p>
                            The container runs as non-root user <code>10001:10001</code>. Create <code>./data</code>{' '}
                            before starting Compose so Docker does not create it owned by <code>root</code>.
                        </p>
                        <DocCode label="Terminal">{`mkdir -p data && sudo chown -R 10001:10001 data`}</DocCode>
                    </DocStep>

                    <DocStep title="Create compose.yaml">
                        <p>
                            Save the Compose file beside your <code>data/</code> directory. Switch between using the
                            container image or building locally from the repository.
                        </p>
                        <DocTabs
                            label="Deployment method"
                            items={[
                                {
                                    id: 'image',
                                    label: 'Container image',
                                    content: <DocCode label="compose.yaml">{composeExample}</DocCode>,
                                },
                                {
                                    id: 'build',
                                    label: 'Build from source',
                                    content: <DocCode label="compose.yaml">{composeLocalBuild}</DocCode>,
                                },
                            ]}
                        />
                        <DocAside variant="note" title="No APP_KEY needed in Compose">
                            <p>
                                On first boot, Skrin automatically generates and stores <code>app.key</code> inside your
                                state directory if <code>APP_KEY</code> is not set in the environment. Keep{' '}
                                <code>app.key</code> safe in your backups.
                            </p>
                        </DocAside>
                    </DocStep>

                    <DocStep title="Start Skrin">
                        <DocCode label="Terminal">{`docker compose up -d`}</DocCode>
                        <p>
                            Database migrations run automatically on startup. Check that the container passes its
                            healthcheck (<code>/up</code>):
                        </p>
                        <DocCode label="Terminal">{`docker compose ps
curl -fsS http://127.0.0.1:8080/up`}</DocCode>
                    </DocStep>

                    <DocStep title="Create the owner account">
                        <p>
                            Open your Skrin URL (for example <code>http://localhost:8080</code> or your HTTPS domain).
                            On first launch, Skrin takes you straight to <code>/setup</code> to create the owner account
                            and your initial private folder.
                        </p>
                    </DocStep>
                </DocSteps>

                <DocHeading id="ports">Ports explained</DocHeading>
                <DocTable
                    headers={['Port', 'Protocol', 'Purpose']}
                    rows={[
                        [
                            <code key="8080">8080</code>,
                            'TCP',
                            'Web interface, HTTP API, resumable tus uploads, and healthcheck (/up).',
                        ],
                        [
                            <code key="22000">22000</code>,
                            'TCP & UDP',
                            'Direct Syncthing transfers (TCP and QUIC) between paired Macs and the server over LAN or Tailscale.',
                        ],
                        [
                            <code key="8384">8384</code>,
                            'Loopback only',
                            'Syncthing REST API bound to 127.0.0.1 inside the container. Never publish this port.',
                        ],
                    ]}
                />

                <DocHeading id="nas-storage">Using NFS or NAS storage</DocHeading>
                <p>
                    SQLite and Syncthing&apos;s certificate/state database perform best on local SSD storage. If your
                    plain files (<code>SKRIN_DATA_DIR</code>) live on NFS or a network share, mount a separate fast
                    local volume for <code>SKRIN_STATE_DIR</code>:
                </p>
                <DocCode label="compose.yaml (split storage)">{`volumes:
  - /path/to/nas/skrin:/data
  - ./skrin-state:/state
environment:
  SKRIN_DATA_DIR: /data
  SKRIN_STATE_DIR: /state`}</DocCode>
                <p>
                    Make sure both directories are owned by <code>10001:10001</code>.
                </p>

                <DocHeading id="first-run">First-run checklist</DocHeading>
                <ul>
                    <li>
                        Verify <strong>Admin → Server</strong> shows sync running and the disk space you expect.
                    </li>
                    <li>
                        Add a passkey under <strong>Account</strong> so you can sign in quickly without typing your
                        password.
                    </li>
                    <li>
                        Configure off-site backups of <code>data/</code> (or both <code>data/</code> and{' '}
                        <code>state/</code>) — see <a href={docHref('operations/backups')}>Backups &amp; restore</a>.
                    </li>
                    <li>
                        Optionally connect <a href={docHref('configuration/notifications')}>ntfy or webhook alerts</a>{' '}
                        under <strong>Admin → Server → Messages</strong>.
                    </li>
                </ul>
            </>
        ),
    },
    {
        slug: 'setup/reverse-proxy',
        section: 'Setup',
        navTitle: 'Reverse proxy & HTTPS',
        title: 'Reverse proxy & HTTPS',
        description:
            'Run Skrin behind Caddy, Nginx, or Traefik with proper forwarded headers, WebSockets, and chunked upload limits.',
        keywords: [
            'https',
            'tls',
            'ssl',
            'caddy',
            'nginx',
            'traefik',
            'trusted_proxies',
            'app_url',
            'websocket',
            'tus',
        ],
        headings: [
            { id: 'required-env', title: 'Required environment variables', level: 2 },
            { id: 'proxy-requirements', title: 'Proxy requirements', level: 2 },
            { id: 'examples', title: 'Configuration examples', level: 2 },
            { id: 'verifying', title: 'Verifying your setup', level: 2 },
        ],
        content: (
            <>
                <p>
                    Skrin listens on plain HTTP port <code>8080</code> inside Docker and leaves TLS termination to your
                    reverse proxy.
                </p>

                <DocHeading id="required-env">Required environment variables</DocHeading>
                <p>Set both of these whenever Skrin runs behind a reverse proxy:</p>
                <DocTable
                    headers={['Variable', 'Example', 'Why it matters']}
                    rows={[
                        [
                            <code key="url">APP_URL</code>,
                            <code>https://skrin.example.com</code>,
                            'Used for redirects, reset links, OIDC callbacks, and default pairing/sync hostnames.',
                        ],
                        [
                            <code key="tp">TRUSTED_PROXIES</code>,
                            <code>127.0.0.1,172.16.0.0/12</code>,
                            'Comma-separated IPs or CIDRs allowed to supply X-Forwarded-* headers.',
                        ],
                    ]}
                />

                <DocAside variant="caution" title="What breaks if TRUSTED_PROXIES is empty">
                    <p>
                        Without <code>TRUSTED_PROXIES</code>, Skrin ignores <code>X-Forwarded-*</code> headers. As a
                        result, <code>/install</code> prints <code>http://</code> addresses behind TLS, and all visitors
                        appear to share one IP address for password-protected share rate limits.
                    </p>
                </DocAside>

                <DocHeading id="proxy-requirements">Proxy requirements</DocHeading>
                <ul>
                    <li>
                        <strong>Forwarded headers:</strong> forward <code>Host</code>, <code>X-Forwarded-For</code>, and{' '}
                        <code>X-Forwarded-Proto</code>.
                    </li>
                    <li>
                        <strong>WebSocket upgrades:</strong> pass <code>Upgrade</code> and <code>Connection</code>{' '}
                        headers.
                    </li>
                    <li>
                        <strong>Request body size:</strong> allow at least <strong>4 MiB</strong> request bodies (or{' '}
                        <strong>16 MiB</strong> to match the server limit). Browser uploads use resumable{' '}
                        <code>tus</code> <code>PATCH</code> requests in 4 MiB chunks; the server accepts chunks up to 16
                        MiB.
                    </li>
                </ul>

                <DocHeading id="examples">Configuration examples</DocHeading>
                <DocTabs
                    label="Reverse proxy configuration"
                    items={[
                        {
                            id: 'caddy',
                            label: 'Caddy',
                            content: (
                                <>
                                    <p>
                                        Caddy handles automatic HTTPS, WebSocket upgrades, forwarded headers, and body
                                        streaming out of the box.
                                    </p>
                                    <DocCode label="Caddyfile">{caddyConfig}</DocCode>
                                </>
                            ),
                        },
                        {
                            id: 'nginx',
                            label: 'Nginx',
                            content: (
                                <>
                                    <p>
                                        Set <code>client_max_body_size</code> to at least <code>4m</code> (recommended{' '}
                                        <code>16m</code>) so resumable upload chunks are never rejected with HTTP 413.
                                    </p>
                                    <DocCode label="/etc/nginx/sites-available/skrin.conf">{nginxConfig}</DocCode>
                                </>
                            ),
                        },
                        {
                            id: 'traefik',
                            label: 'Traefik',
                            content: (
                                <>
                                    <p>
                                        Add these labels to your <code>skrin</code> service in <code>compose.yaml</code>{' '}
                                        and include Traefik&apos;s Docker network IP/CIDR in{' '}
                                        <code>TRUSTED_PROXIES</code>.
                                    </p>
                                    <DocCode label="compose.yaml labels">{traefikConfig}</DocCode>
                                </>
                            ),
                        },
                    ]}
                />

                <DocHeading id="verifying">Verifying your setup</DocHeading>
                <ol>
                    <li>
                        Open <code>https://skrin.example.com/up</code> and confirm it returns HTTP 200.
                    </li>
                    <li>
                        Inspect <code>https://skrin.example.com/install</code> (or <strong>Devices</strong>) and verify
                        it prints <code>https://</code> URLs.
                    </li>
                    <li>
                        Upload a file larger than 5 MiB in the browser to confirm chunked <code>tus</code> uploads pass
                        through cleanly.
                    </li>
                </ol>
            </>
        ),
    },
    {
        slug: 'setup/remote-access',
        section: 'Setup',
        navTitle: 'Remote access & Tailscale',
        title: 'Remote access & Tailscale',
        description:
            'Reach your Skrin server and sync your Mac away from home without public relays or third-party cloud servers.',
        keywords: ['tailscale', 'lan', 'remote', 'syncthing', 'relays', 'discovery', 'nat', 'public_shares', '22000'],
        headings: [
            { id: 'tailscale', title: 'Using Tailscale (recommended)', level: 2 },
            { id: 'direct-addresses', title: 'Overriding sync addresses', level: 2 },
            { id: 'share-notice', title: 'Public share link notice', level: 2 },
            { id: 'syncthing-network', title: 'Public discovery, relays, and NAT', level: 2 },
        ],
        content: (
            <>
                <p>
                    Skrin never routes your traffic through a vendor relay. As long as your laptop or phone can reach
                    your server — over your home Wi-Fi, Tailscale, WireGuard, or your own domain — syncing and browsing
                    work directly.
                </p>

                <DocHeading id="tailscale">Using Tailscale (recommended)</DocHeading>
                <p>
                    Tailscale lets your Mac and phone reach your home server from anywhere over an encrypted
                    peer-to-peer network without opening ports on your router.
                </p>
                <ol>
                    <li>Install Tailscale on your server and on each device that should access Skrin.</li>
                    <li>
                        Confirm port <code>22000/tcp</code> and <code>22000/udp</code> are reachable on your
                        server&apos;s Tailscale IP or MagicDNS name.
                    </li>
                    <li>
                        Optionally expose the web interface with HTTPS using <code>tailscale serve</code> (or your own
                        reverse proxy) and set <code>APP_URL</code> to that URL.
                    </li>
                </ol>
                <DocAside variant="tip">
                    <p>
                        When a Mac pairs with Skrin, the server automatically gives it direct dial addresses (
                        <code>tcp://&lt;host&gt;:22000</code> and <code>quic://&lt;host&gt;:22000</code>) based on the
                        hostname the Mac used to reach Skrin. If you paired via your Tailscale hostname, it connects
                        over Tailscale automatically.
                    </p>
                </DocAside>

                <DocHeading id="direct-addresses">Overriding sync addresses</DocHeading>
                <p>
                    If your web UI sits on a hostname that should not be used for direct Syncthing traffic (for example,
                    a CDN or reverse proxy host that only forwards HTTP), set <code>SKRIN_SYNCTHING_ADDRESSES</code> to
                    a comma-separated list of direct endpoints:
                </p>
                <DocCode label=".env / compose environment">{`SKRIN_SYNCTHING_ADDRESSES=tcp://skrin.ts.net:22000,quic://skrin.ts.net:22000`}</DocCode>
                <p>
                    Skrin falls back to <code>APP_URL</code> when deriving addresses if the request host is unavailable.
                </p>

                <DocHeading id="share-notice">Public share link notice</DocHeading>
                <p>
                    <code>SKRIN_PUBLIC_SHARES</code> controls the UI message shown on share dialogs and public share
                    pages:
                </p>
                <ul>
                    <li>
                        <code>false</code> (default): shows a calm &ldquo;home network or Tailscale&rdquo; notice so
                        people know recipients need network access. It does <strong>not</strong> disable{' '}
                        <code>/s/{'{slug}'}</code> links.
                    </li>
                    <li>
                        <code>true</code>: hides that notice when your server is reachable from the public internet.
                    </li>
                </ul>

                <DocHeading id="syncthing-network">Public discovery, relays, and NAT</DocHeading>
                <p>On both the server and paired Macs, Skrin enforces privacy-first Syncthing settings:</p>
                <ul>
                    <li>
                        <strong>Local LAN discovery:</strong> always on (<code>localAnnounceEnabled: true</code>).
                    </li>
                    <li>
                        <strong>Anonymous usage reporting:</strong> permanently off (<code>urAccepted: -1</code>).
                    </li>
                    <li>
                        <strong>Global discovery, public relays, and UPnP/NAT-PMP:</strong> off by default.
                    </li>
                </ul>
                <p>
                    If you want Syncthing&apos;s public helpers enabled (for example, to sync a Mac on a restrictive
                    hotel network without Tailscale), opt in explicitly with environment variables:
                </p>
                <DocCode label="compose.yaml environment">{`SKRIN_SYNCTHING_GLOBAL_DISCOVERY: 'true'
SKRIN_SYNCTHING_RELAYS: 'true'
SKRIN_SYNCTHING_NAT: 'true'`}</DocCode>
                <p>Skrin automatically advertises those options to paired Macs during sync reconciliation.</p>
            </>
        ),
    },
    {
        slug: 'setup/environment-variables',
        section: 'Setup',
        navTitle: 'Environment variables',
        title: 'Environment variables',
        description: 'Complete reference of every environment variable supported by Skrin.',
        keywords: [
            'env',
            'configuration',
            'config',
            'variables',
            'APP_URL',
            'TRUSTED_PROXIES',
            'SKRIN_DATA_DIR',
            'SKRIN_STATE_DIR',
            'SKRIN_MAX_UPLOAD_SIZE',
            'OIDC',
        ],
        headings: [
            { id: 'core', title: 'Core & reverse proxy', level: 2 },
            { id: 'storage', title: 'Storage, uploads & backups', level: 2 },
            { id: 'sync', title: 'Sync engine (Syncthing)', level: 2 },
            { id: 'oidc', title: 'Single sign-on (OIDC)', level: 2 },
            { id: 'mac-releases', title: 'Mac releases', level: 2 },
            { id: 'logging', title: 'Logging', level: 2 },
        ],
        content: (
            <>
                <p>
                    All environment variables are optional except <code>APP_URL</code> (and <code>TRUSTED_PROXIES</code>{' '}
                    when running behind a reverse proxy). See <code>.env.example</code> in the repository for a starter
                    template.
                </p>

                <DocHeading id="core">Core &amp; reverse proxy</DocHeading>
                <DocTable
                    headers={['Variable', 'Default', 'Description']}
                    rows={[
                        [<code key="n">APP_NAME</code>, <code>Skrin</code>, 'Application name.'],
                        [
                            <code key="u">APP_URL</code>,
                            <code>http://localhost:8000</code>,
                            'Canonical URL for redirects, reset links, OIDC callbacks, and default sync addresses.',
                        ],
                        [
                            <code key="k">APP_KEY</code>,
                            <DocBadge key="kb" tone="neutral">
                                Auto-generated
                            </DocBadge>,
                            'Encryption key. When blank, Skrin generates and saves app.key inside the state directory.',
                        ],
                        [
                            <code key="env">APP_ENV</code>,
                            <code>production</code>,
                            <>
                                Set to <code>production</code> in Docker. Outside production, <code>/design</code>{' '}
                                serves the component gallery.
                            </>,
                        ],
                        [
                            <code key="tp">TRUSTED_PROXIES</code>,
                            <DocBadge key="tpb" tone="neutral">
                                Empty
                            </DocBadge>,
                            'Comma-separated proxy IPs or CIDR ranges trusted for X-Forwarded-* headers.',
                        ],
                        [
                            <code key="ps">SKRIN_PUBLIC_SHARES</code>,
                            <code>false</code>,
                            'When false, shows a home-network/Tailscale notice on share pages and dialogs.',
                        ],
                        [
                            <code key="db">DATABASE_URL</code>,
                            <DocBadge key="dbb" tone="neutral">
                                skrin.sqlite in SKRIN_STATE_DIR
                            </DocBadge>,
                            'SQLite database path. Leave unset to keep it with the rest of the state, also when splitting storage.',
                        ],
                    ]}
                />

                <DocHeading id="storage">Storage, uploads &amp; backups</DocHeading>
                <DocTable
                    headers={['Variable', 'Default', 'Description']}
                    rows={[
                        [
                            <code key="dd">SKRIN_DATA_DIR</code>,
                            <code>/data</code>,
                            'Root folder holding plain user and shared folders on disk.',
                        ],
                        [
                            <code key="sd">SKRIN_STATE_DIR</code>,
                            <DocBadge key="sdb" tone="neutral">
                                SKRIN_DATA_DIR
                            </DocBadge>,
                            'Optional fast local path for app.key, skrin.sqlite, .backups/, .skrin-syncthing/, and .skrin-thumbs/.',
                        ],
                        [
                            <code key="mu">SKRIN_MAX_UPLOAD_SIZE</code>,
                            <code>10G</code>,
                            'Maximum single file size for browser and drop-link uploads (supports K, M, G, T, e.g. 500M, 20GiB).',
                        ],
                        [
                            <code key="mf">SKRIN_MIN_FREE_SPACE</code>,
                            <code>512M</code>,
                            'Minimum free space reserved on the files disk when accepting uploads.',
                        ],
                        [
                            <code key="bk">SKRIN_DATABASE_BACKUPS</code>,
                            <code>true</code>,
                            'Runs a daily verified SQLite backup to .backups/skrin.sqlite. Set false if handled externally.',
                        ],
                        [
                            <code key="uc">SKRIN_UPDATE_CHECKS</code>,
                            <code>true</code>,
                            'Asks GitHub once a day for a newer release, and shows it under Admin → Server.',
                        ],
                    ]}
                />

                <DocHeading id="sync">Sync engine (Syncthing)</DocHeading>
                <DocTable
                    headers={['Variable', 'Default', 'Description']}
                    rows={[
                        [
                            <code key="sb">SKRIN_SYNCTHING_BIN</code>,
                            <code>/usr/bin/syncthing</code>,
                            'Path to the Syncthing binary supervised by box. Leave empty during web-only development.',
                        ],
                        [
                            <code key="su">SKRIN_SYNCTHING_URL</code>,
                            <code>http://127.0.0.1:8384</code>,
                            'Local Syncthing REST API URL.',
                        ],
                        [
                            <code key="sk">SKRIN_SYNCTHING_API_KEY</code>,
                            <DocBadge key="skb" tone="neutral">
                                Auto-managed
                            </DocBadge>,
                            'API key override for an externally managed Syncthing instance.',
                        ],
                        [
                            <code key="sa">SKRIN_SYNCTHING_ADDRESSES</code>,
                            <DocBadge key="sab" tone="neutral">
                                Derived
                            </DocBadge>,
                            'Comma-separated direct dial addresses advertised to Macs (e.g. tcp://skrin.local:22000,quic://skrin.local:22000).',
                        ],
                        [
                            <code key="gd">SKRIN_SYNCTHING_GLOBAL_DISCOVERY</code>,
                            <code>false</code>,
                            'Enable Syncthing public global discovery servers.',
                        ],
                        [
                            <code key="rl">SKRIN_SYNCTHING_RELAYS</code>,
                            <code>false</code>,
                            'Enable Syncthing public relay servers.',
                        ],
                        [
                            <code key="nt">SKRIN_SYNCTHING_NAT</code>,
                            <code>false</code>,
                            'Enable UPnP / NAT-PMP port mapping.',
                        ],
                    ]}
                />

                <DocHeading id="oidc">Single sign-on (OIDC)</DocHeading>
                <p>
                    You can also configure single sign-on directly in the UI under <strong>Admin → Server</strong>. See{' '}
                    <a href={docHref('configuration/oidc')}>Single sign-on (Pocket ID &amp; OIDC)</a>.
                </p>
                <DocTable
                    headers={['Variable', 'Default', 'Description']}
                    rows={[
                        [
                            <code key="op">OIDC_PROVIDER_NAME</code>,
                            <code>Single sign-on</code>,
                            'Label shown on the sign-in button (e.g. Pocket ID).',
                        ],
                        [
                            <code key="oi">OIDC_ISSUER_URL</code>,
                            <DocBadge key="oib" tone="neutral">
                                Empty
                            </DocBadge>,
                            'Provider issuer URL used for OIDC discovery.',
                        ],
                        [
                            <code key="oc">OIDC_CLIENT_ID</code>,
                            <DocBadge key="ocb" tone="neutral">
                                Empty
                            </DocBadge>,
                            'OAuth client ID.',
                        ],
                        [
                            <code key="os">OIDC_CLIENT_SECRET</code>,
                            <DocBadge key="osb" tone="neutral">
                                Empty
                            </DocBadge>,
                            'OAuth client secret.',
                        ],
                        [
                            <code key="or">OIDC_REDIRECT_URI</code>,
                            <DocBadge key="orb" tone="neutral">
                                APP_URL callback
                            </DocBadge>,
                            <>
                                Defaults to <code>&lt;APP_URL&gt;/auth/oidc/callback</code>.
                            </>,
                        ],
                        [
                            <code key="oa">OIDC_ALLOW_SIGNUP</code>,
                            <code>true</code>,
                            'Allow new accounts to be created automatically on first SSO sign-in.',
                        ],
                        [
                            <code key="osc">OIDC_SCOPES</code>,
                            <code>openid profile email</code>,
                            'Optional custom scope list.',
                        ],
                        [
                            <code key="om">OIDC_AUTHORIZE_URL / OIDC_TOKEN_URL / OIDC_USERINFO_URL</code>,
                            <DocBadge key="omb" tone="neutral">
                                Discovered
                            </DocBadge>,
                            'Optional manual endpoint overrides when discovery is unavailable.',
                        ],
                    ]}
                />

                <DocHeading id="mac-releases">Mac releases</DocHeading>
                <DocTable
                    headers={['Variable', 'Default', 'Description']}
                    rows={[
                        [
                            <code key="mr">SKRIN_MAC_RELEASES</code>,
                            <code>https://github.com/erca-labs/skrin/releases/latest/download</code>,
                            'Address serving Skrin.dmg, Skrin.zip, and appcast.xml. Empty shows build instructions instead.',
                        ],
                        [
                            <code key="ad">SKRIN_AGENT_DIST</code>,
                            <code>dist</code>,
                            'Optional override path for bundled agent binaries served at /downloads/agent/{os}/{arch}.',
                        ],
                    ]}
                />

                <DocHeading id="logging">Logging</DocHeading>
                <DocTable
                    headers={['Variable', 'Default', 'Description']}
                    rows={[
                        [<code key="lc">LOG_CHANNEL</code>, <code>stderr</code>, 'Where logs are written.'],
                        [
                            <code key="ll">LOG_LEVEL</code>,
                            <code>info</code>,
                            'Minimum log level. Avoid enabling framework request URL debug logs so secret tokens are never logged.',
                        ],
                        [
                            <code key="lf">LOG_FORMAT</code>,
                            <DocBadge key="lfb" tone="neutral">
                                text
                            </DocBadge>,
                            'Set to json for structured log lines with level and searchable fields.',
                        ],
                    ]}
                />
            </>
        ),
    },
];
