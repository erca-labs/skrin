import { beforeEach, expect, test } from 'vitest';

import { savedSorting, saveSorting, sortItems, type Sorting, toggleSorting } from '@/lib/sorting';

interface Item {
    name: string;
    kind: 'file' | 'dir';
    modified_at: string;
    size?: number;
}

// In the order the server lists them.
const items: Item[] = [
    { name: 'Album 2', kind: 'dir', modified_at: '2026-01-02T10:00:00Z', size: 10 },
    { name: 'Album 10', kind: 'dir', modified_at: '2026-01-03T10:00:00Z' },
    { name: 'Örter', kind: 'dir', modified_at: '2026-01-01T10:00:00Z', size: 30 },
    { name: 'a.jpg', kind: 'file', modified_at: '2026-01-05T10:00:00Z', size: 5 },
    { name: 'b.jpg', kind: 'file', modified_at: '2026-01-05T10:00:00.5Z', size: 7 },
    { name: 'c.jpg', kind: 'file', modified_at: '2026-01-04T10:00:00Z', size: 5 },
];

function names(sorting: Sorting): string[] {
    return sortItems(items, sorting, (item) => item.size).map((item) => item.name);
}

beforeEach(() => window.localStorage.clear());

test('keeps the server’s order for names, and turns it around with folders still first', () => {
    expect(names({ column: 'name', direction: 'asc' })).toEqual(items.map((item) => item.name));
    expect(names({ column: 'name', direction: 'desc' })).toEqual([
        'Örter',
        'Album 10',
        'Album 2',
        'c.jpg',
        'b.jpg',
        'a.jpg',
    ]);
});

test('sorts by date', () => {
    expect(names({ column: 'updated', direction: 'desc' })).toEqual([
        'Album 10',
        'Album 2',
        'Örter',
        'b.jpg',
        'a.jpg',
        'c.jpg',
    ]);
});

test('sorts by size, with same sizes by name and unknown sizes last', () => {
    expect(names({ column: 'size', direction: 'desc' })).toEqual([
        'Örter',
        'Album 2',
        'Album 10',
        'b.jpg',
        'a.jpg',
        'c.jpg',
    ]);
    expect(names({ column: 'size', direction: 'asc' })).toEqual([
        'Album 2',
        'Örter',
        'Album 10',
        'a.jpg',
        'c.jpg',
        'b.jpg',
    ]);
});

test('a new column starts with the direction people want most, and the same one turns around', () => {
    const byName: Sorting = { column: 'name', direction: 'asc' };
    expect(toggleSorting(byName, 'updated')).toEqual({ column: 'updated', direction: 'desc' });
    expect(toggleSorting(byName, 'size')).toEqual({ column: 'size', direction: 'desc' });
    expect(toggleSorting(byName, 'name')).toEqual({ column: 'name', direction: 'desc' });
});

test('remembers the order, and ignores anything it does not know', () => {
    expect(savedSorting()).toEqual({ column: 'name', direction: 'asc' });
    saveSorting({ column: 'size', direction: 'asc' });
    expect(savedSorting()).toEqual({ column: 'size', direction: 'asc' });
    window.localStorage.setItem('skrin.sort', 'colour:asc');
    expect(savedSorting()).toEqual({ column: 'name', direction: 'asc' });
});
