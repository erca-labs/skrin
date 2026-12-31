import type { FailedItem } from '@/components/ActionResult';

/** Why the server sent nothing for a selection. */
export interface DownloadRefusal {
    message: string;
    failed: FailedItem[];
}

const couldNotStart: DownloadRefusal = {
    message: 'The download could not start. Reload the page and try again.',
    failed: [],
};

function isRefusal(value: unknown): value is DownloadRefusal {
    return (
        typeof value === 'object' &&
        value !== null &&
        typeof (value as DownloadRefusal).message === 'string' &&
        Array.isArray((value as DownloadRefusal).failed)
    );
}

/** Reads what the frame was sent instead of a download, if anything. */
export function readRefusal(frame: HTMLIFrameElement): DownloadRefusal | null {
    let doc: Document | null;
    try {
        doc = frame.contentDocument;
    } catch {
        return couldNotStart;
    }
    // A download leaves the frame on its first, empty page.
    if (!doc || doc.URL === 'about:blank') {
        return null;
    }
    try {
        const parsed: unknown = JSON.parse(doc.body?.textContent ?? '');
        if (isRefusal(parsed)) {
            return parsed;
        }
    } catch {
        // Not our answer, such as the sign-in page after the session ended.
    }

    return couldNotStart;
}

/**
 * Downloads the selected items with a plain form POST into a hidden frame, so the browser
 * saves the answer to disk as it arrives and the page itself stays as it is, selection and all.
 * When the server refuses, it answers in the frame instead, and onRefused gets its reasons.
 */
export function downloadSelection(
    folderId: number,
    dir: string,
    paths: string[],
    onRefused: (refusal: DownloadRefusal) => void,
): void {
    const name = `skrin-download-${Date.now()}-${Math.random().toString(36).slice(2)}`;
    const frame = document.createElement('iframe');
    frame.name = name;
    frame.hidden = true;
    frame.tabIndex = -1;
    frame.setAttribute('aria-hidden', 'true');
    const remove = window.setTimeout(() => frame.remove(), 60_000);
    frame.addEventListener('load', () => {
        const refusal = readRefusal(frame);
        if (refusal) {
            window.clearTimeout(remove);
            frame.remove();
            onRefused(refusal);
        }
    });
    document.body.append(frame);

    const form = document.createElement('form');
    form.method = 'POST';
    form.action = `/folders/${folderId}/download`;
    form.target = name;
    form.hidden = true;
    const field = (key: string, value: string) => {
        const input = document.createElement('input');
        input.type = 'hidden';
        input.name = key;
        input.value = value;
        form.append(input);
    };
    // Read each time, since the token changes when someone signs in again.
    field('_token', document.querySelector<HTMLMetaElement>('meta[name="csrf-token"]')?.content ?? '');
    field('dir', dir);
    for (const path of paths) {
        field('paths[]', path);
    }
    document.body.append(form);
    form.submit();
    form.remove();
}
