export type SortColumn = 'name' | 'updated' | 'size';
export type SortDirection = 'asc' | 'desc';

export interface Sorting {
    column: SortColumn;
    direction: SortDirection;
}

interface Sortable {
    kind: 'file' | 'dir';
    modified_at: string;
}

export const sortColumns: { column: SortColumn; label: string }[] = [
    { column: 'name', label: 'Name' },
    { column: 'updated', label: 'Updated' },
    { column: 'size', label: 'Size' },
];

/** The two directions of each column in words. The first one is what choosing the column gives. */
export const sortDirections: Record<SortColumn, { direction: SortDirection; label: string }[]> = {
    name: [
        { direction: 'asc', label: 'A to Z' },
        { direction: 'desc', label: 'Z to A' },
    ],
    updated: [
        { direction: 'desc', label: 'Newest first' },
        { direction: 'asc', label: 'Oldest first' },
    ],
    size: [
        { direction: 'desc', label: 'Largest first' },
        { direction: 'asc', label: 'Smallest first' },
    ],
};

const storageKey = 'skrin.sort';
const byName: Sorting = { column: 'name', direction: 'asc' };

export function sortingBy(column: SortColumn): Sorting {
    return { column, direction: sortDirections[column][0].direction };
}

/** What clicking a column's heading gives: that column, or the other direction when it already sorts. */
export function toggleSorting(current: Sorting, column: SortColumn): Sorting {
    if (current.column !== column) {
        return sortingBy(column);
    }

    return { column, direction: current.direction === 'asc' ? 'desc' : 'asc' };
}

/** The order this browser used last, in any folder. */
export function savedSorting(): Sorting {
    const [column, direction] = (window.localStorage.getItem(storageKey) ?? '').split(':');
    const known = sortColumns.find((option) => option.column === column);
    if (!known || (direction !== 'asc' && direction !== 'desc')) {
        return byName;
    }

    return { column: known.column, direction };
}

export function saveSorting({ column, direction }: Sorting) {
    window.localStorage.setItem(storageKey, `${column}:${direction}`);
}

/**
 * Sorts a listing with folders first. The server lists by name, so that order is kept rather than worked out again:
 * it also decides between items with the same date or size. Items of unknown size come after the others.
 */
export function sortItems<T extends Sortable>(
    items: T[],
    { column, direction }: Sorting,
    bytesOf: (item: T) => number | undefined,
): T[] {
    const sign = direction === 'asc' ? 1 : -1;

    function compare(a: T, b: T): number {
        if (column === 'updated') {
            return sign * (Date.parse(a.modified_at) - Date.parse(b.modified_at));
        }
        const [first, second] = [bytesOf(a), bytesOf(b)];
        if (first === undefined || second === undefined) {
            return Number(first === undefined) - Number(second === undefined);
        }

        return sign * (first - second);
    }

    function arrange(group: T[]): T[] {
        if (column === 'name') {
            return direction === 'asc' ? group : group.toReversed();
        }

        return group.toSorted(compare);
    }

    return [
        ...arrange(items.filter((item) => item.kind === 'dir')),
        ...arrange(items.filter((item) => item.kind !== 'dir')),
    ];
}
