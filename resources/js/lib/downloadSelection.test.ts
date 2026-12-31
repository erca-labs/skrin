import { afterEach, expect, test, vi } from 'vitest';

import { downloadSelection, readRefusal } from './downloadSelection';

afterEach(() => {
    vi.restoreAllMocks();
    document.head.innerHTML = '';
    document.body.innerHTML = '';
});

test('posts the selection as a form into a hidden frame, with the token', () => {
    document.head.innerHTML = '<meta name="csrf-token" content="token-1">';
    const sent: { action: string; method: string; target: string; fields: [string, string][] }[] = [];
    vi.spyOn(HTMLFormElement.prototype, 'submit').mockImplementation(function (this: HTMLFormElement) {
        sent.push({
            action: new URL(this.action).pathname,
            method: this.method,
            target: this.target,
            fields: [...new FormData(this)].map(([key, value]) => [
                key,
                typeof value === 'string' ? value : value.name,
            ]),
        });
    });

    downloadSelection(7, 'Photos', ['Photos/a.jpg', 'Photos/2024'], () => {});

    expect(sent).toHaveLength(1);
    expect(sent[0]).toMatchObject({ action: '/folders/7/download', method: 'post' });
    expect(sent[0].fields).toEqual([
        ['_token', 'token-1'],
        ['dir', 'Photos'],
        ['paths[]', 'Photos/a.jpg'],
        ['paths[]', 'Photos/2024'],
    ]);
    const frame = document.querySelector('iframe');
    expect(frame?.name).toBe(sent[0].target);
    expect(frame?.hidden).toBe(true);
    // The form is gone; the frame stays to take the download.
    expect(document.querySelector('form')).toBeNull();
});

function frameWith(url: string, text: string): HTMLIFrameElement {
    return { contentDocument: { URL: url, body: { textContent: text } } } as unknown as HTMLIFrameElement;
}

test('reads why nothing was downloaded', () => {
    const refusal = { message: 'Nothing was downloaded.', failed: [{ path: 'a', name: 'a', reason: 'Gone.' }] };

    expect(readRefusal(frameWith('http://skrin.test/folders/1/download', JSON.stringify(refusal)))).toEqual(refusal);
    // A download leaves the frame empty.
    expect(readRefusal(frameWith('about:blank', ''))).toBeNull();
    // Anything else, such as the sign-in page, can't start a download.
    expect(readRefusal(frameWith('http://skrin.test/login', '<!doctype html>Sign in'))?.message).toBe(
        'The download could not start. Reload the page and try again.',
    );
    const blocked = {
        get contentDocument(): Document {
            throw new DOMException('Blocked', 'SecurityError');
        },
    } as unknown as HTMLIFrameElement;
    expect(readRefusal(blocked)?.failed).toEqual([]);
});
