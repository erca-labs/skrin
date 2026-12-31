import type { ReactNode } from 'react';

import { AppTile } from '@/components/AppTile';

/** Calm centred shell for setup, sign-in, and invite acceptance. */
export function PlainLayout({ children }: { children: ReactNode }) {
    return (
        <main className="mx-auto grid min-h-dvh w-full max-w-sm content-start gap-7 px-5 py-16 [--control-height:3rem] sm:content-center sm:[--control-height:2.75rem]">
            <AppTile className="size-21 justify-self-center" />
            <div className="grid gap-6 [&>div:has(>h1)]:text-center">{children}</div>
        </main>
    );
}
