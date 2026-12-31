import { fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';

import { FilePreview } from '@/components/FilePreview';

afterEach(() => vi.unstubAllGlobals());

function answer(body: string, init: ResponseInit = {}) {
    const fetch = vi.fn(() =>
        Promise.resolve(new Response(body, { headers: { 'Content-Type': 'text/plain; charset=utf-8' }, ...init })),
    );
    vi.stubGlobal('fetch', fetch);

    return fetch;
}

test('shows a text file as it is written, tags and all', async () => {
    const fetch = answer('# Packing\n<img src=x onerror="alert(1)">');
    const { container } = render(<FilePreview kind="text" src="/s/abc/preview" name="packing.md" />);

    expect(screen.getByRole('status')).toHaveTextContent('Opening…');
    const text = await screen.findByRole('region', { name: 'packing.md' });
    expect(text.textContent).toBe('# Packing\n<img src=x onerror="alert(1)">');
    expect(container.querySelector('img')).toBeNull();
    expect(screen.queryByText(/first part of a long file/)).toBeNull();
    expect(fetch).toHaveBeenCalledWith('/s/abc/preview', expect.anything());
});

test('says when only the first part of a text file is shown', async () => {
    answer('A long story', { headers: { 'Content-Type': 'text/plain', 'X-Preview-Cut': 'true' } });
    render(<FilePreview kind="text" src="/p" name="story.txt" />);

    expect(
        await screen.findByText('This is the first part of a long file. Download it to read the rest.'),
    ).toBeInTheDocument();
});

test.each([
    ['an empty file', '', {}, 'This file is empty.'],
    ['a file that is not text', 'x', { status: 415 }, 'No preview for this file. Download it to open it.'],
    [
        'the sign-in page',
        '<html>',
        { headers: { 'Content-Type': 'text/html' } },
        'Could not open this file. Check your connection and try again.',
    ],
    ['an error', 'x', { status: 500 }, 'Could not open this file. Check your connection and try again.'],
])('explains %s', async (_, body, init, message) => {
    answer(body, init);
    render(<FilePreview kind="text" src="/p" name="note.txt" />);

    expect(await screen.findByText(message)).toBeInTheDocument();
});

test('plays audio, or says that the browser cannot', () => {
    render(<FilePreview kind="audio" src="/p?path=song.mp3" name="song.mp3" />);
    const player = screen.getByLabelText('song.mp3');
    expect(player).toHaveAttribute('controls');

    fireEvent.error(player);

    expect(screen.queryByLabelText('song.mp3')).toBeNull();
    expect(screen.getByText('No preview for this file. Download it to open it.')).toBeInTheDocument();
});
