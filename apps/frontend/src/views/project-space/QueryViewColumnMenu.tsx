import { IconDots } from '@/ui/icons';
/**
 * @file src/views/project-space/QueryViewColumnMenu.tsx
 * @module query-views
 * @description 视图表头菜单：插入、排序、筛选、分组、冻结与列编辑。
 * @owner hankin
 */
import { COMPACT_DIALOG_CLASS_NAMES, COMPACT_DIALOG_FOOTER_CLASS_NAME } from '@/ui/compactDialogStyles';
import { useState } from 'react';
import { Button, Input, Modal, NumberInput } from '@gate/gate-ui';

import { PopupMenu } from '@/ui';
import type { EntityColumnConfig, EntityFieldDef } from '@/components/advanced-entity/advancedEntityTypes';
import styles from './QueryViewDataTableHeader.module.css';
export type ColumnCommand = { type: 'hide' | 'freeze' | 'filter' | 'group' | 'reset'; key: string }
    | { type: 'sort'; key: string; direction: 'asc' | 'desc' }
    | { type: 'insert'; key: string; target: string; side: 'left' | 'right' }
    | { type: 'edit'; key: string; name: string; width: number };
export function QueryViewColumnMenu({ columnKey, label, width, defaultWidth, minWidth = 60, maxWidth = 480, config, columns, field, grouped, required, onCommand }: {
    columnKey: string; label: string; width: number; defaultWidth: number; minWidth?: number; maxWidth?: number; config: EntityColumnConfig;
    columns: Array<{ key: string; label: string }>; field?: EntityFieldDef; grouped: boolean; required: boolean;
    onCommand: (command: ColumnCommand) => void;
}) {
    const [panel, setPanel] = useState<'main' | 'left' | 'right'>('main');
    const [open, setOpen] = useState(false);
    const [editing, setEditing] = useState(false);
    const [name, setName] = useState(label);
    const [nextWidth, setWidth] = useState(width);
    const hidden = columns.filter((c) => !config.visible.includes(c.key));
    const command = (value: ColumnCommand) => { onCommand(value); setOpen(false); };
    const itemClass = 'w-full cursor-pointer rounded-[6px] border-0 bg-transparent px-2 py-2 text-start text-[13px] hover:bg-[var(--color-bg-secondary)] disabled:cursor-not-allowed disabled:opacity-40';
    return <span className={`${styles.menu} inline-flex shrink-0`} data-open={open} onClick={(e) => e.stopPropagation()} draggable={false} onDragStart={(e) => e.stopPropagation()}>
        <PopupMenu open={open} onOpenChange={(value) => { setOpen(value); if (!value) setPanel('main'); }}><PopupMenu.Trigger>
            <button type="button" aria-label={`${label}列菜单`} className="inline-flex size-5 cursor-pointer items-center justify-center rounded border-0 bg-transparent p-0 text-[var(--color-text-text-secondary)]"><IconDots size={14} aria-hidden="true" /></button>
        </PopupMenu.Trigger><PopupMenu.Content popupRender={() => <div className="flex w-[220px] flex-col gap-0.5">
            {panel !== 'main' ? <><button type="button" className={itemClass} onClick={() => setPanel('main')}>返回列菜单</button>{hidden.length ? hidden.map((c) => <button type="button" key={c.key} className={itemClass} onClick={() => command({ type: 'insert', key: c.key, target: columnKey, side: panel })}>{c.label}</button>) : <span className="p-2 text-[12px]">所有字段均已显示</span>}</> : <>
                <button type="button" className={itemClass} disabled={required} onClick={() => setPanel('left')}>向左插入列 ›</button>
                <button type="button" className={itemClass} onClick={() => setPanel('right')}>向右插入列 ›</button>
                <button type="button" className={itemClass} disabled={!field?.sortable} onClick={() => command({ type: 'sort', key: columnKey, direction: 'asc' })}>以此列升序排序</button>
                <button type="button" className={itemClass} disabled={!field?.sortable} onClick={() => command({ type: 'sort', key: columnKey, direction: 'desc' })}>以此列降序排序</button>
                <button type="button" className={itemClass} disabled={!field?.operators.length} onClick={() => command({ type: 'filter', key: columnKey })}>以此筛选</button>
                <button type="button" className={itemClass} disabled={!field?.groupable} onClick={() => command({ type: 'group', key: columnKey })}>{grouped ? '取消以此分组' : '以此分组'}</button>
                <button type="button" className={itemClass} onClick={() => command({ type: 'freeze', key: columnKey })}>{config.fixedLeft?.[config.fixedLeft.length - 1] === columnKey ? '取消冻结列' : '冻结至此列'}</button>
                <button type="button" className={itemClass} onClick={() => { setName(label); setWidth(width); setEditing(true); setOpen(false); }}>编辑列</button>
                <button type="button" className={`${itemClass} text-[var(--color-function-error)]`} disabled={required} onClick={() => command({ type: 'hide', key: columnKey })}>隐藏列</button>
            </>}
        </div>} /></PopupMenu>
        <Modal opened={editing} onClose={() => setEditing(false)} title="编辑列" type="sm" classNames={{ ...COMPACT_DIALOG_CLASS_NAMES, content: `${COMPACT_DIALOG_CLASS_NAMES.content} !w-[480px]` }}>
            <div className="flex flex-col gap-5 text-[13px]"><label className="flex flex-col gap-2"><span>列名</span><Input aria-label="列名" autoFocus data-autofocus value={name} maxLength={50} onChange={(e) => setName(e.currentTarget.value)} /></label><label className="flex flex-col gap-2"><span>列宽（{minWidth}–{maxWidth}px）</span><NumberInput className="[--gui-numberInput-step-h:20px] [--gui-numberInput-step-size:12px]" aria-label="列宽" value={nextWidth} min={minWidth} max={maxWidth} onChange={(v) => setWidth(Number(v) || minWidth)} /></label>
                <Button type="text" size="xs" h={28} className="self-start !px-0 !text-[12px]" onClick={() => { command({ type: 'reset', key: columnKey }); setName(columns.find((c) => c.key === columnKey)?.label ?? label); setWidth(defaultWidth); setEditing(false); }}>恢复默认</Button></div>
            <Modal.Footer className={COMPACT_DIALOG_FOOTER_CLASS_NAME}><Button type="secondary" h={32} radius={99} onClick={() => setEditing(false)}>取消</Button><Button type="primary" h={32} radius={99} disabled={!name.trim()} onClick={() => { command({ type: 'edit', key: columnKey, name: name.trim(), width: Math.max(minWidth, Math.min(maxWidth, nextWidth)) }); setEditing(false); }}>确定</Button></Modal.Footer>
        </Modal>
    </span>;
}
