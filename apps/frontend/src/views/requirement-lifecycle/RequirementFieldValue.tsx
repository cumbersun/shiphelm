import type { ReactNode } from 'react';
import type { Priority } from '@/types/requirementWorkflow';
import { RequirementStatusIcon, resolveRequirementStatusPresentation } from './RequirementStatusIcon';

/** Shared read-only presentation; editing belongs to the detail field trigger. */
export function RequirementFieldValue({ icon, label }: { icon: ReactNode; label: string }) {
    return (
        <span className="requirement-field-value inline-flex h-6 min-w-0 max-w-full items-center gap-1 text-[12px] font-normal leading-[1.3] text-[var(--color-icon-icon-secondary)]">
            <span className="inline-flex size-4 shrink-0 items-center justify-center [&>svg]:!size-4 [&>svg]:shrink-0" aria-hidden>{icon}</span>
            <span className="min-w-0 truncate">{label}</span>
        </span>
    );
}

export function RequirementStatusValue({ status, label }: { status: string; label: string }) {
    const presentation = resolveRequirementStatusPresentation(status, label);
    return <RequirementFieldValue icon={<RequirementStatusIcon status={status} label={label} />} label={presentation.label} />;
}

export function RequirementPriorityValue({ priority, label }: { priority: Priority; label?: string }) {
    return <RequirementFieldValue icon={<RequirementPriorityIcon priority={priority} />} label={label ?? priority} />;
}

export function RequirementPriorityIcon({ priority }: { priority: Priority }) {
    if (priority === 'P0') {
        return (
            <svg width="16" height="16" viewBox="0 0 20 20" fill="none" aria-hidden>
                <path d="M10.0002 13.0835C10.5292 13.0837 10.9579 13.5123 10.9581 14.0413C10.9581 14.5705 10.5293 14.9998 10.0002 15C9.47096 15 9.04157 14.5706 9.04157 14.0413C9.04175 13.5122 9.47107 13.0835 10.0002 13.0835Z" fill="var(--color-text-text-error,#F7594B)" />
                <path d="M10.7506 12.1672H9.24991V8.1665H10.7506V12.1672Z" fill="var(--color-text-text-error,#F7594B)" />
                <path d="M10.0002 2.58301C10.271 2.58314 10.5209 2.72953 10.6537 2.96549L18.1537 16.2988C18.2843 16.531 18.2816 16.8151 18.1472 17.0451C18.0127 17.275 17.7666 17.4169 17.5002 17.417H2.50023C2.23383 17.417 1.98698 17.275 1.85245 17.0451C1.71812 16.8151 1.71619 16.5309 1.84675 16.2988L9.34675 2.96549L9.40128 2.88167C9.54179 2.69538 9.76307 2.58301 10.0002 2.58301ZM3.78279 15.9163H16.2177L10.0002 4.86247L3.78279 15.9163Z" fill="var(--color-text-text-error,#F7594B)" />
            </svg>
        );
    }
    if (priority === 'P1') {
        return (
            <svg width="16" height="16" viewBox="0 0 20 20" fill="none" aria-hidden>
                <rect x="4" y="11" width="2" height="6" rx="1" fill="var(--color-text-text-error,#F7594B)" />
                <rect x="9" y="7" width="2" height="10" rx="1" fill="var(--color-text-text-error,#F7594B)" />
                <rect x="14" y="3" width="2" height="14" rx="1" fill="var(--color-text-text-error,#F7594B)" />
            </svg>
        );
    }
    if (priority === 'P2') {
        return (
            <svg width="16" height="16" viewBox="0 0 20 20" fill="none" aria-hidden>
                <rect x="4" y="11" width="2" height="6" rx="1" fill="var(--color-text-text-warning,#FF9447)" />
                <rect x="9" y="7" width="2" height="10" rx="1" fill="var(--color-text-text-warning,#FF9447)" />
                <rect x="14" y="3" width="2" height="14" rx="1" fill="var(--color-icon-icon-tertiary,#C4C7CA)" fillOpacity={0.4} />
            </svg>
        );
    }
    return (
        <svg width="16" height="16" viewBox="0 0 20 20" fill="none" aria-hidden>
            <rect x="4" y="11" width="2" height="6" rx="1" fill="var(--color-text-text-success,#2BC235)" />
            <rect x="9" y="7" width="2" height="10" rx="1" fill="var(--color-icon-icon-tertiary,#C4C7CA)" fillOpacity={0.4} />
            <rect x="14" y="3" width="2" height="14" rx="1" fill="var(--color-icon-icon-tertiary,#C4C7CA)" fillOpacity={0.4} />
        </svg>
    );
}
