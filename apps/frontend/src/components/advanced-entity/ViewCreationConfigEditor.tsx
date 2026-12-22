import { withProjectFilterPresentation } from '@/views/project-space/project-manage/projectFilterPresentation';
import { IconFilter, IconArrowsSort, IconListTree, IconPalette } from '@/ui/icons';
/**
 * @file src/components/advanced-entity/ViewCreationConfigEditor.tsx
 * @module query-views
 * @description 在新建视图时配置初始筛选、排序、分组与颜色。
 * @owner hankin
 */
import { InlineLoading } from '@/ui/InlineLoading';
import { Button } from '@gate/gate-ui';

import { useEffect, useState } from 'react';
import { useFilterDropdown } from './FilterEditingContext';
import { useQuery } from '@tanstack/react-query';
import { loadViewQueryMetadata, searchQueryUsers, resolveQueryUsers } from '@/views/project-space/requirementManagementQueryAdapter';
import { QueryViewAppearancePopover } from '@/views/project-space/QueryViewAppearancePopover';
import { completeViewFilter } from '@/views/project-space/queryViewManagementModel';
import { AdvancedFilterPopover } from './AdvancedFilterPopover';
import { RequirementSortPopover } from './RequirementSortPopover';
import { RequirementGroupPopover } from './RequirementGroupPopover';
import { EntitySortPopover } from './EntitySortPopover';
import { EntityGroupPopover } from './EntityGroupPopover';
import { MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME } from './managementListStyles';
import { ViewFieldPickerContext } from './ViewFieldPicker';
import { buildNewQueryViewConfig, frontendEntityToQueryEntity } from './queryViewPageModel';
import type { EntityKind, EntityViewConfig, FilterGroup } from './advancedEntityTypes';
import type { QueryViewSettings } from '@/api/queryViewManagementApi';
export function ViewCreationConfigEditor({ entity, spaceId, spaceIds, value, onChange }: { entity?: EntityKind; spaceId: string; spaceIds?: string[]; value?: EntityViewConfig; onChange: (config: EntityViewConfig) => void }) {
    const [filterDraft, setFilterDraft] = useState<FilterGroup>();
    const [filterOpen, setFilterOpen] = useState(false);
    const [sortOpen, setSortOpen] = useState(false);
    const [groupOpen, setGroupOpen] = useState(false);
    const [colorOpen, setColorOpen] = useState(false);
    const nested = useFilterDropdown();
    const scope = JSON.stringify([entity, spaceIds ?? spaceId]);
    useEffect(() => { setFilterOpen(false); setSortOpen(false); setGroupOpen(false); setColorOpen(false); }, [scope]);
    const openSort = (open: boolean) => { setSortOpen(open); if (open) { setFilterOpen(false); setGroupOpen(false); } };
    const openGroup = (open: boolean) => { setGroupOpen(open); if (open) { setFilterOpen(false); setSortOpen(false); } };
    useEffect(() => { nested.onOpenChange(filterOpen || sortOpen || groupOpen || colorOpen); }, [filterOpen, sortOpen, groupOpen, colorOpen]);
    const metadata = useQuery({ queryKey: ['view-entity-metadata', entity, spaceIds ?? spaceId], queryFn: async () => withProjectFilterPresentation(frontendEntityToQueryEntity(entity!), await loadViewQueryMetadata(frontendEntityToQueryEntity(entity!), spaceIds ?? spaceId)), enabled: Boolean(entity) });
    if (!entity) return <div className="flex flex-col gap-2"><div className="flex flex-wrap items-center gap-1" aria-label="初始数据范围">{[['筛选', IconFilter], ['排序', IconArrowsSort], ['分组', IconListTree], ['设置颜色', IconPalette]].map(([label, Icon]) => { const Symbol = Icon as typeof IconFilter; return <Button key={String(label)} type="text" size="xs" h={32} radius={99} className={MANAGEMENT_TOOLBAR_BUTTON_CLASS_NAME} disabled leftSection={<Symbol size={14} stroke={1.5} aria-hidden="true" />}>{String(label)}</Button>; })}</div><span className="text-[12px] text-[var(--color-text-text-tertiary)]">请先选择数据源。</span></div>;
    if (!metadata.data) return metadata.isError
        ? <span role="alert" className="text-[12px] text-[var(--color-function-error)]">数据配置加载失败<Button type="text" size="xs" onClick={() => void metadata.refetch()}>重试</Button></span>
        : <div className="flex min-h-8 items-center gap-2 text-[12px] text-[var(--color-text-text-tertiary)]" aria-busy="true"><InlineLoading label="正在加载数据配置" /><span>正在加载数据配置…</span></div>;
    const config = value ?? buildNewQueryViewConfig(metadata.data.schema);
    const fields = metadata.data.fields;
    const entityLabel = { projects: '项目', requirements: '需求', tasks: '任务', bugs: 'BUG', feedbacks: '反馈' }[entity];
    return <ViewFieldPickerContext.Provider value={{ entityLabel }}><div className="flex flex-wrap items-center gap-1" aria-label="初始数据范围">
        <AdvancedFilterPopover appliedValue={config.filter} fields={fields} value={filterOpen ? filterDraft : config.filter} open={filterOpen} onOpenChange={(open) => { if (open) { setFilterDraft(config.filter); setSortOpen(false); setGroupOpen(false); } setFilterOpen(open); }} onChange={setFilterDraft}
            onClear={() => setFilterDraft(undefined)} onCancel={() => setFilterOpen(false)} onApply={() => { onChange({ ...config, filter: completeViewFilter(filterDraft) }); setFilterOpen(false); }} searchUserOptions={searchQueryUsers} resolveUserOptions={resolveQueryUsers} loadFieldOptions={metadata.data.loadFieldOptions} />
        {entity === 'requirements' ? <RequirementSortPopover fields={fields} value={config.sort} open={sortOpen} onOpenChange={openSort}
            onChange={(sort) => onChange({ ...config, sort })} queryFeedback={{ pending: false, failed: false, onRetry: () => undefined }} /> : <EntitySortPopover open={sortOpen} onOpenChange={openSort} variant="renewal" position="top-start" fields={fields} value={config.sort} onChange={(sort) => onChange({ ...config, sort })} />}
        {entity === 'requirements' ? <RequirementGroupPopover fields={fields} value={config.groupBy ?? []} open={groupOpen} onOpenChange={openGroup}
            onChange={(groupBy) => onChange({ ...config, groupBy })} queryFeedback={{ pending: false, failed: false, onRetry: () => undefined }} /> : <EntityGroupPopover open={groupOpen} onOpenChange={openGroup} variant="renewal" position="top-start" fields={fields} value={config.groupBy} onChange={(groupBy) => onChange({ ...config, groupBy })} />}
        <QueryViewAppearancePopover onOpenChange={setColorOpen} position="top-start" entity={entity} color={(config.colorBy ?? 'none') as QueryViewSettings['color']} onChange={(colorBy) => onChange({ ...config, colorBy })} />
    </div></ViewFieldPickerContext.Provider>;
}
