import { fireEvent, render, screen } from '@testing-library/react';
import { expect, test, vi } from 'vitest';

import ShareDrop from '@/pages/ShareDrop';

test('shows remaining space and full notice for a drop link', () => {
    const fiveGB = 5 * 1024 * 1024 * 1024;
    const { rerender } = render(
        <ShareDrop
            slug="abc123"
            name="Wedding photos"
            expiresAt=""
            maxBytes={fiveGB}
            uploadedBytes={1.5 * 1024 * 1024 * 1024}
            remainingBytes={3.5 * 1024 * 1024 * 1024}
        />,
    );

    expect(screen.getByText('3.5 GB of 5.0 GB left')).toBeInTheDocument();

    rerender(
        <ShareDrop
            slug="abc123"
            name="Wedding photos"
            expiresAt=""
            maxBytes={fiveGB}
            uploadedBytes={fiveGB}
            remainingBytes={0}
        />,
    );

    expect(screen.getByText('This drop link has reached its 5.0 GB limit.')).toBeInTheDocument();
});

test('skips macOS system files quietly and uploads the rest', async () => {
    const fetchMock = vi.fn(() => new Promise<Response>(() => undefined));
    vi.stubGlobal('fetch', fetchMock);
    render(
        <ShareDrop
            slug="abc123"
            name="Wedding photos"
            expiresAt=""
            maxBytes={0}
            uploadedBytes={0}
            remainingBytes={0}
        />,
    );
    const input = screen.getByLabelText('Choose files to send');
    const file = (name: string) => new File(['x'], name);

    fireEvent.change(input, {
        target: {
            files: [
                file('.DS_Store'),
                file('._dance.jpg'),
                file('.localized'),
                file('.Spotlight-V100'),
                file('.Trashes'),
            ],
        },
    });
    expect(fetchMock).not.toHaveBeenCalled();
    expect(screen.queryByText('.DS_Store')).not.toBeInTheDocument();

    fireEvent.change(input, {
        target: { files: [file('.DS_Store'), file('dance.jpg'), file('._dance.jpg'), file('.env')] },
    });
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(await screen.findByText('dance.jpg')).toBeInTheDocument();
    expect(screen.getByText('.env')).toBeInTheDocument();
    expect(screen.queryByText('._dance.jpg')).not.toBeInTheDocument();
    vi.unstubAllGlobals();
});
