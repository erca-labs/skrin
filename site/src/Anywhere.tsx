import { Lock, MousePointer2 } from 'lucide-react';
import { useRef } from 'react';

import { Finger, type Press } from './Finger';
import { type Frame, Frames, Phone } from './Phone';
import dropDark1 from './pictures/drop-1-dark.webp';
import dropLight1 from './pictures/drop-1-light.webp';
import dropDark2 from './pictures/drop-2-dark.webp';
import dropLight2 from './pictures/drop-2-light.webp';
import dropDark3 from './pictures/drop-3-dark.webp';
import dropLight3 from './pictures/drop-3-light.webp';
import dropDark4 from './pictures/drop-4-dark.webp';
import dropLight4 from './pictures/drop-4-light.webp';
import lake from './pictures/lake.webp';
import openDark1 from './pictures/open-1-dark.webp';
import openLight1 from './pictures/open-1-light.webp';
import openDark2 from './pictures/open-2-dark.webp';
import openLight2 from './pictures/open-2-light.webp';
import openDark3 from './pictures/open-3-dark.webp';
import openLight3 from './pictures/open-3-light.webp';
import openDark4 from './pictures/open-4-dark.webp';
import openLight4 from './pictures/open-4-light.webp';
import { useSteps } from './useSteps';

const computer: readonly Frame[] = [
    { light: dropLight1, dark: dropDark1, alt: 'Photos from a cabin trip in a web browser' },
    { light: dropLight2, dark: dropDark2, alt: 'The browser says: Drop files or folders to upload' },
    { light: dropLight3, dark: dropDark3, alt: 'By the lake.jpg is being uploaded' },
    { light: dropLight4, dark: dropDark4, alt: 'By the lake.jpg is uploaded, and is there with the other photos' },
];

const phone: readonly Frame[] = [
    { light: openLight1, dark: openDark1, alt: 'All folders on a phone' },
    { light: openLight2, dark: openDark2, alt: 'The same photos on the phone, with By the lake.jpg' },
    {
        light: openLight3,
        dark: openDark3,
        alt: 'By the lake.jpg on the phone, with buttons to preview, download and share it',
    },
    { light: openLight4, dark: openDark4, alt: 'The photo By the lake.jpg on the phone' },
];

interface Step {
    computer: number;
    phone: number;
    /** Milliseconds before the next step. */
    time: number;
    drag?: boolean;
    press?: Press;
}

const steps: readonly Step[] = [
    { computer: 0, phone: 0, time: 1000 },
    { computer: 0, phone: 0, time: 750, drag: true },
    { computer: 1, phone: 0, time: 1350, drag: true },
    { computer: 2, phone: 0, time: 1700 },
    { computer: 3, phone: 0, time: 1300 },
    { computer: 3, phone: 0, time: 550, press: [35.4, 67] },
    { computer: 3, phone: 1, time: 1300 },
    { computer: 3, phone: 1, time: 550, press: [73.2, 42.1] },
    { computer: 3, phone: 2, time: 900 },
    { computer: 3, phone: 2, time: 550, press: [16.9, 75.2] },
    { computer: 3, phone: 3, time: 4500 },
];

/** A photo goes in through the browser on a computer, and is opened on a phone. */
export function Anywhere() {
    const scene = useRef<HTMLDivElement>(null);
    const now = steps[useSteps(scene, steps)];

    return (
        <div className="places" ref={scene}>
            <figure className="computer">
                <figcaption>Add a photo on your computer.</figcaption>
                <div className="window">
                    <div className="address" aria-hidden="true">
                        <Lock />
                        skrin.home
                    </div>
                    <Frames frames={computer} shown={now.computer} size={[1500, 1133]} />
                </div>
                <div className="lake" aria-hidden="true">
                    <img src={lake} width="240" height="161" alt="" loading="lazy" />
                    By the lake.jpg
                </div>
                {now.drag && (
                    <div className="lake dragged" aria-hidden="true">
                        <img src={lake} width="240" height="161" alt="" />
                        <MousePointer2 />
                    </div>
                )}
            </figure>
            <figure className="pocket">
                <figcaption>Open it on your phone.</figcaption>
                <Phone frames={phone} shown={now.phone}>
                    {now.press && <Finger key={now.press.join()} at={now.press} />}
                </Phone>
            </figure>
        </div>
    );
}
