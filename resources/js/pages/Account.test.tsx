import { fireEvent, render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const { router } = vi.hoisted(() => ({ router: { delete: vi.fn(), reload: vi.fn() } }));

vi.mock('@inertiajs/react', () => ({
    Form: ({
        children,
        options: _options,
        resetOnSuccess: _reset,
        ...props
    }: {
        children: (state: { errors: Record<string, string>; processing: boolean }) => React.ReactNode;
        options?: unknown;
        resetOnSuccess?: unknown;
    }) => <form {...props}>{children({ errors: {}, processing: false })}</form>,
    Link: ({ children, ...props }: React.AnchorHTMLAttributes<HTMLAnchorElement>) => <a {...props}>{children}</a>,
    router,
    usePage: () => ({ props: { user: { name: 'Pat', role: 'owner' } }, url: '/account' }),
}));

vi.mock('@laravel/passkeys', () => ({
    Passkeys: { isSupported: () => true, verify: vi.fn() },
    PasskeyError: class extends Error {},
    ServerError: class extends Error {},
    UserCancelledError: class extends Error {},
}));

import Account from './Account';

const passkey = {
    id: 1,
    name: 'MacBook Air',
    authenticator: 'Apple Passwords',
    last_used_at: null,
    created_at: '2026-12-25T12:00:00Z',
};

const sessions = [
    {
        id: 'here',
        device: 'Safari on Mac',
        ip_address: '192.168.1.20',
        last_active: new Date().toISOString(),
        current: true,
    },
    {
        id: 'phone',
        device: 'Safari on iPhone',
        ip_address: '100.64.0.7',
        last_active: new Date(Date.now() - 2 * 3_600_000).toISOString(),
        current: false,
    },
];

/** Opens the section with this title. */
function open(title: string) {
    const details = screen.getByRole('heading', { name: title }).closest('details');
    expect(details).not.toHaveAttribute('open');
    fireEvent.click(screen.getByRole('heading', { name: title }));
    expect(details).toHaveAttribute('open');
}

const base = {
    user: { name: 'Pat', role: 'owner' },
    email: 'pat@family.local',
    passkeys: [],
    confirmed: false,
    minPassword: 10,
    sessions,
};

describe('Account', () => {
    beforeEach(() => vi.clearAllMocks());

    it('asks for the current password when the account has one', () => {
        render(<Account {...base} hasPassword />);

        expect(screen.getByRole('heading', { name: 'Account' })).toBeInTheDocument();
        open('Email');
        open('Password');
        expect(screen.getByLabelText('Email')).toHaveValue('pat@family.local');
        expect(screen.getAllByLabelText('Current password')).toHaveLength(2);
        expect(screen.getByRole('button', { name: 'Change password' })).toBeEnabled();
        expect(screen.queryByRole('heading', { name: 'Confirm it is you' })).not.toBeInTheDocument();
    });

    it('keeps passkeys next to the password', () => {
        render(<Account {...base} hasPassword passkeys={[passkey]} />);

        expect(screen.getByRole('heading', { name: 'Passkeys' }).closest('details')).toHaveTextContent('1 passkey');
        open('Passkeys');
        expect(screen.getByText('MacBook Air')).toBeInTheDocument();
    });

    it('tells only the owner how to get back in from the server', () => {
        const { unmount } = render(<Account {...base} hasPassword />);
        expect(screen.getByText('./app owner:reset')).toBeInTheDocument();
        unmount();

        render(<Account {...base} user={{ name: 'Alex', role: 'member' }} hasPassword />);
        expect(screen.queryByText('./app owner:reset')).not.toBeInTheDocument();
    });

    it('lists sessions with this device marked and signs out others', () => {
        render(<Account {...base} hasPassword />);

        expect(screen.getByText('This device')).toBeInTheDocument();
        expect(screen.getByText('Active 2 hours ago')).toBeInTheDocument();
        expect(screen.getByText('100.64.0.7')).toBeInTheDocument();
        expect(screen.queryByRole('button', { name: 'Sign out of Safari on Mac' })).not.toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Sign out of Safari on iPhone' }));
        expect(router.delete).toHaveBeenCalledWith('/account/sessions/phone', expect.anything());

        fireEvent.click(screen.getByRole('button', { name: 'Sign out everywhere else' }));
        expect(router.delete).toHaveBeenCalledWith('/account/sessions', expect.anything());
    });

    it('locks changes for a passwordless account until it is confirmed', () => {
        render(<Account {...base} hasPassword={false} passkeys={[passkey]} oidc={{ name: 'Pocket ID' }} />);

        expect(screen.getByRole('heading', { name: 'Confirm it is you' })).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'Confirm with a passkey' })).toBeEnabled();
        expect(screen.getByRole('link', { name: 'Confirm with Pocket ID' })).toHaveAttribute(
            'href',
            '/account/confirm/oidc',
        );
        open('Email');
        open('Password');
        expect(screen.getByRole('button', { name: 'Set password' })).toBeDisabled();
        expect(screen.getByRole('button', { name: 'Save email' })).toBeDisabled();
        expect(screen.queryByLabelText('Current password')).not.toBeInTheDocument();
    });

    it('lets a confirmed passwordless account set a password', () => {
        render(<Account {...base} hasPassword={false} confirmed />);

        expect(screen.queryByRole('heading', { name: 'Confirm it is you' })).not.toBeInTheDocument();
        open('Password');
        expect(screen.getByRole('button', { name: 'Set password' })).toBeEnabled();
    });

    it('hides sign out everywhere else when this is the only session', () => {
        render(<Account {...base} hasPassword sessions={[sessions[0]]} />);

        expect(screen.queryByRole('button', { name: 'Sign out everywhere else' })).not.toBeInTheDocument();
    });
});
