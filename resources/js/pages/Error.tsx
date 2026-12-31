import { Link } from '@inertiajs/react';
import type { ReactNode } from 'react';

import { Button } from '@/components/ui/button';
import { PlainLayout } from '@/layouts/PlainLayout';

interface Props {
    error: {
        status: number;
        message: string;
    };
}

interface Explanation {
    title: string;
    hint: string;
    /** Whether opening the same page again can help. */
    reload?: boolean;
}

function explain(status: number, message: string): Explanation {
    if (status === 404) {
        return {
            title: 'This page doesn’t exist',
            hint: 'The link may have expired, or the file may have been moved or deleted.',
        };
    }
    if (status === 403) {
        return { title: 'You don’t have access to this', hint: 'Ask the person who owns it to share it with you.' };
    }
    if (status === 419) {
        return { title: 'This page was open for too long', hint: 'Reload it, and do the same again.', reload: true };
    }
    if (status === 429) {
        return { title: 'Too many tries in a row', hint: 'Wait a few minutes, then reload the page.', reload: true };
    }
    if (status >= 500) {
        return {
            title: 'The server couldn’t open this page',
            hint: 'Wait a moment, then reload. If it keeps happening, tell the person who runs the server.',
            reload: true,
        };
    }

    return { title: message, hint: 'Go back and try again.' };
}

export default function Error({ error }: Props) {
    const { title, hint, reload } = explain(error.status, error.message);

    return (
        <>
            <div className="grid gap-1">
                <h1>{title}</h1>
                <p className="text-sm text-muted-foreground">{hint}</p>
            </div>
            <div className="grid gap-2.5">
                {reload && <Button onClick={() => window.location.reload()}>Reload page</Button>}
                <Button asChild variant="outline">
                    <Link href="/">Go to Folders</Link>
                </Button>
            </div>
        </>
    );
}

Error.layout = (page: ReactNode) => <PlainLayout>{page}</PlainLayout>;
