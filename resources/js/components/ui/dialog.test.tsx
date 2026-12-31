import { render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { Dialog, DialogContent, DialogDescription, DialogTitle } from './dialog';

afterEach(() => {
    vi.unstubAllGlobals();
});

function stubMatchMedia(matches: boolean) {
    vi.stubGlobal(
        'matchMedia',
        vi.fn((query: string) => ({
            matches,
            media: query,
            onchange: null,
            addListener: vi.fn(),
            removeListener: vi.fn(),
            addEventListener: vi.fn(),
            removeEventListener: vi.fn(),
            dispatchEvent: vi.fn(),
        })),
    );
}

describe('Dialog', () => {
    it('renders as a floating rounded bottom sheet on mobile with a grab handle and centered modal classes on desktop', () => {
        render(
            <Dialog open>
                <DialogContent>
                    <DialogTitle>New folder</DialogTitle>
                    <DialogDescription>Create a folder on this server.</DialogDescription>
                </DialogContent>
            </Dialog>,
        );

        const content = screen.getByRole('dialog');
        expect(content.className).toContain('inset-x-2');
        expect(content.className).toContain('bottom-2');
        expect(content.className).toContain('rounded-sheet');
        expect(content.className).toContain('pb-[max(1.25rem,calc(env(safe-area-inset-bottom)-0.5rem))]');
        expect(content.className).toContain('shadow-float');
        expect(content.className).toContain('sm:top-1/2');
        expect(content.className).toContain('sm:rounded-xl');

        const closeButton = screen.getByRole('button', { name: 'Close' });
        expect(closeButton.className).toContain('rounded-full');
        expect(closeButton.className).toContain('sm:rounded-md');

        const handle = content.querySelector('[data-slot="sheet-handle"]');
        expect(handle).not.toBeNull();
        expect(handle?.className).toContain('sm:hidden');
    });

    it('focuses the sheet instead of the first input on touch or compact viewports', () => {
        stubMatchMedia(true);

        render(
            <Dialog open>
                <DialogContent>
                    <DialogTitle>New folder</DialogTitle>
                    <DialogDescription>Create a folder on this server.</DialogDescription>
                    <input aria-label="Folder name" />
                </DialogContent>
            </Dialog>,
        );

        const content = screen.getByRole('dialog');
        const input = screen.getByRole('textbox', { name: 'Folder name' });
        expect(document.activeElement).toBe(content);
        expect(document.activeElement).not.toBe(input);
    });

    it('keeps default autofocus on the first input on desktop viewports', () => {
        stubMatchMedia(false);

        render(
            <Dialog open>
                <DialogContent>
                    <DialogTitle>New folder</DialogTitle>
                    <DialogDescription>Create a folder on this server.</DialogDescription>
                    <input aria-label="Folder name" />
                </DialogContent>
            </Dialog>,
        );

        const input = screen.getByRole('textbox', { name: 'Folder name' });
        expect(document.activeElement).toBe(input);
    });
});
