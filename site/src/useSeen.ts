import { type RefObject, useEffect, useState } from 'react';

/**
 * True while enough of the element is on the screen, from 0 to 1.
 * Never true for people who want less motion.
 */
export function useSeen(ref: RefObject<Element | null>, enough: number): boolean {
    const [seen, setSeen] = useState(false);

    useEffect(() => {
        if (!ref.current || window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
            return;
        }

        const observer = new IntersectionObserver(
            ([entry]) => {
                setSeen(entry.isIntersecting);
            },
            { threshold: enough },
        );
        observer.observe(ref.current);

        return () => observer.disconnect();
    }, [ref, enough]);

    return seen;
}
