import { expect, test } from 'vitest';

import { formatLastActive, formatLocation, formatSince, formatUpdated, formatVersionDate } from './format';

const now = new Date('2026-12-27T12:00:00Z');

test('says how long ago a session was active', () => {
    expect(formatLastActive('2026-12-27T11:59:30Z', now)).toBe('Active now');
    expect(formatLastActive('2026-12-27T11:55:00Z', now)).toBe('Active 5 min ago');
    expect(formatLastActive('2026-12-27T11:00:00Z', now)).toBe('Active 1 hour ago');
    expect(formatLastActive('2026-12-27T03:00:00Z', now)).toBe('Active 9 hours ago');
    expect(formatLastActive('2026-12-20T12:00:00Z', now)).toBe('Active 20 Dec');
    expect(formatLastActive('not a date', now)).toBe('');
});

test('says where something is, without its own name', () => {
    expect(formatLocation('Family', 'Passport.pdf')).toBe('Family');
    expect(formatLocation('Family', 'Recipes/Baking/Bread.pdf')).toBe('Family / Recipes / Baking');
});

test('says how long ago something was', () => {
    const now = new Date('2026-12-27T12:00:00Z');
    expect(formatSince('2026-12-27T11:59:30Z', now)).toBe('Just now');
    expect(formatSince('2026-12-27T11:55:00Z', now)).toBe('5 min ago');
});

test('gives the time of day for today, and for every version', () => {
    const today = new Date('2026-12-27T20:00:00');
    expect(formatUpdated('2026-12-27T14:32:00', today)).toBe('Today, 14:32');
    expect(formatUpdated('2026-12-26T14:32:00', today)).toBe('26 Dec');
    expect(formatVersionDate('2026-12-27T14:32:00', today)).toBe('Today, 14:32');
    expect(formatVersionDate('2026-12-08T08:03:00', today)).toBe('8 Dec, 08:03');
    expect(formatVersionDate('2024-12-08T08:03:00', today)).toBe('8 Dec 2024, 08:03');
    expect(formatUpdated('not a date', today)).toBe('');
    expect(formatVersionDate('not a date', today)).toBe('');
});
