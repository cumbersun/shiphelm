/** 多空间数据源：先选择空间，再选择统一的工作项类型。 */
import { useState } from 'react';
import { useFilterDropdown } from './FilterEditingContext';
import { CascaderSelect } from '@/ui/CascaderSelect';
import { InlineLoading } from '@/ui/InlineLoading';
import { EmptyState } from '@/ui/EmptyState';
import { IconChevronDown, IconX } from '@/ui/icons';
import type { EntityKind, SelectOption } from './advancedEntityTypes';

export function ViewSourcePicker({ ownerSpaceId, sourceSpaceId, sourceSpaceIds, entity, spaces, entities, disabled, compact = false, loading = false, loadError = false, onChange }: {
    ownerSpaceId: string;
    sourceSpaceId?: string;
    sourceSpaceIds?: string[];
    entity?: EntityKind;
    spaces: SelectOption[];
    entities: Array<{ value: EntityKind; label: string }>;
    disabled: boolean;
    compact?: boolean;
    loading?: boolean;
    loadError?: boolean;
    onChange: (spaceIds: string[], entity: EntityKind) => void;
}) {
    const [opened, setOpened] = useState(false);
    const dropdown = useFilterDropdown(() => { setOpened(false); dropdown.onOpenChange(false); });
    const selectedSpaces = entity ? sourceSpaceIds ?? [sourceSpaceId || ownerSpaceId] : [];
    const types = selectedSpaces.length ? entities.filter(type => type.value === entity) : entities;
    const options = spaces.filter(space => !selectedSpaces.includes(space.value))
        .sort((left, right) => Number(right.value === ownerSpaceId) - Number(left.value === ownerSpaceId)).map(space => ({
        ...space, nonSelectable: false, children: types,
    }));
    const typeLabel = entities.find(type => type.value === entity)?.label ?? entity;
    return <CascaderSelect opened={opened} onOpenChange={(next) => { setOpened(next); dropdown.onOpenChange(next); }} className="w-full" options={options} value={options.some(space => space.value === ownerSpaceId) ? [ownerSpaceId] : []} disabled={disabled || loading}
        zIndex={1500} searchable maxHeight={240} searchInputHeight={28} columnWidth={208} maxWidth={440} matchTriggerWidth={false} position="bottom-start"
        searchPlaceholder="搜索空间或类型" emptyText={<EmptyState variant="compact" label="暂无可添加的数据源" />}
        targetComponent={({ opened, disabled: targetDisabled, onClick }) => <div className={`relative box-border ${compact ? 'min-h-[32px]' : 'min-h-[40px]'} w-full min-w-0 rounded-[8px] border border-solid border-transparent bg-[var(--color-cmpt-input)] focus-within:border-[var(--color-text-text-primary)] ${targetDisabled ? 'opacity-50' : 'hover:border-[var(--color-line-divider-strong)]'}`}>
            <button type="button" role="combobox" aria-label="数据源" aria-expanded={opened} aria-haspopup="dialog" aria-busy={loading} disabled={targetDisabled}
                className="absolute inset-0 size-full cursor-pointer rounded-[8px] border-0 bg-transparent p-0 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[var(--color-text-text-primary)] disabled:cursor-not-allowed"
                onClick={(event) => { event.stopPropagation(); onClick(); }} />
            <div className={`pointer-events-none relative box-border flex min-w-0 items-center pl-2 pr-9 ${compact ? 'min-h-[30px] py-0.5' : 'min-h-[38px] py-1'}`}>
                {selectedSpaces.length > 0 ? <div className="flex min-w-0 flex-1 flex-wrap gap-1" aria-label="已选数据源">
                    {selectedSpaces.map((id, index) => {
                        const spaceName = spaces.find(space => space.value === id)?.label
                            ?? `${loading ? '正在加载的数据源' : loadError ? '名称加载失败的数据源' : '无权限的数据源'} ${index + 1}`;
                        const label = `${spaceName} / ${typeLabel}`;
                        return <span key={id} className={`inline-flex min-w-0 max-w-full items-center gap-1 rounded-[6px] bg-[var(--color-bg-primary)] px-2 ${compact ? 'min-h-6 py-0' : 'py-1'} text-[12px] leading-5 text-[var(--color-text-text-primary)]`}>
                            <span className="truncate" title={label}>{label}</span>
                            <button type="button" disabled={targetDisabled} aria-label={`移除数据源：${label}`} className="pointer-events-auto inline-flex size-5 shrink-0 cursor-pointer items-center justify-center border-0 bg-transparent p-0 text-[var(--color-text-text-tertiary)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--color-text-text-primary)] disabled:cursor-not-allowed disabled:opacity-40"
                                onClick={(event) => { event.stopPropagation(); if (entity) onChange(selectedSpaces.filter(space => space !== id), entity); }}><IconX size={12} aria-hidden /></button>
                        </span>;
                    })}
                </div> : <span className="min-w-0 truncate py-1 text-[13px] text-[var(--color-text-text-tertiary)]">{loading ? '正在加载数据源…' : '请选择数据源（空间 / 工作项类型）'}</span>}
                <span className={`absolute right-3 ${compact ? 'top-2' : 'top-3'} inline-flex text-[var(--color-text-text-tertiary)]`}>
                    {loading ? <InlineLoading label="正在加载数据源" /> : <IconChevronDown size={16} stroke={1.5} className={opened ? 'rotate-180' : undefined} aria-hidden />}
                </span>
            </div>
        </div>}
        onChange={(path) => {
            if (!path[0] || !path[1]) return;
            const nextEntity = path[1] as EntityKind;
            if (selectedSpaces.length && nextEntity !== entity) return;
            onChange([...new Set([...selectedSpaces, path[0]])], nextEntity);
        }} />;
}
