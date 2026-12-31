import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { useState } from 'react';
import { afterEach, expect, test, vi } from 'vitest';

import { FolderPicker } from './FolderPicker';

const tree: Record<string, string[]> = { '': ['Archive', 'Trips'], Archive: ['2026'], 'Archive/2026': [] };

function answer(url: string): Response {
    const path = new URL(url, 'http://localhost').searchParams.get('path') ?? '';

    return new Response(
        JSON.stringify({
            directories: tree[path].map((name) => ({ name, path: path === '' ? name : `${path}/${name}` })),
        }),
    );
}

function Picker({ start = '' }: { start?: string }) {
    const [value, setValue] = useState(start);

    return (
        <>
            <FolderPicker
                folder={{ id: 1, name: 'Family' }}
                value={value}
                onChange={setValue}
                unavailable={['Trips']}
            />
            <output>{value}</output>
        </>
    );
}

afterEach(() => vi.unstubAllGlobals());

test('chooses the folder you open, and goes back up by its name', async () => {
    vi.stubGlobal(
        'fetch',
        vi.fn((url: string) => Promise.resolve(answer(url))),
    );
    render(<Picker />);

    fireEvent.click(await screen.findByRole('button', { name: 'Archive' }));
    fireEvent.click(await screen.findByRole('button', { name: '2026' }));
    expect(await screen.findByText('No folders in here')).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent('Archive/2026');

    fireEvent.click(screen.getByRole('button', { name: 'Family' }));
    // A folder being moved is listed, but can't be opened.
    expect(await screen.findByRole('button', { name: 'Trips' })).toBeDisabled();
    expect(screen.getByRole('status')).toBeEmptyDOMElement();
});

test('says when a folder could not be opened, and tries again', async () => {
    const fetchMock = vi.fn((url: string) => Promise.resolve(answer(url)));
    fetchMock.mockResolvedValueOnce(new Response('', { status: 500 }));
    vi.stubGlobal('fetch', fetchMock);
    render(<Picker start="Archive" />);

    expect(await screen.findByRole('alert')).toHaveTextContent('Could not open this folder.');
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByRole('button', { name: '2026' })).toBeInTheDocument();
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2));
});
