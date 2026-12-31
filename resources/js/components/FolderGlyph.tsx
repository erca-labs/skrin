import { useId } from 'react';

import { cn } from '@/lib/utils';

/** Skrin's folder. Its front has the same curve as the mark. */
export function FolderGlyph({ className }: { className?: string }) {
    const id = useId();
    const back = `${id}-back`;
    const front = `${id}-front`;

    return (
        <svg viewBox="0 0 40 32" aria-hidden="true" className={cn('shrink-0', className)}>
            <defs>
                <linearGradient id={back} x1="0" y1="0" x2="0" y2="1">
                    <stop stopColor="var(--folder-back-from)" />
                    <stop offset="1" stopColor="var(--folder-back-to)" />
                </linearGradient>
                <linearGradient id={front} x1="0" y1="0" x2="0" y2="1">
                    <stop stopColor="var(--folder-front-from)" />
                    <stop offset="1" stopColor="var(--folder-front-to)" />
                </linearGradient>
            </defs>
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
                stroke="var(--folder-edge)"
                strokeWidth=".8"
                d="M1.4 11.3c0-.8.7-1.3 1.5-1.2 11 2.3 23.2 2.3 34.2 0 .8-.1 1.5.4 1.5 1.2"
            />
        </svg>
    );
}
