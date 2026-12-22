/** React dev logging patterns for intentional throw assertions */
const SUPPRESSED_ERROR_PATTERNS = [
    /must be used within/i,
    /is required as a child/i,
    /Unsupported tag tone/i,
    /The above error occurred/i,
    /Consider adding an error boundary/i,
    /React will try to recreate this component tree/i,
    /Visit https:\/\/reactjs\.org\/link\/error-boundaries/i,
];

function textFromArg(arg: unknown): string {
    if (typeof arg === 'string') return arg;
    if (arg instanceof Error) return `${arg.message}\n${arg.stack ?? ''}`;
    if (arg && typeof arg === 'object' && 'message' in arg) {
        return String((arg as { message: unknown }).message);
    }
    try {
        return String(arg);
    } catch {
        return '';
    }
}

function shouldSuppress(args: unknown[]): boolean {
    const joined = args.map(textFromArg).join(' ');
    return SUPPRESSED_ERROR_PATTERNS.some((re) => re.test(joined));
}

/**
 * Install once from setup.ts. Filters React's noisy logs from expected throw tests.
 * Unexpected errors still pass through to the original console.error.
 */
export function installExpectedErrorFilter() {
    const targets: Array<{ error: (...args: unknown[]) => void }> = [console];
    if (
        typeof globalThis.window !== 'undefined' &&
        globalThis.window.console &&
        globalThis.window.console !== console
    ) {
        targets.push(globalThis.window.console);
    }

    for (const target of targets) {
        const originalError = target.error.bind(target);
        target.error = (...args: unknown[]) => {
            if (shouldSuppress(args)) return;
            originalError(...args);
        };
    }
}
