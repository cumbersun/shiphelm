/**
 * Browser-level safety net for errors that React Error Boundaries cannot catch:
 * - unhandled Promise rejections
 * - window "error" events (sync script / resource failures)
 *
 * Intentionally does NOT show toast by default — API failures already toast via
 * `request` interceptors; double-notifying unhandledrejection would be noisy.
 * Logging here is the hook for future observability (Sentry, etc.).
 */

let installed = false;

function formatReason(reason: unknown): string {
    if (reason instanceof Error) {
        return reason.stack || reason.message || String(reason);
    }
    if (typeof reason === 'string') {
        return reason;
    }
    try {
        return JSON.stringify(reason);
    } catch {
        return String(reason);
    }
}

export function installGlobalErrorListeners() {
    if (installed || typeof window === 'undefined') return;
    installed = true;

    window.addEventListener('unhandledrejection', (event) => {
        console.error('[unhandledrejection]', formatReason(event.reason), event.reason);
    });

    window.addEventListener('error', (event) => {
        // Resource load errors (img/script) often have null error; still log message/target.
        if (event.error) {
            console.error('[window.error]', event.error);
            return;
        }
        const target = event.target;
        if (target && target !== window) {
            const el = target as HTMLElement & { src?: string; href?: string };
            console.error('[window.error] resource', {
                tag: el.tagName,
                src: el.src ?? el.href,
                message: event.message,
            });
            return;
        }
        console.error('[window.error]', event.message, {
            filename: event.filename,
            lineno: event.lineno,
            colno: event.colno,
        });
    });
}
