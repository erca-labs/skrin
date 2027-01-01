export function formatBytes(bytes: number): string {
    if (bytes < 1024) {
        return `${bytes} B`;
    }
    const units = ['KB', 'MB', 'GB', 'TB'];
    let value = bytes / 1024;
    let index = 0;
    while (value >= 1024 && index < units.length - 1) {
        value /= 1024;
        index += 1;
    }

    return `${value >= 10 ? value.toFixed(0) : value.toFixed(1)} ${units[index]}`;
}

export function formatDate(iso: string, now: Date = new Date()): string {
    const date = new Date(iso);
    if (Number.isNaN(date.getTime())) {
        return '';
    }

    return new Intl.DateTimeFormat('en-GB', {
        day: 'numeric',
        month: 'short',
        year: date.getFullYear() === now.getFullYear() ? undefined : 'numeric',
    }).format(date);
}

const timeOfDay = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit' });

function isSameDay(a: Date, b: Date): boolean {
    return a.toDateString() === b.toDateString();
}

/** When a file was changed: "Today, 14:32", or a date alone once the time of day says little. */
export function formatUpdated(iso: string, now: Date = new Date()): string {
    const date = new Date(iso);

    return isSameDay(date, now) ? `Today, ${timeOfDay.format(date)}` : formatDate(iso, now);
}

/** The same with the time of day for any date, to tell versions of one file apart: "27 Dec, 09:10". */
export function formatVersionDate(iso: string, now: Date = new Date()): string {
    const date = new Date(iso);
    if (Number.isNaN(date.getTime())) {
        return '';
    }

    return `${isSameDay(date, now) ? 'Today' : formatDate(iso, now)}, ${timeOfDay.format(date)}`;
}

/** When a session was last used, in words: "Active 5 min ago", or a date once it's more than a day. */
export function formatLastActive(iso: string, now: Date = new Date()): string {
    return formatAgo('Active', iso, now);
}

/** When a device was last seen, in words: "Seen 5 min ago", or a date once it's more than a day. */
export function formatLastSeen(iso: string, now: Date = new Date()): string {
    return formatAgo('Seen', iso, now);
}

/** The same without a verb, for a column that already says "Last seen": "5 min ago" or "8 Dec". */
export function formatSince(iso: string, now: Date = new Date()): string {
    const words = formatAgo('', iso, now).trim();

    return words === 'now' ? 'Just now' : words;
}

function formatAgo(verb: string, iso: string, now: Date): string {
    const date = new Date(iso);
    if (Number.isNaN(date.getTime())) {
        return '';
    }
    const minutes = Math.floor((now.getTime() - date.getTime()) / 60_000);
    if (minutes < 2) {
        return `${verb} now`;
    }
    if (minutes < 60) {
        return `${verb} ${minutes} min ago`;
    }
    const hours = Math.floor(minutes / 60);
    if (hours < 24) {
        return hours === 1 ? `${verb} 1 hour ago` : `${verb} ${hours} hours ago`;
    }

    return `${verb} ${formatDate(iso, now)}`;
}

/** A date with the time of day, such as "28 Dec, 14:05". */
export function formatDateTime(iso: string): string {
    const date = new Date(iso);
    if (Number.isNaN(date.getTime())) {
        return '';
    }

    return new Intl.DateTimeFormat('en-GB', {
        day: 'numeric',
        month: 'short',
        hour: '2-digit',
        minute: '2-digit',
    }).format(date);
}

/**
 * Where an item is: its folder and the directories above it, such as "Family / Recipes".
 * The item's own name is left out, since it's always shown next to this.
 */
export function formatLocation(folder: string, path: string): string {
    return [folder, ...path.split('/').filter(Boolean).slice(0, -1)].join(' / ');
}
