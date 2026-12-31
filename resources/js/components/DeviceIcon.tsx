import { useId } from 'react';

interface Props {
    kind?: 'laptop' | 'phone';
    /** Lights up the screen of a device that is connected or in use. The words beside it say so too. */
    on?: boolean;
}

/** A computer or phone in a list, drawn like the folders and files and as large as they are. */
export function DeviceIcon({ kind = 'laptop', on = false }: Props) {
    const id = useId();
    const body = `url(#${id}-body)`;
    const screen = on ? `url(#${id}-screen)` : 'var(--screen-off)';

    return (
        <span aria-hidden="true" className="flex size-9 shrink-0 items-center justify-center md:size-7">
            <svg
                viewBox={kind === 'laptop' ? '0 0 40 30' : '0 0 24 38'}
                className={`shrink-0 drop-shadow-paper ${kind === 'laptop' ? 'w-[94%]' : 'h-[92%]'}`}
            >
                <defs>
                    <linearGradient id={`${id}-body`} x1="0" y1="0" x2="0" y2="1">
                        <stop stopColor="var(--paper-from)" />
                        <stop offset="1" stopColor="var(--paper-to)" />
                    </linearGradient>
                    <linearGradient id={`${id}-screen`} x1="0" y1="0" x2="0" y2="1">
                        <stop stopColor="var(--folder-front-from)" />
                        <stop offset="1" stopColor="var(--folder-front-to)" />
                    </linearGradient>
                </defs>
                {kind === 'laptop' ? (
                    <>
                        <g fill={body} stroke="var(--paper-edge)" strokeWidth=".8">
                            <rect x="5.5" y="2" width="29" height="20.5" rx="3.2" />
                            <path d="M1.5 22.5h37v1.3a3.7 3.7 0 0 1-3.7 3.7H5.2a3.7 3.7 0 0 1-3.7-3.7z" />
                        </g>
                        <rect x="8" y="4.5" width="24" height="15.5" rx="1.4" fill={screen} />
                    </>
                ) : (
                    <>
                        <rect
                            x="2"
                            y="1.5"
                            width="20"
                            height="35"
                            rx="4.8"
                            fill={body}
                            stroke="var(--paper-edge)"
                            strokeWidth=".8"
                        />
                        <rect x="4.4" y="3.9" width="15.2" height="30.2" rx="2.7" fill={screen} />
                    </>
                )}
            </svg>
        </span>
    );
}
