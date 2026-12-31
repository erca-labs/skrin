import { type ClassValue, clsx } from 'clsx';
import { extendTailwindMerge } from 'tailwind-merge';

// Without this list, tailwind-merge treats our custom text sizes as colours and drops one.
const twMerge = extendTailwindMerge({
    extend: {
        classGroups: {
            shadow: [{ shadow: ['control', 'action', 'sheet', 'float'] }],
            'font-size': [{ text: ['nav', 'code', 'field', 'logo', 'title', 'title-lg', 'title-xl'] }],
        },
    },
});

export function cn(...inputs: ClassValue[]) {
    return twMerge(clsx(inputs));
}
