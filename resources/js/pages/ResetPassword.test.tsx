import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

vi.mock('@inertiajs/react', () => ({
    Form: ({
        children,
        disableWhileProcessing: _disable,
        ...props
    }: {
        children: (state: { errors: Record<string, string>; processing: boolean }) => React.ReactNode;
        disableWhileProcessing?: boolean;
    }) => <form {...props}>{children({ errors: {}, processing: false })}</form>,
    Link: ({ children, ...props }: React.AnchorHTMLAttributes<HTMLAnchorElement>) => <a {...props}>{children}</a>,
}));

import ResetPassword from './ResetPassword';

describe('ResetPassword', () => {
    it('asks for a new password on a working link', () => {
        render(<ResetPassword valid token="abc" name="Alex" email="alex@family.local" minPassword={10} />);

        expect(screen.getByRole('heading', { name: 'Choose a new password' })).toBeInTheDocument();
        expect(screen.getByText('alex@family.local')).toBeInTheDocument();
        expect(screen.getByLabelText('New password')).toHaveAttribute('minlength', '10');
        expect(screen.getByRole('button', { name: 'Set password and sign in' })).toBeEnabled();
        expect(screen.getByRole('button', { name: 'Set password and sign in' }).closest('form')).toHaveAttribute(
            'action',
            '/reset/abc',
        );
    });

    it('explains a link that no longer works', () => {
        render(<ResetPassword valid={false} />);

        expect(screen.getByRole('heading', { name: 'This reset link no longer works' })).toBeInTheDocument();
        expect(screen.queryByLabelText('New password')).not.toBeInTheDocument();
        expect(screen.getByRole('link', { name: 'Go to sign in' })).toHaveAttribute('href', '/login');
    });
});
