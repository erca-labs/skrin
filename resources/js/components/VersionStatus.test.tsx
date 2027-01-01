import { render, screen } from '@testing-library/react';
import { expect, test } from 'vitest';

import { UpdateNotice, type UpdateStatus, VersionLine } from './VersionStatus';

// Without a time zone, so that the date is the same wherever the test runs.
const upToDate: UpdateStatus = { state: 'current', latest: '', url: '', checked_at: '2027-01-02T12:00:00' };

test('links to what is new when there is a newer version', () => {
    const url = 'https://github.com/erca-labs/skrin/releases/tag/v0.3.9';
    render(<UpdateNotice version="0.3.8" update={{ ...upToDate, state: 'available', latest: '0.3.9', url }} />);
    expect(screen.getByRole('heading', { name: 'Skrin 0.3.9 is available' })).toBeInTheDocument();
    expect(screen.getByText('This server runs 0.3.8')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: "What's new" })).toHaveAttribute('href', url);
});

test('there is no notice without a newer version', () => {
    const { container } = render(<UpdateNotice version="0.3.8" update={upToDate} />);
    expect(container).toBeEmptyDOMElement();
});

test('claims to be up to date only after a recent check', () => {
    const { container, rerender } = render(<VersionLine version="0.3.8" update={upToDate} />);
    expect(container).toHaveTextContent('Version 0.3.8Up to date');

    rerender(<VersionLine version="0.3.8" update={{ ...upToDate, state: 'unknown' }} />);
    expect(screen.getByText(/^Last checked for updates 2 Jan, /)).toBeInTheDocument();

    rerender(<VersionLine version="0.3.8" update={{ ...upToDate, state: 'unknown', checked_at: null }} />);
    expect(screen.getByText("Hasn't checked for updates yet")).toBeInTheDocument();

    rerender(<VersionLine version="0.3.8" update={{ ...upToDate, state: 'off', checked_at: null }} />);
    expect(screen.getByText('Update checks are off')).toBeInTheDocument();
});

test('a build that is not a release shows only its version', () => {
    const { container } = render(
        <VersionLine version="development" update={{ ...upToDate, state: 'unreleased', checked_at: null }} />,
    );
    expect(container).toHaveTextContent(/^Version development$/);
});
