import { useId } from 'react';

import { cn } from '@/lib/utils';

/** The mark from resources/images/brand/mark.svg, in the brand's blue. */
export function Mark({ className }: { className?: string }) {
    const fill = useId();

    return (
        <svg viewBox="3 3.75 18 16.5" aria-hidden="true" className={cn('shrink-0', className)}>
            <defs>
                <linearGradient id={fill} x1="0" y1="0" x2="0" y2="1">
                    <stop stopColor="var(--mark-from)" />
                    <stop offset="1" stopColor="var(--mark-to)" />
                </linearGradient>
            </defs>
            {/* One path, so that the light falls over the whole box and not over each half. */}
            <path
                fill={`url(#${fill})`}
                d="M3.57 8.40A5 5 0 0 1 8.5 4.25h7A5 5 0 0 1 20.5 9.25v.96Q12 15.98 3.57 8.40ZM3.5 10.79Q12 17.47 20.5 12.39v2.36A5 5 0 0 1 15.5 19.75h-7a5 5 0 0 1-5-5Z"
            />
        </svg>
    );
}

/** The mark and the lowercase wordmark. */
export function Wordmark() {
    return (
        <span className="inline-flex items-center gap-2.5 text-logo font-semibold tracking-[-0.035em]" translate="no">
            <Mark className="h-5.5" />
            skrin
        </span>
    );
}
