import type { ReactNode } from 'react';

import { RealtimeToastViewport } from '@/components/RealtimeToast';
import { Wordmark } from '@/components/Wordmark';

/** What someone with a share link sees: the same sheet as in the app, without the way into it. */
export function PublicLayout({ children }: { children: ReactNode }) {
    return (
        <div className="min-h-dvh bg-card md:bg-background md:px-6 md:py-14">
            <main className="mx-auto flex min-w-0 max-w-3xl flex-col gap-6 bg-card px-5 pt-4.5 pb-10 md:rounded-xl md:px-8 md:pt-6 md:pb-8 md:shadow-sheet">
                <Wordmark />
                {children}
            </main>
            <RealtimeToastViewport />
        </div>
    );
}
