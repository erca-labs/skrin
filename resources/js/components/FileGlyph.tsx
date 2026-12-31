import { type ReactNode, useId } from 'react';

import { cn } from '@/lib/utils';

interface Kind {
    /** What the kind is called in a sentence. */
    label: string;
    color: string;
    drawing: ReactNode;
}

const lines = <path d="M9.5 17h13M9.5 21h13M9.5 25h13M9.5 29h7" />;

const kinds: [Kind, string][] = [
    [
        {
            label: 'Spreadsheet',
            color: 'var(--kind-sheet)',
            drawing: <path d="M9.5 18.5h13v11h-13zM9.5 22.2h13M9.5 25.9h13M14 18.5v11" />,
        },
        'xls xlsx csv numbers ods',
    ],
    [{ label: 'PDF', color: 'var(--kind-pdf)', drawing: lines }, 'pdf'],
    [{ label: 'Document', color: 'var(--kind-document)', drawing: lines }, 'doc docx pages odt rtf'],
    [{ label: 'Text file', color: 'var(--kind-text)', drawing: lines }, 'txt log'],
    [
        {
            label: 'Text file',
            color: 'var(--kind-text)',
            drawing: <path d="m13 17.5-1.6 12M20 17.5l-1.6 12M9.5 21.5h13M9 26h13" />,
        },
        'md markdown',
    ],
    [
        {
            label: 'Archive',
            color: 'var(--kind-archive)',
            drawing: (
                <>
                    <path d="M16 5v2.2M16 10v2.2M16 15v2.2" />
                    <rect x="13.2" y="20.5" width="5.6" height="8" rx="2" />
                </>
            ),
        },
        'zip tar gz 7z rar',
    ],
    [
        {
            label: 'Code',
            color: 'var(--kind-code)',
            drawing: (
                <path d="M12.5 17.5c-2.5 0-1 5.5-3.5 6 2.5.5 1 6 3.5 6M19.5 17.5c2.5 0 1 5.5 3.5 6-2.5.5-1 6-3.5 6" />
            ),
        },
        'json yaml yml toml xml html css js ts',
    ],
    [
        {
            label: 'Key file',
            color: 'var(--kind-code)',
            drawing: (
                <>
                    <rect x="10" y="22" width="12" height="8.5" rx="2" />
                    <path d="M12.7 22v-2.2a3.3 3.3 0 0 1 6.6 0V22" />
                </>
            ),
        },
        'kdbx pem key asc gpg',
    ],
    [
        {
            label: 'Picture',
            color: 'var(--kind-picture)',
            drawing: (
                <>
                    <rect x="9" y="17.5" width="14" height="12" rx="2" />
                    <path d="m9.5 27.5 4-4 3 3 1.8-1.8 4.2 3.8M18.6 21h.01" />
                </>
            ),
        },
        'jpg jpeg png gif webp heic heif avif svg tif tiff',
    ],
    [
        { label: 'Video', color: 'var(--kind-media)', drawing: <path d="M12.5 17.8v11.4l9-5.7z" /> },
        'mp4 mov m4v webm mkv avi',
    ],
    [
        {
            label: 'Audio',
            color: 'var(--kind-media)',
            drawing: (
                <>
                    <path d="M14.2 27V18.4l7-1.4v8.4" />
                    <circle cx="12" cy="27" r="2.2" />
                    <circle cx="19" cy="25.4" r="2.2" />
                </>
            ),
        },
        'mp3 m4a wav flac aac ogg oga opus',
    ],
];

const byExtension = new Map(
    kinds.flatMap(([kind, extensions]) => extensions.split(' ').map((extension) => [extension, kind] as const)),
);

function kindOf(name: string): Kind | undefined {
    return byExtension.get(name.split('.').pop()?.toLowerCase() ?? '');
}

/** What kind of file it is in words, such as "Spreadsheet". */
export function fileKindLabel(name: string): string {
    return kindOf(name)?.label ?? 'File';
}

/** A sheet of paper with a small drawing that says what kind of file it is. Unknown files are blank. */
export function FileGlyph({ name, className }: { name: string; className?: string }) {
    const paper = useId();
    const kind = kindOf(name);

    return (
        <svg viewBox="0 0 32 39" aria-hidden="true" className={cn('shrink-0 drop-shadow-paper', className)}>
            <defs>
                <linearGradient id={paper} x1="0" y1="0" x2="0" y2="1">
                    <stop stopColor="var(--paper-from)" />
                    <stop offset="1" stopColor="var(--paper-to)" />
                </linearGradient>
            </defs>
            <g stroke="var(--paper-edge)" strokeWidth=".7">
                <path
                    fill={`url(#${paper})`}
                    d="M6 1h13.8a4 4 0 0 1 2.8 1.2l6.2 6.2a4 4 0 0 1 1.2 2.8V33a5 5 0 0 1-5 5H7a5 5 0 0 1-5-5V5a4 4 0 0 1 4-4z"
                />
                <path fill="var(--paper-fold)" d="M20.5 1.3V7a3.5 3.5 0 0 0 3.5 3.5h5.7" />
            </g>
            {kind && (
                <g fill="none" stroke={kind.color} strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round">
                    {kind.drawing}
                </g>
            )}
        </svg>
    );
}
