import type { ReactNode } from 'react';
import { Tooltip } from '@gate/gate-ui';
import { Tag } from '@/ui/Tag';
import '@/components/advanced-entity/RequirementMultiValueCell.css';

type ResourcePoolCompactTagItem = {
    label: string;
    tooltipLabel?: string;
    isActive?: boolean;
};

/**
 * 资源池行内编辑器的值展示，视觉与需求列表多值单元格一致：
 * 中性单色标签 + 「+N」计数（悬停高亮），空值为次级色文字，不再使用灰色胶囊。
 */
export function ResourcePoolCompactTagList({
    ariaLabel,
    items,
    emptyLabel,
    tooltipContent,
}: {
    ariaLabel: string;
    items: ResourcePoolCompactTagItem[];
    emptyLabel: string;
    tooltipContent?: ReactNode;
}) {
    if (items.length === 0) {
        return <span className="text-[13px] font-normal leading-6 text-[var(--color-text-text-tertiary)]">{emptyLabel}</span>;
    }

    const [first, ...remaining] = items;
    const tooltipLabel = (
        <span className="flex flex-col items-start gap-1">
            {items.map((item, index) => (
                <span key={`${item.label}-${index}`}>{item.tooltipLabel ?? item.label}</span>
            ))}
        </span>
    );

    return (
        <Tooltip label={tooltipContent ?? tooltipLabel}>
            <span role="list" aria-label={ariaLabel} className="requirement-multi-trigger inline-flex w-auto max-w-full">
                <span role="listitem" className="min-w-0 max-w-full">
                    <Tag variant="mono" tone="brand" className="requirement-multi-tag requirement-business-tag box-border max-w-full [&>span]:min-w-0">
                        <span className={`block max-w-full truncate${first.isActive ? ' underline underline-offset-2' : ''}`}>
                            {first.label}
                        </span>
                    </Tag>
                </span>
                {remaining.length > 0 ? (
                    <span role="listitem" className="requirement-multi-count">+{remaining.length}</span>
                ) : null}
            </span>
        </Tooltip>
    );
}
