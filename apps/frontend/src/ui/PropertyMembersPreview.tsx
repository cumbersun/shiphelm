import type { ReactNode } from 'react';
import { PropertyOverflowPopover } from './PropertyOverflowPopover';
import { PropertyMembersList, type PropertyMember } from './PropertyMembersList';

/** Avatar-only values preview full names; clicking still opens the field editor. */
export function PropertyMembersPreview({ users, children, disabled = false, readOnly = false, className = '' }: {
    users: PropertyMember[];
    children: ReactNode;
    disabled?: boolean;
    readOnly?: boolean;
    className?: string;
}) {
    const available = !disabled && users.length > 0;
    return <PropertyOverflowPopover passive disabled={!available} label={`已选人员 · 共 ${users.length} 人`}
        className="w-full flex-1" content={<PropertyMembersList users={users} />}>
        <span className={`flex w-full min-w-0 flex-1 items-center rounded-full focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--color-text-text-secondary)] ${className}`}
            tabIndex={readOnly && available ? 0 : undefined}
            aria-label={readOnly && available ? '查看已选人员' : undefined}>
            {children}
        </span>
    </PropertyOverflowPopover>;
}
