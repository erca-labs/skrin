import { fireEvent, render, screen } from '@testing-library/react';
import { expect, test } from 'vitest';

import { PasswordInput } from '@/components/PasswordInput';

test('toggles password visibility', () => {
    render(<PasswordInput autoComplete="new-password" aria-label="Password" />);

    const input = screen.getByLabelText('Password');
    expect(input).toHaveAttribute('type', 'password');

    fireEvent.click(screen.getByRole('button', { name: 'Show password' }));
    expect(input).toHaveAttribute('type', 'text');

    fireEvent.click(screen.getByRole('button', { name: 'Hide password' }));
    expect(input).toHaveAttribute('type', 'password');
});
