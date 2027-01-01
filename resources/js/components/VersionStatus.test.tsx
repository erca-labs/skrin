import { render, screen } from '@testing-library/react';
import { expect, test } from 'vitest';

import { type UpdateStatus, VersionStatus } from './VersionStatus';

const upToDate: UpdateStatus = { state: 'current', latest: '', url: '', checked_at: '2027-01-02T12:00:00Z' };

test('links to what is new when there is a newer version', () => {
    const url = 'https://github.com/erca-labs/skrin/releases/tag/v0.3.9';
    render(<VersionStatus version="0.3.8" update={{ ...upToDate, state: 'available', latest: '0.3.9', url }} />);
    expect(screen.getByText('0.3.8')).toBeInTheDocument();
    expect(screen.getByText('0.3.9 is available')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: "See what's new" })).toHaveAttribute('href', url);
});

test('says when it last checked', () => {
    render(<VersionStatus version="0.3.8" update={upToDate} />);
    expect(screen.getByText('Up to date')).toBeInTheDocument();
    expect(screen.getByText(/^Checked 2 Jan, /)).toBeInTheDocument();
    expect(screen.queryByRole('link')).not.toBeInTheDocument();
});

test("doesn't claim to be up to date without a recent check", () => {
    const { rerender } = render(<VersionStatus version="0.3.8" update={{ ...upToDate, state: 'unknown' }} />);
    expect(screen.getByText("Couldn't check lately")).toBeInTheDocument();

    rerender(<VersionStatus version="0.3.8" update={{ ...upToDate, state: 'unknown', checked_at: null }} />);
    expect(screen.getByText('Not checked yet')).toBeInTheDocument();

    rerender(<VersionStatus version="0.3.8" update={{ ...upToDate, state: 'off', checked_at: null }} />);
    expect(screen.getByText('Checks are turned off')).toBeInTheDocument();
});

test('a build that is not a release shows only its version', () => {
    render(<VersionStatus version="development" update={{ ...upToDate, state: 'unreleased', checked_at: null }} />);
    expect(screen.getByText('development')).toBeInTheDocument();
    expect(screen.queryByText('Updates')).not.toBeInTheDocument();
});
