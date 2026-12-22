import { IconPalette } from '@/ui/icons';
/**
 * @file src/views/project-space/QueryViewAppearancePopover.tsx
 * @module query-views
 * @description 视图行首颜色规则与图例。
 * @owner hankin
 */
import { Popover } from '@gate/popover';
import { useState } from 'react';
import { Button, Radio } from '@gate/gate-ui';

import { MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME } from '@/components/advanced-entity/managementListStyles';
import type { QueryViewSettings } from '@/api/queryViewManagementApi';
import { getViewRowColorLegends } from './queryViewRowColors';
import './queryViewRowColors.css';

const rules = [{ value: 'none', label: '不设置' }, { value: 'priority', label: '按优先级' }, { value: 'status', label: '按状态' }, { value: 'type', label: '按工作项类型' }] as const;
export function QueryViewAppearancePopover({ color, entity, onChange, onOpenChange, position = 'bottom-start' }: { onOpenChange?: (open: boolean) => void; entity?: string; color: QueryViewSettings['color']; onChange: (color: QueryViewSettings['color']) => void; position?: 'top-start' | 'bottom-start' }) {
    const [opened, setOpened] = useState(false);
    const legends = getViewRowColorLegends(entity);
    const selectedRule = rules.find(rule => rule.value === color);
    const triggerLabel = selectedRule && selectedRule.value !== 'none' ? `颜色：${selectedRule.label}` : '设置颜色';
    return <Popover mode="click" opened={opened} onOpenChange={(next) => { setOpened(next); onOpenChange?.(next); }} position={position} withinPortal zIndex={1400} content={<div className="box-border flex w-[320px] max-w-[calc(100vw-32px)] flex-col gap-5 rounded-[12px] border border-solid border-[var(--color-line-divider-strong)] bg-[var(--color-bg-primary)] p-4 shadow-lg">
        <span className="font-semibold text-[var(--color-text-text-primary)]">设置行颜色</span>
        <Radio.Group aria-label="行颜色规则" value={color} onChange={(value) => onChange(value as QueryViewSettings['color'])}>
            <div className="flex flex-col gap-5 px-2">
                {rules.map((rule) => <Radio key={rule.value} className="query-view-color-radio" value={rule.value} label={rule.label} size={16} textSize={13} gap={8} />)}
            </div>
        </Radio.Group>
        {color !== 'none' ? <div aria-label="颜色图例" className="flex flex-wrap gap-x-3 gap-y-2 text-[12px] text-[var(--color-text-text-secondary)]">
            {legends[color].map((entry) => <span key={entry.label} className="inline-flex items-center gap-1 whitespace-nowrap"><span aria-hidden className="size-[10px] shrink-0 rounded-[2px]" style={{ backgroundColor: entry.color }} />{entry.label}</span>)}
        </div> : null}
    </div>}><span className="inline-flex"><Button type="text" size="xs" h={32} radius={99} className={MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME} aria-expanded={opened} leftSection={<IconPalette size={14} stroke={1.5} aria-hidden="true" />}>{triggerLabel}</Button></span></Popover>;
}
