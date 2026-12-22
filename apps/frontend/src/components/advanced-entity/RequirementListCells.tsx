import { useState } from 'react';
import { Tooltip } from '@gate/gate-ui';
import { AvatarStack, type AvatarStackItem } from '@/ui/AvatarStack';
import { RequirementPeopleCell } from './RequirementPeopleCell';
import { Tag } from '@/ui/Tag';
import { formatRequirementListTime } from './requirementListPresentation';

/** 两个需求列表入口共用展示，不参与字段解析、权限或编辑。 */
export function RequirementListPeopleCell({ items, roleLabel, enhanced = false }: { items: AvatarStackItem[]; roleLabel: string; enhanced?: boolean }) {
    if (enhanced) return <RequirementPeopleCell items={items} roleKey={roleLabel} />;
    return <AvatarStack className="align-middle text-[13px]" items={items} maxVisible={3} size={20} overlap emptyText="-" ariaLabel={`查看 ${roleLabel} 成员`} />;
}

export function RequirementBusinessLineCell({ value }: { value: string }) {
    if (!value || value === '-') return <span className="text-[13px] text-[var(--color-text-text-tertiary)]">-</span>;
    return <span className="inline-flex max-w-full min-w-0 items-center gap-1 overflow-hidden align-middle" title={value}>
        {value.split('、').map((name, index) => <Tag key={`${index}-${name}`} variant="mono" tone="brand" className="min-w-0 max-w-full shrink-0"><span className="truncate">{name}</span></Tag>)}
    </span>;
}

export function RequirementListTimeCell({ value, includeTime = false, fallback = '-', enhanced = false }: { value: unknown; includeTime?: boolean; fallback?: string; enhanced?: boolean }) {
    const formatted = formatRequirementListTime(value, includeTime);
    if (enhanced) return <RequirementTimeDisplay formatted={formatted} includeTime={includeTime} fallback={fallback} />;
    return <span className={`text-[12px] font-normal ${formatted ? 'text-[var(--color-text-text-primary)]' : 'text-[var(--color-text-text-tertiary)]'}`}>{formatted ?? fallback}</span>;
}

function RequirementTimeDisplay({ formatted, includeTime, fallback }: { formatted?: string; includeTime: boolean; fallback: string }) {
    const [opened, setOpened] = useState(false);
    const textClass = 'inline-block max-w-full overflow-hidden text-ellipsis align-middle rounded text-[13px] font-normal tabular-nums whitespace-nowrap text-[var(--color-text-text-primary)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--color-text-text-primary)]';
    if (!formatted) return <span className="text-[13px] font-normal text-[var(--color-text-text-tertiary)]">{fallback}</span>;
    if (!includeTime) return <time dateTime={formatted} className={textClass}>{formatted}</time>;
    const fullTime = `${formatted} · UTC+08:00（北京时间）`;
    return <Tooltip label={fullTime} opened={opened} events={{ hover: false, focus: false }}
        position="bottom-start" multiline zIndex={1400}
        classNames={{ tooltip: 'requirement-toolbar-summary-tooltip' }}>
        <time dateTime={`${formatted.replace(' ', 'T')}+08:00`} tabIndex={0}
            aria-label={fullTime} className={textClass}
            onMouseEnter={() => setOpened(true)} onMouseLeave={() => setOpened(false)}
            onFocus={() => setOpened(true)} onBlur={() => setOpened(false)}
            onClick={(event) => { event.stopPropagation(); setOpened(true); }}
            onKeyDown={(event) => {
                if (event.key === 'Escape' && opened) {
                    event.preventDefault(); event.stopPropagation(); setOpened(false);
                }
                if (event.key === 'Enter' || event.key === ' ') {
                    event.preventDefault(); event.stopPropagation(); setOpened(true);
                }
            }}
        >{formatted.slice(0, 16)}</time>
    </Tooltip>;
}
