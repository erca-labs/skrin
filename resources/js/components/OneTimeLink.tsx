import { CopyIcon } from 'lucide-react';
import { type ReactNode, useState } from 'react';

import { Button } from '@/components/ui/button';
import { Alert } from '@/components/ui/alert';
import { copyText } from '@/lib/clipboard';

interface Props {
    title: string;
    /** A path on this server, such as /reset/…, or a full URL. */
    href: string;
    children?: ReactNode;
}

/** A link that was just made, with a button to copy it. Say so when it is shown only once. */
export function OneTimeLink({ title, href, children }: Props) {
    const [copied, setCopied] = useState(false);
    const url = href.startsWith('/') ? `${window.location.origin}${href}` : href;

    return (
        <Alert role="status" className="gap-y-3 py-3.5">
            <div className="grid gap-1">
                <p className="text-sm font-semibold">{title}</p>
                <p className="text-code break-all text-muted-foreground">{url}</p>
                {children && <p className="text-sm text-muted-foreground">{children}</p>}
            </div>
            <Button variant="outline" onClick={() => void copyText(url).then(setCopied)}>
                <CopyIcon aria-hidden="true" />
                {copied ? 'Copied' : 'Copy link'}
            </Button>
        </Alert>
    );
}
