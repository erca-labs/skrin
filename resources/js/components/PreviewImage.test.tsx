import { fireEvent, render, screen } from '@testing-library/react';
import { expect, test } from 'vitest';

import { PreviewImage } from '@/components/PreviewImage';

test('says there is no preview when the picture cannot be shown', () => {
    render(<PreviewImage src="/folders/1/preview?path=broken.heic" alt="broken.heic" />);

    fireEvent.error(screen.getByRole('img', { name: 'broken.heic' }));

    expect(screen.queryByRole('img')).toBeNull();
    expect(screen.getByText('No preview for this file. Download it to open it.')).toBeInTheDocument();
});
