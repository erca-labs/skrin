import { render, screen } from '@testing-library/react';
import { expect, test } from 'vitest';

import Devices from '@/pages/Devices';

test('shows paired devices, native app deep link, and pairing code', () => {
    render(
        <Devices
            user={{ name: 'Pat', role: 'owner' }}
            pairingCode="ABCD-EFGH"
            devices={[
                {
                    id: 1,
                    name: "Pat's MacBook",
                    kind: 'mac',
                    connected: false,
                    paused: false,
                    last_seen_at: '2026-12-25T12:00:00Z',
                },
            ]}
        />,
    );

    expect(screen.getByText('ABCD-EFGH')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Open Skrin app' })).toHaveAttribute(
        'href',
        expect.stringContaining('skrin://pair?'),
    );
    expect(screen.getByRole('button', { name: 'New code' }).closest('form')).toHaveAttribute(
        'action',
        '/devices/pairings',
    );
    expect(screen.getByText("Pat's MacBook")).toBeInTheDocument();
    expect(screen.getAllByText('Sleeping').length).toBeGreaterThan(0);
    expect(screen.getByText('Build instructions, command line, or Linux').closest('details')).not.toHaveAttribute(
        'open',
    );
});

test('shows how to install the Mac app when built apps are published', () => {
    render(<Devices user={{ name: 'Pat', role: 'owner' }} devices={[]} macDownload="https://example.com/Skrin.dmg" />);

    expect(screen.getByRole('link', { name: 'Download for Mac' })).toHaveAttribute(
        'href',
        'https://example.com/Skrin.dmg',
    );
    expect(screen.getByText(/\/install-mac \| sh$/)).toBeVisible();
    expect(screen.queryByText('./scripts/build-macos-app.sh')).not.toBeInTheDocument();
});
