import { createContext, type ReactNode, useContext } from 'react';
import { createPortal } from 'react-dom';

/** The place beside the tab bar where the open page puts its main action. */
export const PhoneActionSlot = createContext<HTMLElement | null>(null);

/**
 * Shows a page's main action as the round button beside the tab bar on a phone. Wider screens have the
 * same action at the top of the page, marked max-md:hidden.
 */
export function PhoneAction({ children }: { children: ReactNode }) {
    const slot = useContext(PhoneActionSlot);

    return slot && createPortal(children, slot);
}
