import type { ReactNode } from 'react';
import { PropertyOptionCheck } from './PropertyIcons';

/** Keep the current-value check separate from each option's business icon. */
export function PropertySelectOption({ checked, children }: { checked?: boolean; children: ReactNode }) {
    return <span className="flex w-full min-w-0 items-center gap-2">
        <span className="flex min-w-0 flex-1 items-center gap-1">{children}</span>
        <PropertyOptionCheck checked={Boolean(checked)} />
    </span>;
}
