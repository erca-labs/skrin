import { CopyIcon } from 'lucide-react';
import { useState } from 'react';

import { Button } from '@/components/ui/button';
import { copyText } from '@/lib/clipboard';
import { cn } from '@/lib/utils';

interface Props {
    /** The command or address, shown and copied as it is. */
    code: string;
    /** What is copied, for screen readers, such as "the install command". */
    name: string;
    /** For the box around the code, when it sits on a grey surface. */
    className?: string;
}

/** Something to paste elsewhere, with a button to copy it. */
export function CopyableCode({ code, name, className }: Props) {
    const [copied, setCopied] = useState(false);

    return (
        <div className="flex min-w-0 flex-col items-start gap-2 sm:flex-row sm:items-center">
            <code
                className={cn(
                    'w-full min-w-0 rounded-md bg-muted px-3 py-2.5 text-code wrap-anywhere text-foreground',
                    className,
                )}
            >
                {code}
            </code>
            <Button
                variant="outline"
                className="shrink-0"
                aria-label={copied ? undefined : `Copy ${name}`}
                onClick={() => void copyText(code).then(setCopied)}
            >
                <CopyIcon aria-hidden="true" />
                {copied ? 'Copied' : 'Copy'}
            </Button>
        </div>
    );
}
