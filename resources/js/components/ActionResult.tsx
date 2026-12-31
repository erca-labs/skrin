import { CircleAlertIcon } from 'lucide-react';
import type { ReactNode } from 'react';

import { Alert } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';

export interface FailedItem {
    path: string;
    name: string;
    reason: string;
}

interface Props {
    message: string;
    failed: FailedItem[];
    /** A next step, such as a link to Trash. */
    action?: ReactNode;
    onDismiss: () => void;
}

/** Says how an action on several items went, and names each item it left alone and why. */
export function ActionResult({ message, failed, action, onDismiss }: Props) {
    if (failed.length === 0) {
        return (
            <Alert role="status">
                <p className="text-sm">{message}</p>
                <div className="flex items-center gap-4">
                    {action}
                    <Button variant="link" onClick={onDismiss}>
                        Dismiss
                    </Button>
                </div>
            </Alert>
        );
    }

    return (
        <Alert role="alert" className="sm:items-start">
            <div className="grid gap-2">
                <p className="flex items-start gap-2 text-sm font-semibold text-down-text">
                    <CircleAlertIcon aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
                    {message}
                </p>
                <ul className="grid gap-1 pl-6 text-sm">
                    {failed.map((item) => (
                        <li key={item.path} className="min-w-0 break-words">
                            <span className="font-medium">{item.name}</span>
                            <span className="text-muted-foreground"> · {item.reason}</span>
                        </li>
                    ))}
                </ul>
            </div>
            <div className="flex items-center gap-4 pl-6 sm:pl-0">
                {action}
                <Button variant="link" onClick={onDismiss}>
                    Dismiss
                </Button>
            </div>
        </Alert>
    );
}
