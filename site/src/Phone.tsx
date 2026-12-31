import type { ReactNode } from 'react';

import { Shot } from './Shot';

export interface Frame {
    light: string;
    dark: string;
    alt: string;
}

interface Props {
    frames: readonly Frame[];
    /** The one that shows. */
    shown: number;
}

/** Real screenshots of the app on top of each other, one showing at a time. */
export function Frames({ frames, shown, size }: Props & { size: [width: number, height: number] }) {
    return (
        <div className="frames">
            {frames.map((frame, index) => (
                <Shot
                    key={frame.light}
                    className={index === shown ? 'frame on' : 'frame'}
                    light={frame.light}
                    dark={frame.dark}
                    size={size}
                    alt={index === shown ? frame.alt : ''}
                />
            ))}
        </div>
    );
}

export function Phone({ children, ...frames }: Props & { children?: ReactNode }) {
    return (
        <div className="phone-frame">
            <Frames {...frames} size={[720, 1558]} />
            {children}
        </div>
    );
}
