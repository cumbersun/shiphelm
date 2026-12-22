import { IconChevronDown, IconTypography, IconCalendarWeek, IconHash, IconLink, IconUser, IconCircleChevronDown } from '@/ui/icons';
import { isReplacedPersonnelShortcut } from './selectionFilterValue';
/**
 * @file src/components/advanced-entity/ViewFieldPicker.tsx
 * @module query-views
 * @description 视图字段搜索面板，仅展示当前数据源工作项类型的字段。
 * @owner hankin
 */
import { createContext, useContext, useState } from 'react';
import { Popover } from '@gate/popover';
import { Button } from '@gate/gate-ui';

import { SearchInput } from '@/ui';
import type { EntityFieldDef } from './advancedEntityTypes';
import { getViewGroupFieldLabel } from './viewGroupFieldModel';
import { EmptyState } from '@/ui/EmptyState';
import { FieldTypeTabs } from './FieldTypeSelect';
import { groupFieldsByType, isFieldVisibleInPicker, matchesFieldType, type FieldTypeCategory } from './fieldTypeCategory';
import styles from './FieldTypeSelect.module.css';
export const ViewFieldPickerContext = createContext<{ entityLabel: string } | undefined>(undefined);
export function useViewFieldPicker() { return useContext(ViewFieldPickerContext); }
/** Preserve view source restrictions when reusing list editors; keep legacy selected fields readable. */
export function useViewFieldOptions(fields: EntityFieldDef[], selectedKeys: string[]) {
    const scope = useViewFieldPicker();
    if (!scope) return fields;
    return fields.filter((field) => selectedKeys.includes(field.key) || (isFieldVisibleInPicker(field) && !/^view_(task|bug|project)__/.test(field.key)))
        .map((field) => ({ ...field, label: getViewGroupFieldLabel(field.key, field.label, scope.entityLabel) }));
}

export function ViewFieldPicker({ fields, value, onChange, mode, disabledKeys = [] }: {
    fields: EntityFieldDef[]; value?: string; onChange: (key: string) => void;
    mode: 'filter' | 'sort' | 'group'; disabledKeys?: string[];
}) {
    const scope = useViewFieldPicker();
    const [open, setOpen] = useState(false);
    const [keyword, setKeyword] = useState('');
    const [category, setCategory] = useState<FieldTypeCategory>('all');
    const source = scope?.entityLabel ?? '工作项';
    const available = fields.filter((field) => isFieldVisibleInPicker(field) && !/^view_(task|bug|project)__/.test(field.key)
        && (mode !== 'filter' || (!field.groupOnly && field.key !== 'mine_created' && !isReplacedPersonnelShortcut(field.key, fields))));

    const matching = available.filter((field) => matchesFieldType(field, category, keyword));
    const groups = category === 'all' ? groupFieldsByType(matching) : [{ value: category, label: '', fields: matching }];
    const selected = fields.find((f) => f.key === value);
    const panel = <div className="flex w-[min(400px,calc(100vw-32px))] flex-col gap-2 rounded-[8px] border border-solid border-[var(--color-line-divider-strong)] bg-[var(--color-bg-primary)] p-3 shadow-md">
        <SearchInput size="xs" aria-label="搜索字段" placeholder="搜索字段" value={keyword} onChange={(e) => { setKeyword(e.target.value); setCategory('all'); }} onClear={() => setKeyword('')} />
        <FieldTypeTabs fields={available} value={category} onChange={setCategory} />
        <div className="max-h-[260px] overflow-y-auto">{matching.length ? groups.map((group) => <div key={group.value} role={group.label ? 'group' : undefined} aria-label={group.label ? `${group.label}字段` : undefined}>
            {group.label ? <div className={styles.groupLabel}>{group.label}</div> : null}
            {group.fields.map((f) => <button type="button" key={f.key} disabled={disabledKeys.includes(f.key)} aria-pressed={f.key === value}
                className="flex w-full cursor-pointer items-center rounded-[6px] border-0 bg-transparent px-2 py-2 text-start text-[13px] hover:bg-[var(--color-bg-secondary)] disabled:cursor-not-allowed disabled:opacity-40"
                title={disabledKeys.includes(f.key) ? '已添加该字段' : f.label} onClick={() => { onChange(f.key); setOpen(false); }}><span className="me-2 inline-flex text-[var(--color-text-text-tertiary)]">{f.type === 'date' ? <IconCalendarWeek size={14} aria-hidden="true" /> : f.type === 'number' ? <IconHash size={14} aria-hidden="true" /> : f.type === 'user' ? <IconUser size={14} aria-hidden="true" /> : (f.type === 'relation' || f.related) ? <IconLink size={14} aria-hidden="true" /> : (f.type === 'enum' || f.type === 'boolean') ? <IconCircleChevronDown size={14} aria-hidden="true" /> : <IconTypography size={14} aria-hidden="true" />}</span>{f.label}</button>)}</div>) : <EmptyState variant="compact" label="暂无匹配字段" className="p-3" />}</div>
    </div>;
    return <Popover mode="click" opened={open} onOpenChange={(next) => { setOpen(next); if (!next) { setKeyword(''); setCategory('all'); } }} position="bottom-start" withinPortal zIndex={1600} content={panel}>
        <span className="inline-flex min-w-0 flex-1"><Button type="secondary" size="xs" h={28} radius={6} className="w-full min-w-0" rightSection={<IconChevronDown size={12} aria-hidden="true" />}>{selected ? getViewGroupFieldLabel(selected.key, selected.label, source) : `请选择${mode === 'sort' ? '排序项' : mode === 'group' ? '分组项' : '筛选字段'}`}</Button></span>
    </Popover>;
}
