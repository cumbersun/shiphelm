import type { ReactNode } from 'react';
export function Badge({ children }: { children: ReactNode }) {
    return (
        <span className="inline-flex max-w-full items-center rounded-md bg-muted/50 px-2 py-0.5 text-caption font-medium">
            {children}
        </span>
    );
}
