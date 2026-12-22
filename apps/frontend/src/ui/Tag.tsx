import type { ReactNode } from 'react';
import { cva, type VariantProps } from 'class-variance-authority';

export type TagStatusTone = 'success' | 'warning' | 'muted';
export type TagPriorityTone = 'p0' | 'p1' | 'p2' | 'p3';
export type TagCategoryTone = 'cyan' | 'teal' | 'green' | 'purple' | 'indigo' | 'olive' | 'amber' | 'pink' | 'slate';
export type TagMonoTone = 'brand' | 'space' | 'endpoint';
export type TagIconTone = 'department' | 'organization' | 'personal' | 'context';
export type TagTone = TagStatusTone | TagPriorityTone | TagCategoryTone | TagMonoTone | TagIconTone;
export type TagVariant = 'status' | 'statusAction' | 'statusIcon' | 'priority' | 'category' | 'mono' | 'icon';

export interface TagProps {
    children?: ReactNode;
    variant: TagVariant;
    tone: TagTone;
    leadingIcon?: ReactNode;
    trailingIcon?: ReactNode;
    className?: string;
}

const tagVariants = cva(
    'inline-flex w-fit items-center justify-center rounded-tag-pill font-tag text-tag font-medium px-tag-x py-tag-y gap-tag-gap whitespace-nowrap',
    {
        variants: {
            variant: {
                status: 'h-tag-default',
                statusAction: 'h-tag-default border border-solid',
                statusIcon: 'h-tag-default',
                priority: 'h-tag-default',
                category: 'h-tag-default',
                mono: 'h-tag-default',
                icon: 'h-tag-icon',
            },
            color: {
                statusSuccess: 'bg-tag-status-success-bg text-tag-status-success-fg',
                statusP0: 'bg-tag-priority-p0-bg text-tag-priority-p0-fg',
                statusWarning: 'bg-tag-status-warning-bg text-tag-status-warning-fg',
                statusMuted: 'bg-tag-status-muted-bg text-tag-status-muted-fg',
                statusActionSuccess: 'border-tag-status-success-border bg-tag-status-success-bg text-tag-status-success-fg',
                statusActionP0: 'border-tag-priority-p0-bg bg-tag-priority-p0-bg text-tag-priority-p0-fg',
                statusActionWarning: 'border-tag-status-warning-border bg-tag-status-warning-bg text-tag-status-warning-fg',
                statusActionMuted: 'border-tag-status-muted-border bg-tag-status-muted-bg text-tag-status-muted-fg',
                statusIconSuccess: 'bg-tag-status-success-bg text-tag-status-success-fg',
                statusIconWarning: 'bg-tag-status-warning-bg text-tag-status-warning-fg',
                statusIconMuted: 'bg-tag-status-muted-bg text-tag-status-muted-fg',
                priorityP0: 'bg-tag-priority-p0-bg text-tag-priority-p0-fg',
                priorityP1: 'bg-tag-priority-p1-bg text-tag-priority-p1-fg',
                priorityP2: 'bg-tag-priority-p2-bg text-tag-priority-p2-fg',
                priorityP3: 'bg-tag-priority-p3-bg text-tag-priority-p3-fg',
                categoryCyan: 'bg-tag-category-cyan-bg text-tag-category-cyan-fg',
                categoryTeal: 'bg-tag-category-teal-bg text-tag-category-teal-fg',
                categoryGreen: 'bg-tag-category-green-bg text-tag-category-green-fg',
                categoryPurple: 'bg-tag-category-purple-bg text-tag-category-purple-fg',
                categoryIndigo: 'bg-tag-category-indigo-bg text-tag-category-indigo-fg',
                categoryOlive: 'bg-tag-category-olive-bg text-tag-category-olive-fg',
                categoryAmber: 'bg-tag-category-amber-bg text-tag-category-amber-fg',
                categoryPink: 'bg-tag-category-pink-bg text-tag-category-pink-fg',
                categorySlate: 'bg-tag-category-slate-bg text-tag-category-slate-fg',
                monoBrand: 'bg-tag-mono-brand-bg text-tag-mono-brand-fg',
                monoSpace: 'bg-tag-mono-space-bg text-tag-mono-space-fg',
                monoEndpoint: 'bg-tag-mono-endpoint-bg text-tag-mono-endpoint-fg',
                iconDepartment: 'bg-tag-icon-department-bg text-tag-icon-department-fg',
                iconOrganization: 'bg-tag-icon-organization-bg text-tag-icon-organization-fg',
                iconPersonal: 'bg-tag-icon-personal-bg text-tag-icon-personal-fg',
                iconContext: 'bg-tag-icon-context-bg text-tag-icon-context-fg',
            },
        },
    },
);

type TagColorKey = NonNullable<VariantProps<typeof tagVariants>['color']>;

function joinClassNames(parts: Array<string | undefined | null | false>) {
    return parts.filter(Boolean).join(' ');
}

const VARIANT_COLOR_KEY: Record<TagVariant, Partial<Record<TagTone, TagColorKey>>> = {
    status: {
        success: 'statusSuccess',
        warning: 'statusWarning',
        muted: 'statusMuted',
        // 「已解决」等需要强调的终态复用 P0 红，见 entityListTagModel.BUG_STATUS_LABELS
        p0: 'statusP0',
    },
    statusAction: {
        success: 'statusActionSuccess',
        warning: 'statusActionWarning',
        muted: 'statusActionMuted',
        p0: 'statusActionP0',
    },
    statusIcon: {
        success: 'statusIconSuccess',
        warning: 'statusIconWarning',
        muted: 'statusIconMuted',
    },
    priority: {
        p0: 'priorityP0',
        p1: 'priorityP1',
        p2: 'priorityP2',
        p3: 'priorityP3',
    },
    category: {
        cyan: 'categoryCyan',
        teal: 'categoryTeal',
        green: 'categoryGreen',
        purple: 'categoryPurple',
        indigo: 'categoryIndigo',
        olive: 'categoryOlive',
        amber: 'categoryAmber',
        pink: 'categoryPink',
        slate: 'categorySlate',
    },
    mono: {
        brand: 'monoBrand',
        space: 'monoSpace',
        endpoint: 'monoEndpoint',
    },
    icon: {
        department: 'iconDepartment',
        organization: 'iconOrganization',
        personal: 'iconPersonal',
        context: 'iconContext',
    },
};

export function Tag({ children, variant, tone, leadingIcon, trailingIcon, className }: TagProps) {
    if (children === null || children === undefined || children === false || children === '') {
        return null;
    }
    const color = VARIANT_COLOR_KEY[variant][tone];

    if (!color) {
        throw new Error(`Unsupported tag tone \"${tone}\" for variant \"${variant}\"`);
    }

    return (
        <span className={joinClassNames([tagVariants({ variant, color }), className])}>
            {leadingIcon ? <span className="inline-flex h-tag-icon-size w-tag-icon-size items-center justify-center [&_svg]:h-full [&_svg]:w-full">{leadingIcon}</span> : null}
            <span>{children}</span>
            {trailingIcon ? <span className="inline-flex h-tag-chevron w-tag-chevron items-center justify-center [&_svg]:h-full [&_svg]:w-full">{trailingIcon}</span> : null}
        </span>
    );
}
