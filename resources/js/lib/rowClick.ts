import type { MouseEvent } from 'react';

const controls = 'a, button, input, label, select, [role="menu"]';

/**
 * Lets a click anywhere on a row do what the row's name does. The name keeps the real link or
 * button, marked data-row-main, so the keyboard, long presses and middle clicks work as before.
 */
export function clickRowMain(event: MouseEvent<HTMLElement>) {
    const row = event.currentTarget;
    const target = event.target as HTMLElement;
    // React also sends clicks from the row's menu here, although the menu isn't inside the row.
    if (!row.contains(target) || target.closest(controls) || window.getSelection()?.toString()) {
        return;
    }
    const { shiftKey, metaKey, ctrlKey, detail } = event;
    row.querySelector('[data-row-main]')?.dispatchEvent(
        new window.MouseEvent('click', { bubbles: true, cancelable: true, shiftKey, metaKey, ctrlKey, detail }),
    );
}
