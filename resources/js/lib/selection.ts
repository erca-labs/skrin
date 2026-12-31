import { useCallback, useRef, useState } from 'react';

export interface Selection {
    selected: ReadonlySet<string>;
    /** Picks or unpicks one key. With range, it picks every key from the last one touched to this one. */
    toggle: (key: string, order: readonly string[], range?: boolean) => void;
    replace: (keys: Iterable<string>) => void;
    clear: () => void;
}

/** Tracks which items of a list are picked, keyed by a stable id such as a path. */
export function useSelection(): Selection {
    const [selected, setSelected] = useState<ReadonlySet<string>>(() => new Set());
    const anchorRef = useRef<string | null>(null);

    const toggle = useCallback((key: string, order: readonly string[], range = false) => {
        const anchor = anchorRef.current;
        const from = anchor === null ? -1 : order.indexOf(anchor);
        const to = order.indexOf(key);
        const isRange = range && anchor !== null && from !== -1 && to !== -1;
        setSelected((prev) => {
            const next = new Set(prev);
            if (isRange) {
                // A range follows the anchor: it picks the run when the anchor is picked, and unpicks it otherwise.
                const pick = prev.has(anchor);
                for (let i = Math.min(from, to); i <= Math.max(from, to); i++) {
                    if (pick) {
                        next.add(order[i]);
                    } else {
                        next.delete(order[i]);
                    }
                }
            } else if (next.has(key)) {
                next.delete(key);
            } else {
                next.add(key);
            }

            return next;
        });
        if (!isRange) {
            anchorRef.current = key;
        }
    }, []);

    const replace = useCallback((keys: Iterable<string>) => {
        anchorRef.current = null;
        setSelected(new Set(keys));
    }, []);

    const clear = useCallback(() => {
        anchorRef.current = null;
        setSelected(new Set());
    }, []);

    return { selected, toggle, replace, clear };
}
