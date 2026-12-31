import { render, screen } from '@testing-library/react';
import { expect, test, vi } from 'vitest';

vi.mock('@inertiajs/react', () => ({
    Form: ({
        children,
        disableWhileProcessing: _disableWhileProcessing,
        ...props
    }: {
        disableWhileProcessing?: boolean;
        children: React.ReactNode | ((ctx: { errors: Record<string, string>; processing: boolean }) => React.ReactNode);
    }) => (
        <form {...props}>
            {typeof children === 'function' ? children({ errors: {}, processing: false }) : children}
        </form>
    ),
}));

vi.mock('@laravel/passkeys', () => ({
    Passkeys: {
        isSupported: () => false,
        verify: vi.fn(),
    },
    PasskeyError: class extends Error {},
    UserCancelledError: class extends Error {},
}));

import SignIn from './SignIn';

test('renders OIDC button and error when configured', () => {
    render(<SignIn oidc={{ name: 'Pocket ID', allowSignup: true }} authError="Sign-in was cancelled." />);

    expect(screen.getByRole('link', { name: 'Continue with Pocket ID' })).toHaveAttribute(
        'href',
        '/auth/oidc/redirect',
    );
    expect(screen.getByRole('alert')).toHaveTextContent('Sign-in was cancelled.');
    expect(screen.getByText('New here? Continue with Pocket ID to create an account.')).toBeInTheDocument();
});

test('hides OIDC button when not configured', () => {
    render(<SignIn oidc={null} />);

    expect(screen.queryByRole('link', { name: /Continue with/ })).not.toBeInTheDocument();
    expect(screen.queryByText(/create an account/)).not.toBeInTheDocument();
});
