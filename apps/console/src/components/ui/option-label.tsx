import type { ReactNode } from 'react';
import { IconAlertCircle } from './icons';
export interface Option { value: string; label: string; icon?: typeof IconAlertCircle; iconTone?: string; description?: string }
export function OptionIcon({ option, className }: { option?: Option; className?: string }) {
    const Icon = option?.icon ?? IconAlertCircle;
    return <Icon aria-hidden="true" data-icon-tone={option?.iconTone} className={className} />;
}

/** One presentation for option values in controls, tables and details. */
export function OptionLabel({ options, value, fallback, children }: { options: readonly Option[]; value: string; fallback?: string; children?: ReactNode }) {
    const option = options.find(item => item.value === value);
    return <span className="option-label"><OptionIcon option={option} /><span>{option?.label ?? fallback ?? value}{children}</span></span>;
}
