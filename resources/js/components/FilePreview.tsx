import { useEffect, useState } from 'react';

import { PreviewImage } from '@/components/PreviewImage';

/** How a file is shown in the browser. Empty when it can only be downloaded. */
export type PreviewKind = 'image' | 'pdf' | 'video' | 'audio' | 'text' | '';

interface Props {
    kind: PreviewKind;
    src: string;
    name: string;
}

/** What's in a file, as large as it needs to be. The page gives it a surface. */
export function FilePreview({ kind, src, name }: Props) {
    switch (kind) {
        case 'image':
            return <PreviewImage key={src} src={src} alt={name} className="max-h-[60dvh] rounded-md object-contain" />;
        case 'pdf':
            return <iframe title={name} src={src} className="h-[60dvh] w-full rounded-md bg-card" />;
        case 'video':
            return <video key={src} controls src={src} className="max-h-[60dvh] w-full rounded-md" />;
        case 'audio':
            return <AudioPreview key={src} src={src} name={name} />;
        case 'text':
            return <TextPreview key={src} src={src} name={name} />;
        default:
            return <NoPreview />;
    }
}

function NoPreview() {
    return <p className="text-sm text-muted-foreground">No preview for this file. Download it to open it.</p>;
}

function AudioPreview({ src, name }: Omit<Props, 'kind'>) {
    const [failed, setFailed] = useState(false);

    if (failed) {
        return <NoPreview />;
    }

    return (
        <audio
            controls
            preload="metadata"
            aria-label={name}
            src={src}
            className="w-full"
            onError={() => setFailed(true)}
        />
    );
}

type Text =
    | { state: 'loading' }
    | { state: 'failed' }
    | { state: 'unreadable' }
    | { state: 'shown'; text: string; cut: boolean };

/** Text and Markdown just as they're written. React shows it as text, so nothing in it can run. */
function TextPreview({ src, name }: Omit<Props, 'kind'>) {
    const [content, setContent] = useState<Text>({ state: 'loading' });

    useEffect(() => {
        const abort = new AbortController();
        void readText(src, abort.signal).then(
            (text) => !abort.signal.aborted && setContent(text),
            () => !abort.signal.aborted && setContent({ state: 'failed' }),
        );

        return () => abort.abort();
    }, [src]);

    if (content.state === 'loading') {
        return (
            <p role="status" className="text-sm text-muted-foreground">
                Opening…
            </p>
        );
    }
    if (content.state === 'failed') {
        return (
            <p role="alert" className="text-sm text-muted-foreground">
                Could not open this file. Check your connection and try again.
            </p>
        );
    }
    if (content.state === 'unreadable') {
        return <NoPreview />;
    }
    if (content.text === '') {
        return <p className="text-sm text-muted-foreground">This file is empty.</p>;
    }

    return (
        <div className="grid w-full gap-3 self-start">
            <div
                role="region"
                aria-label={name}
                // So the arrow keys can scroll it.
                tabIndex={0}
                dir="auto"
                className="max-h-[55dvh] overflow-auto rounded-md px-2 py-1 text-sm wrap-anywhere whitespace-pre-wrap"
            >
                {content.text}
            </div>
            {content.cut && (
                <p className="px-2 text-sm text-muted-foreground">
                    This is the first part of a long file. Download it to read the rest.
                </p>
            )}
        </div>
    );
}

async function readText(src: string, signal: AbortSignal): Promise<Text> {
    const res = await fetch(src, { signal, headers: { Accept: 'text/plain' } });
    if (res.status === 415) {
        return { state: 'unreadable' };
    }
    // Someone who was signed out gets the sign-in page instead.
    if (!res.ok || !res.headers.get('Content-Type')?.startsWith('text/plain')) {
        return { state: 'failed' };
    }

    return { state: 'shown', text: await res.text(), cut: res.headers.has('X-Preview-Cut') };
}
