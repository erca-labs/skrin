import './site.css';

import { docHref } from './docs/path';
import { Anywhere } from './Anywhere';
import { Files } from './Files';
import { Install } from './Install';
import { Mac } from './Mac';
import { Mark } from './Mark';
import deskDark from './pictures/desk-dark.webp';
import deskLight from './pictures/desk-light.webp';
import phoneDark from './pictures/phone-dark.webp';
import phoneLight from './pictures/phone-light.webp';
import { Rain } from './Rain';
import { Restore } from './Restore';
import { Shot } from './Shot';

const questions = [
    [
        'Which devices does it work on?',
        'The laptop app is for Mac, and Windows is coming soon. Phones and other computers use the browser. Skrin doesn’t upload photos from your phone by itself.',
    ],
    [
        'Does it work away from home?',
        'Yes, when your devices can reach your server, for example with Tailscale or your own domain. Nothing passes through a service of ours.',
    ],
    [
        'Are my files encrypted?',
        'Syncing is encrypted on the way. On your server they are ordinary files, so use an encrypted disk if you need that.',
    ],
    [
        'Is it a backup?',
        'It’s a second copy that remembers 30 days. Back up the server too: everything is in one folder.',
    ],
    ['What if two people change the same file?', 'Skrin keeps both versions, and you choose which one to use.'],
    ['Can my family use it too?', 'Yes. Everyone gets their own account, and sees only what you share.'],
    [
        'Can I send a link to somebody without an account?',
        'Yes, with a password and an end date if you like. They need to be able to reach your server.',
    ],
    [
        'What does the syncing?',
        'Syncthing, which is built in. Skrin sets it up for you, and adds the browser, accounts, sharing and Trash.',
    ],
    [
        'What if I stop using it?',
        'You keep everything. Your files are ordinary files in ordinary folders, on the laptop and on the server.',
    ],
] as const;

const inHero = [
    { kind: 'pdf', at: [5, 9], size: 84, tilt: -14 },
    { kind: 'picture', at: [-1, 38], size: 98, tilt: 9 },
    { kind: 'folder', at: [5, 74], size: 112, tilt: -8, far: true },
    { kind: 'folder', at: [89, 13], size: 132, tilt: 10 },
    { kind: 'sheet', at: [94, 42], size: 92, tilt: 13 },
    { kind: 'text', at: [89, 80], size: 84, tilt: -11, far: true },
] as const;

export function Page() {
    return (
        <>
            <div className="hero">
                <Files files={inHero} />
                <header className="top">
                    <span className="wordmark" translate="no">
                        <Mark />
                        skrin
                    </span>
                    <nav className="top-nav" aria-label="Primary">
                        <a href="#how">How it works</a>
                        <a href={docHref('introduction')}>Docs</a>
                    </nav>
                </header>
                <div className="intro">
                    <h1>
                        Private, <span>self-hosted</span> <span>file sync.</span>
                    </h1>
                    <p>Your folders, on your own server and all your devices.</p>
                    <a className="button" href="#install">
                        Run it on your server
                    </a>
                </div>
                <div className="shots">
                    <Shot
                        className="desk"
                        light={deskLight}
                        dark={deskDark}
                        size={[2120, 1473]}
                        alt="Skrin on a computer, with a folder of documents open"
                        lazy={false}
                    />
                    <Shot
                        className="phone"
                        light={phoneLight}
                        dark={phoneDark}
                        size={[900, 1948]}
                        alt="The same folder on a phone"
                        lazy={false}
                    />
                </div>
            </div>

            <main>
                <section className="folders" id="how">
                    <h2>Keep your folders where they are.</h2>
                    <p>
                        Pick the ones you already have on your Mac. Skrin copies them to your server and keeps both in
                        sync. Windows is coming soon.
                    </p>
                    <Mac />
                </section>

                <Restore />

                <section className="anywhere">
                    <h2>Open your files anywhere.</h2>
                    <p>All you need is a browser.</p>
                    <Anywhere />
                </section>

                <section className="promise">
                    <h2>
                        No office suite. <span>Ever.</span>
                    </h2>
                    <p>Skrin looks after your files. That’s all.</p>
                    <Rain />
                </section>

                <div className="box">
                    <Install />
                </div>

                <section className="questions">
                    <h2>Good to know</h2>
                    {questions.map(([question, answer]) => (
                        <details key={question}>
                            <summary>{question}</summary>
                            <p>{answer}</p>
                        </details>
                    ))}
                </section>
            </main>

            <footer>
                <span className="wordmark" translate="no">
                    <Mark />
                    skrin
                </span>
                <p>
                    Free and open source, AGPL-3.0 · <a href={docHref('introduction')}>Documentation</a>
                </p>
            </footer>
        </>
    );
}
