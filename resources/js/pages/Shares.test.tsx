import { render, screen } from '@testing-library/react';
import { expect, test } from 'vitest';

import Shares from '@/pages/Shares';

test('shows LAN/Tailscale notice when public shares are disabled', () => {
    render(
        <Shares
            user={{ name: 'Pat', role: 'owner' }}
            publicShares={false}
            shares={[
                {
                    id: 1,
                    folder_id: 1,
                    folder_name: 'My files',
                    path: 'Summer 2026',
                    name: 'Summer 2026',
                    kind: 'dir',
                    mode: 'drop',
                    url: '/s/abc123',
                    has_password: true,
                    expires_at: '',
                    download_count: 0,
                    upload_count: 3,
                    max_bytes: 5 * 1024 * 1024 * 1024,
                    uploaded_bytes: 1.5 * 1024 * 1024 * 1024,
                },
            ]}
        />,
    );

    expect(
        screen.getByText(
            'Links work only on your home network or Tailscale until the server can be reached from outside.',
        ),
    ).toBeInTheDocument();
    expect(screen.getByText('Drop link')).toBeInTheDocument();
    expect(screen.getAllByText(/3 uploads/).length).toBeGreaterThan(0);
    expect(screen.getAllByText(/1\.5 GB of 5\.0 GB/).length).toBeGreaterThan(0);
});
