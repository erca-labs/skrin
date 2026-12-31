import { Link } from '@inertiajs/react';
import { ChevronLeftIcon } from 'lucide-react';
import { createContext, type ReactNode, useContext } from 'react';
import { createPortal } from 'react-dom';

import { Button } from '@/components/ui/button';

/** The place at the top of the screen where the open page puts its own bar on a phone. */
export const PhoneBarSlot = createContext<HTMLElement | null>(null);

interface Props {
    back: { href: string; label: string };
    /** The page's menu, at the right. */
    children?: ReactNode;
}

/** The top of a page inside a section on a phone: the way back, and what can be done with the page. */
export function PhoneBar(props: Props) {
    const slot = useContext(PhoneBarSlot);

    return slot && createPortal(<PhoneBarButtons {...props} />, slot);
}

export function PhoneBarButtons({ back, children }: Props) {
    return (
        <div
            data-phone-bar
            className="flex items-center justify-between bg-linear-to-b from-card from-40% px-5 pt-2 pb-1 *:pointer-events-auto"
        >
            <Button asChild variant="float" aria-label={`Back to ${back.label}`}>
                <Link href={back.href}>
                    <ChevronLeftIcon aria-hidden="true" />
                </Link>
            </Button>
            {children}
        </div>
    );
}
