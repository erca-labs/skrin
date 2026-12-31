/**
 * Copies text and reports whether it worked. Browsers only offer navigator.clipboard
 * on HTTPS and localhost, so a server opened over plain HTTP on the home network
 * needs the older copy command.
 */
export async function copyText(text: string): Promise<boolean> {
    if (navigator.clipboard) {
        try {
            await navigator.clipboard.writeText(text);

            return true;
        } catch {
            // Blocked by the browser: try the older command below.
        }
    }

    return copyWithCommand(text);
}

function copyWithCommand(text: string): boolean {
    // A selected span, not a focused textarea: open menus and dialogs take focus back.
    const span = document.createElement('span');
    span.textContent = text;
    span.style.cssText = 'position:fixed;top:0;opacity:0;white-space:pre;user-select:text;-webkit-user-select:text';
    document.body.append(span);

    const selection = window.getSelection();
    const range = document.createRange();
    range.selectNodeContents(span);
    selection?.removeAllRanges();
    selection?.addRange(range);

    try {
        return document.execCommand('copy');
    } catch {
        return false;
    } finally {
        selection?.removeAllRanges();
        span.remove();
    }
}
