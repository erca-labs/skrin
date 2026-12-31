import { type RefObject, useEffect, useState } from 'react';

import { useSeen } from './useSeen';

/**
 * Goes through the steps, over and over while the element is on the screen, and from the first one each time it comes
 * into view. For people who want less motion it stays on the last one.
 */
export function useSteps(ref: RefObject<Element | null>, steps: readonly { time: number }[]): number {
    const seen = useSeen(ref, 0.35);
    const [step, setStep] = useState(steps.length - 1);

    useEffect(() => {
        if (seen) {
            setStep(0);
        }
    }, [seen]);

    useEffect(() => {
        if (!seen) {
            return;
        }

        const timer = window.setTimeout(() => setStep((step + 1) % steps.length), steps[step].time);

        return () => window.clearTimeout(timer);
    }, [seen, step, steps]);

    return step;
}
