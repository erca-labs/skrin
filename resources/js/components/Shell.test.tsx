import { render, screen, within } from '@testing-library/react';
import { expect, test, vi } from 'vitest';

vi.mock('@inertiajs/react', () => ({
    Link: ({ children, ...props }: React.AnchorHTMLAttributes<HTMLAnchorElement>) => <a {...props}>{children}</a>,
    Form: ({ children }: { children: React.ReactNode }) => <form>{children}</form>,
    router: { delete: vi.fn() },
}));

import { PhoneAction } from './PhoneAction';
import { PhoneBar } from './PhoneBar';
import { Shell } from './Shell';

function sidebarLinks(role: string) {
    render(
        <Shell active="account" user={{ name: 'Pat', role }}>
            Page
        </Shell>,
    );

    return within(screen.getByRole('complementary'))
        .getAllByRole('link')
        .map((link) => link.textContent);
}

test('the owner gets Admin next to Account', () => {
    expect(sidebarLinks('owner').slice(-2)).toEqual(['Admin', 'Account']);
});

test('only the owner sees beside Admin that there is an update', () => {
    const shell = (role: string) => (
        <Shell user={{ name: 'Pat', role }} updateAvailable>
            Page
        </Shell>
    );
    const { rerender } = render(shell('owner'));
    expect(screen.getByRole('link', { name: 'Admin, update available' })).toHaveAttribute('href', '/admin');
    expect(screen.getByRole('button', { name: 'Account, update available' })).toBeInTheDocument();

    rerender(shell('member'));
    expect(screen.queryByText('Update')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Account' })).toBeInTheDocument();
});

test('members get only Account', () => {
    expect(sidebarLinks('member').slice(-2)).toEqual(['Devices', 'Account']);
});

test('the sidebar lists the folders and marks the open one', () => {
    render(
        <Shell
            user={{ name: 'Pat', role: 'member' }}
            folders={[
                { id: 1, name: 'Documents', kind: 'personal' },
                { id: 2, name: 'Family', kind: 'shared' },
            ]}
            activeFolder={2}
        >
            Page
        </Shell>,
    );
    const sidebar = within(screen.getByRole('complementary'));

    expect(sidebar.getByRole('link', { name: 'Documents' })).toHaveAttribute('href', '/folders/1');
    expect(sidebar.getByRole('link', { current: 'page' })).toHaveTextContent('Family, shared');
});

test("a page's main action sits beside the tab bar, and leaves while another page opens", () => {
    const shell = (opening?: string) => (
        <Shell user={{ name: 'Pat', role: 'member' }} opening={opening}>
            <PhoneAction>
                <button type="button">New folder</button>
            </PhoneAction>
        </Shell>
    );
    const { rerender } = render(shell());
    const bar = screen.getByRole('navigation', { name: 'Mobile navigation' }).parentElement!;

    expect(within(bar).getByRole('button', { name: 'New folder' })).toBeInTheDocument();

    rerender(shell('/shares'));
    expect(screen.queryByRole('button', { name: 'New folder' })).not.toBeInTheDocument();
});

test('a page inside a section has the way back at the top of the screen on a phone', () => {
    render(
        <Shell user={{ name: 'Pat', role: 'member' }}>
            <PhoneBar back={{ href: '/folders/1?path=Trips', label: 'Trips' }}>
                <button type="button">More for Rome</button>
            </PhoneBar>
        </Shell>,
    );
    const bar = screen.getByRole('banner');

    expect(within(bar).getByRole('link', { name: 'Back to Trips' })).toHaveAttribute('href', '/folders/1?path=Trips');
    expect(within(bar).getByRole('button', { name: 'More for Rome' })).toBeInTheDocument();
});
