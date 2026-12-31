import { useCallback, useSyncExternalStore } from 'react';

function watch(query: string): MediaQueryList | undefined {
    return typeof window.matchMedia === 'function' ? window.matchMedia(query) : undefined;
}

/** Whether the screen matches a media query now. For where the two layouts differ in more than style. */
export function useMediaQuery(query: string): boolean {
    const subscribe = useCallback(
        (onChange: () => void) => {
            const list = watch(query);
            list?.addEventListener('change', onChange);

            return () => list?.removeEventListener('change', onChange);
        },
        [query],
    );

    return useSyncExternalStore(subscribe, () => watch(query)?.matches ?? false);
}
