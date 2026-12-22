import '@/ui/detailSectionActionButton.css';
import type { ReactNode } from 'react';
import { Tooltip } from '@gate/gate-ui';

export function requirementSectionActionButtonClass(active?: boolean) {
    return `detail-section-action-button${active ? ' detail-section-action-button-selected' : ''}`;
}

export function RequirementSectionActionButton({
    title,
    disabled,
    active,
    children,
    onClick,
    className,
}: {
    title: string;
    disabled?: boolean;
    active?: boolean;
    children: ReactNode;
    onClick?: () => void;
    className?: string;
}) {
    return (
        <Tooltip label={title}>
            <button
                type="button"
                disabled={disabled}
                aria-label={title}
                aria-pressed={active}
                className={`${requirementSectionActionButtonClass(active)}${className ? ` ${className}` : ''}`}
                onClick={onClick}
            >
                {children}
            </button>
        </Tooltip>
    );
}
