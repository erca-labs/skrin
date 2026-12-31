import { afterEach, expect, test, vi } from 'vitest';

import { copyText } from '@/lib/clipboard';

function setClipboard(value: unknown) {
    Object.defineProperty(navigator, 'clipboard', { value, configurable: true });
}

function setCopyCommand(command: () => boolean) {
    Object.defineProperty(document, 'execCommand', { value: command, configurable: true });
}

afterEach(() => {
    Reflect.deleteProperty(navigator, 'clipboard');
    Reflect.deleteProperty(document, 'execCommand');
});

test('uses the browser clipboard when there is one', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    setClipboard({ writeText });

    expect(await copyText('hello')).toBe(true);
    expect(writeText).toHaveBeenCalledWith('hello');
});

test('copies over plain HTTP, where there is no browser clipboard', async () => {
    let selected = '';
    setClipboard(undefined);
    setCopyCommand(() => {
        selected = window.getSelection()?.toString() ?? '';

        return true;
    });

    expect(await copyText('http://skrin.home/s/abc')).toBe(true);
    expect(selected).toBe('http://skrin.home/s/abc');
    expect(document.body).toBeEmptyDOMElement();
});

test('reports when nothing could be copied', async () => {
    setClipboard({ writeText: vi.fn().mockRejectedValue(new Error('blocked')) });
    setCopyCommand(() => false);

    expect(await copyText('hello')).toBe(false);
});
