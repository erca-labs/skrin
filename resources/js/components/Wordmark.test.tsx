import { render, screen } from '@testing-library/react';
import { expect, test } from 'vitest';

import { Wordmark } from '@/components/Wordmark';

test('renders the skrin wordmark', () => {
    render(<Wordmark />);
    expect(screen.getByText('skrin')).toBeInTheDocument();
});
