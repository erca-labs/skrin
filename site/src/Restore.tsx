import { useRef } from 'react';

import { Finger, type Press } from './Finger';
import { type Frame, Phone } from './Phone';
import dark1 from './pictures/restore-1-dark.webp';
import light1 from './pictures/restore-1-light.webp';
import dark2 from './pictures/restore-2-dark.webp';
import light2 from './pictures/restore-2-light.webp';
import dark3 from './pictures/restore-3-dark.webp';
import light3 from './pictures/restore-3-light.webp';
import dark4 from './pictures/restore-4-dark.webp';
import light4 from './pictures/restore-4-light.webp';
import dark5 from './pictures/restore-5-dark.webp';
import light5 from './pictures/restore-5-light.webp';
import dark6 from './pictures/restore-6-dark.webp';
import light6 from './pictures/restore-6-light.webp';
import dark7 from './pictures/restore-7-dark.webp';
import light7 from './pictures/restore-7-light.webp';
import { useSteps } from './useSteps';

const frames: readonly Frame[] = [
    { light: light1, dark: dark1, alt: 'Documents on a phone. One of the files is Letter from grandpa.pdf' },
    { light: light2, dark: dark2, alt: 'The letter is open, with buttons to preview, download and share it' },
    { light: light3, dark: dark3, alt: 'The menu for the letter, with Move to Trash' },
    { light: light4, dark: dark4, alt: 'Documents says: Moved Letter from grandpa.pdf to Trash' },
    { light: light5, dark: dark5, alt: 'Trash. At the top is Letter from grandpa.pdf' },
    { light: light6, dark: dark6, alt: 'The menu for the letter, with Restore' },
    { light: light7, dark: dark7, alt: 'Trash, now without the letter' },
];

interface Step {
    frame: number;
    /** What happens, in words. */
    says: string;
    /** Milliseconds before the next step. */
    time: number;
    press?: Press;
}

const deleting = 'You delete a letter.';
const deleted = 'It moves to Trash.';
const restoring = 'You press Restore.';
const restored = 'It’s back where it was.';

const steps: readonly Step[] = [
    { frame: 0, says: deleting, time: 1300 },
    { frame: 0, says: deleting, time: 550, press: [40.2, 56.4] },
    { frame: 1, says: deleting, time: 800 },
    { frame: 1, says: deleting, time: 550, press: [83.1, 75.2] },
    { frame: 2, says: deleting, time: 800 },
    { frame: 2, says: deleting, time: 550, press: [68.2, 93.4] },
    { frame: 3, says: deleted, time: 1900 },
    { frame: 4, says: deleted, time: 1500 },
    { frame: 4, says: restoring, time: 550, press: [92.8, 21.5] },
    { frame: 5, says: restoring, time: 1000 },
    { frame: 5, says: restoring, time: 550, press: [72.3, 27.2] },
    { frame: 6, says: restored, time: 1500 },
    { frame: 0, says: restored, time: 2800 },
];

/** Shows, over and over while it's on the screen, how a deleted file comes back. */
export function Restore() {
    const scene = useRef<HTMLDivElement>(null);
    const step = useSteps(scene, steps);
    const { frame, says, press } = steps[step];

    return (
        <section className="pair" ref={scene}>
            <div>
                <h2>Nothing gets lost.</h2>
                <p>Deleted or replaced the wrong file? Get it back within 30 days.</p>
                <p key={says} className="says" aria-hidden="true">
                    {says}
                </p>
            </div>
            <Phone frames={frames} shown={frame}>
                {step === steps.length - 1 && <span className="found" aria-hidden="true" />}
                {press && <Finger key={press.join()} at={press} />}
            </Phone>
        </section>
    );
}
