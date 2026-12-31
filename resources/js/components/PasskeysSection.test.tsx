import { fireEvent, render, screen } from '@testing-library/react';
import { expect, test, vi } from 'vitest';

const { router, register } = vi.hoisted(() => ({ router: { reload: vi.fn() }, register: vi.fn() }));

vi.mock('@inertiajs/react', () => ({ router }));

vi.mock('@laravel/passkeys', () => ({
    Passkeys: {
        isSupported: () => true,
        register,
        verify: vi.fn(),
    },
    PasskeyError: class extends Error {},
    ServerError: class extends Error {
        status: number;
        constructor(message: string, status: number) {
            super(message);
            this.status = status;
        }
    },
    UserCancelledError: class extends Error {},
}));

import { ServerError } from '@laravel/passkeys';

import { PasskeysSection } from './PasskeysSection';

const passkey = {
    id: 1,
    name: 'MacBook Air',
    authenticator: 'Apple Passwords',
    last_used_at: null,
    created_at: '2026-12-25T12:00:00Z',
};

/** Tries to add a passkey when the server wants to know who it is first. */
function addUnconfirmed() {
    register.mockRejectedValueOnce(new ServerError('Password confirmation required.', 423));
    fireEvent.change(screen.getByLabelText('Name for a new passkey'), { target: { value: 'iPhone' } });
    fireEvent.click(screen.getByRole('button', { name: 'Add passkey' }));
}

test('says there are none, and lets you add one', () => {
    render(<PasskeysSection passkeys={[]} hasPassword confirmed />);
    expect(screen.getByText('None')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Add passkey' })).toBeEnabled();
});

test('lists passkeys with where they are kept and when they were used', () => {
    render(<PasskeysSection passkeys={[passkey]} hasPassword confirmed />);
    expect(screen.getByText('1 passkey')).toBeInTheDocument();
    expect(screen.getByText('MacBook Air')).toBeInTheDocument();
    expect(screen.getByText('Never used')).toBeInTheDocument();
    expect(screen.getByText(/^Added .* with Apple Passwords$/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Remove MacBook Air' })).toBeInTheDocument();
});

test('asks for the password before a change', async () => {
    render(<PasskeysSection passkeys={[]} hasPassword confirmed={false} />);
    addUnconfirmed();
    expect(await screen.findByLabelText('Current password')).toBeInTheDocument();
});

test('without a password, points to the confirmation at the top of the page', async () => {
    render(<PasskeysSection passkeys={[passkey]} hasPassword={false} confirmed={false} />);
    addUnconfirmed();
    expect(await screen.findByText(/Confirm it is you at the top of this page/)).toBeInTheDocument();
    expect(router.reload).toHaveBeenCalledWith({ only: ['confirmed'] });
    expect(screen.queryByLabelText('Current password')).not.toBeInTheDocument();
});
