import { useRef, useState } from 'react';

const compose = `services:
  skrin:
    image: ghcr.io/erca-labs/skrin:latest
    ports:
      - '8080:8080'
      - '22000:22000/tcp'
      - '22000:22000/udp'
    volumes:
      - ./data:/data
    restart: unless-stopped`;

const start = `mkdir data
sudo chown 10001:10001 data
docker compose up -d`;

function Code({ label, children }: { label: string; children: string }) {
    const [copied, setCopied] = useState(false);
    const code = useRef<HTMLPreElement>(null);

    async function copy() {
        try {
            await navigator.clipboard.writeText(children);
            setCopied(true);
            window.setTimeout(() => setCopied(false), 2000);
        } catch {
            // The browser said no. Select it, so it can be copied by hand.
            window.getSelection()?.selectAllChildren(code.current!);
        }
    }

    return (
        <div className="code">
            <div className="code-top">
                <span>{label}</span>
                <button type="button" aria-label={`Copy ${label}`} onClick={() => void copy()}>
                    <span aria-live="polite">{copied ? 'Copied' : 'Copy'}</span>
                </button>
            </div>
            <pre ref={code} tabIndex={0} aria-label={label}>
                {children}
            </pre>
        </div>
    );
}

export function Install() {
    return (
        <section className="install" id="install">
            <h2>Run it on your server.</h2>
            <p>One container. A NAS or an old computer is enough.</p>
            <Code label="compose.yaml">{compose}</Code>
            <Code label="Terminal">{start}</Code>
            <p>Then open port 8080 in a browser. Create your account, and get the Mac app under Devices.</p>
        </section>
    );
}
