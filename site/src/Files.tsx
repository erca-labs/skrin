import { type CSSProperties, useId } from 'react';

type Kind = 'folder' | 'pdf' | 'text' | 'sheet' | 'picture';

interface File {
    kind: Kind;
    /** Where it is, in percent of the area it drifts in. */
    at: readonly [x: number, y: number];
    /** Its width in pixels. */
    size: number;
    tilt: number;
    /** How far away it is: farther is more blurred. */
    far?: boolean;
}

/** The small drawing that says what kind of file it is, and its colour. The same as in the app's FileGlyph. */
const drawings = {
    pdf: ['#d5566a', 'M9.5 17h13M9.5 21h13M9.5 25h13M9.5 29h7'],
    text: ['#3b7de0', 'M9.5 17h13M9.5 21h13M9.5 25h13M9.5 29h7'],
    sheet: ['#23936b', 'M9.5 18.5h13v11h-13zM9.5 22.2h13M9.5 25.9h13M14 18.5v11'],
    picture: [
        '#2a8fb0',
        'M11 17.5h10a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H11a2 2 0 0 1-2-2v-8a2 2 0 0 1 2-2zM9.5 27.5l4-4 3 3 1.8-1.8 4.2 3.8M18.6 21h.01',
    ],
} as const;

/** The folder and the files that the app shows, as large pictures. */
function Picture({ kind }: { kind: Kind }) {
    const id = useId();
    const back = `${id}-back`;
    const front = `${id}-front`;

    if (kind === 'folder') {
        return (
            <svg viewBox="0 0 40 32">
                <linearGradient id={back} x1="0" y1="0" x2="0" y2="1">
                    <stop stopColor="#4d97ee" />
                    <stop offset="1" stopColor="#2a6fd2" />
                </linearGradient>
                <linearGradient id={front} x1="0" y1="0" x2="0" y2="1">
                    <stop stopColor="#a5d0ff" />
                    <stop offset="1" stopColor="#5b9ff0" />
                </linearGradient>
                <path
                    fill={`url(#${back})`}
                    d="M1 5.5A4 4 0 0 1 5 1.5h8.6a4 4 0 0 1 2.7 1l1.9 1.8a4 4 0 0 0 2.7 1H35a4 4 0 0 1 4 4V20H1z"
                />
                <path
                    fill={`url(#${front})`}
                    d="M1 11.2c0-1 .9-1.7 1.9-1.5 11 2.3 23.2 2.3 34.2 0 1-.2 1.9.5 1.9 1.5v15.3a4 4 0 0 1-4 4H5a4 4 0 0 1-4-4z"
                />
                <path
                    fill="none"
                    stroke="#fff"
                    strokeOpacity=".7"
                    strokeWidth=".4"
                    d="M1.4 11.3c0-.8.7-1.3 1.5-1.2 11 2.3 23.2 2.3 34.2 0 .8-.1 1.5.4 1.5 1.2"
                />
            </svg>
        );
    }

    const [color, drawing] = drawings[kind];

    return (
        <svg viewBox="0 0 32 39">
            <linearGradient id={front} x1="0" y1="0" x2="0" y2="1">
                <stop className="paper-from" />
                <stop offset="1" className="paper-to" />
            </linearGradient>
            <path
                fill={`url(#${front})`}
                d="M6 1h13.8a4 4 0 0 1 2.8 1.2l6.2 6.2a4 4 0 0 1 1.2 2.8V33a5 5 0 0 1-5 5H7a5 5 0 0 1-5-5V5a4 4 0 0 1 4-4z"
            />
            <path className="fold" d="M20.5 1.3V7a3.5 3.5 0 0 0 3.5 3.5h5.7z" />
            <path
                fill="none"
                stroke={color}
                strokeWidth="1.7"
                strokeLinecap="round"
                strokeLinejoin="round"
                d={drawing}
            />
        </svg>
    );
}

/** Files drifting slowly behind what's on the page. */
export function Files({ files }: { files: readonly File[] }) {
    return (
        <div className="files" aria-hidden="true">
            {files.map(({ kind, at, size, tilt, far }, index) => (
                <span
                    key={at.join()}
                    className={far ? 'file far' : 'file'}
                    style={
                        {
                            left: `${at[0]}%`,
                            top: `${at[1]}%`,
                            width: size,
                            rotate: `${tilt}deg`,
                            '--time': `${11 + ((index * 5) % 9)}s`,
                            '--wait': `${-index * 3.7}s`,
                        } as CSSProperties
                    }
                >
                    <Picture kind={kind} />
                </span>
            ))}
        </div>
    );
}
