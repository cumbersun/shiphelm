import { FeedbackSiteFields } from './FeedbackSiteFields';
import type { ReactNode } from 'react';
import { Alert, Button, MultiSelect, Select } from '@gate/gate-ui';
import { EmptyState } from '@/ui/EmptyState';
import { BusinessLineCascader } from '@/components/BusinessLineCascader';
import { BusinessLineMultiCascader } from '@/components/BusinessLineMultiCascader';
import type { FeedbackAttributes } from '@/api/feedbackApi';
import { getSelectableBusinessTreeCascaderOptions, useBusinessTreeQuery, type BusinessLineCascaderOption } from '@/api/parentBusinessApi';
import { feedbackSiteOptions, FEEDBACK_CLIENTS, FEEDBACK_TAGS, feedbackOptions, feedbackSiteSelection, feedbackSiteValues } from './feedbackAttributeChoices';
import { FeedbackSidebarGroup, FeedbackSidebarSelectField } from './FeedbackCreateSidebarFields';

import { feedbackBusinessModules, feedbackModuleSelection } from './feedbackBusinessModules';

export const EMPTY_FEEDBACK_ATTRIBUTES: FeedbackAttributes = { site: [], businessModule: '', collaborationBusinessIds: [], clientTypes: [], tagIds: [] };
function collaborationOptions(nodes: BusinessLineCascaderOption[], leadId: string): BusinessLineCascaderOption[] {
    return nodes.map((node) => ({ ...node, nonSelectable: node.nonSelectable || node.value === leadId, children: node.children ? collaborationOptions(node.children, leadId) : undefined }));
}

export function FeedbackAttributeFields({ spaceId, businessId, attributes, disabled, onBusinessChange, onChange, variant = 'form', typeField }: { spaceId: string; businessId: string; attributes: FeedbackAttributes; disabled: boolean; onBusinessChange: (id: string) => void; onChange: (attributes: FeedbackAttributes) => void; variant?: 'form' | 'sidebar'; typeField?: ReactNode }) {
    const businesses = useBusinessTreeQuery(spaceId, { enabled: Boolean(spaceId) });
    const spaceTree = (businesses.data?.list ?? []).filter((space) => space.id === spaceId);
    const choices = getSelectableBusinessTreeCascaderOptions(spaceTree);
    const collaborationChoices = collaborationOptions(choices, businessId);
    const modules = feedbackBusinessModules(spaceTree, businessId);
    const moduleSelection = feedbackModuleSelection(attributes, modules);
    const sites = feedbackSiteValues(attributes.site);
    const changeSites = (next: string[] = []) => onChange({ ...attributes, site: feedbackSiteSelection(sites, next) });
    const changeModule = (id: string | null) => { const module = modules.find((item) => item.id === id); onChange({ ...attributes, businessModuleId: module?.id, businessModule: module?.name ?? '' }); };
    const changeBusiness = (value: string | null) => { onBusinessChange(value ?? ''); onChange({ ...attributes, ...(value !== businessId ? { businessModuleId: undefined, businessModule: '' } : {}), collaborationBusinessIds: attributes.collaborationBusinessIds.filter((id) => id !== value) }); };
    const candidateError = businesses.isError ? <Alert type="error" title="候选数据加载失败"><Button type="text" size="sm" onClick={() => { void businesses.refetch(); }}>重试加载</Button></Alert> : null;
    if (variant === 'sidebar') return <>
        <FeedbackSidebarGroup title="属性">
            {typeField}
            <FeedbackSiteFields value={sites} disabled={disabled} onChange={(site) => onChange({ ...attributes, site })} />
            <FeedbackSidebarSelectField label="所属端" required multiple value={attributes.clientTypes} options={feedbackOptions(FEEDBACK_CLIENTS)} disabled={disabled} onChange={(clientTypes) => onChange({ ...attributes, clientTypes })} />
            <FeedbackSidebarSelectField label="反馈单打标" required value={attributes.tagIds[0] ?? ''} options={feedbackOptions(FEEDBACK_TAGS)} disabled={disabled} onChange={(tag) => onChange({ ...attributes, tagIds: tag ? [tag] : [] })} />
        </FeedbackSidebarGroup>
        <FeedbackSidebarGroup title="业务线">
            <FeedbackSidebarSelectField label="主导" ariaLabel="主导业务线" required value={businessId} businessOptions={choices} disabled={disabled || businesses.isPending || businesses.isError} onChange={changeBusiness} />
            <FeedbackSidebarSelectField label="主导业务模块" emptyHint={!businessId ? "请先选择主导业务线" : undefined} value={moduleSelection.value} options={moduleSelection.options} disabled={disabled || !businessId || businesses.isPending || businesses.isError} searchable onChange={changeModule} />
            <FeedbackSidebarSelectField label="协作" ariaLabel="协作业务线" multiple value={attributes.collaborationBusinessIds} businessOptions={collaborationChoices} disabled={disabled || businesses.isPending || businesses.isError} onChange={(collaborationBusinessIds) => onChange({ ...attributes, collaborationBusinessIds })} />
        </FeedbackSidebarGroup>
        {candidateError}
    </>;
    return <div className="flex flex-col gap-3">
        <label className="text-sm">所属站点 *<BusinessLineMultiCascader selectParentChildren selectionCheckboxes selectProps={{ 'aria-label': '所属站点' }} value={sites} options={feedbackSiteOptions(sites)} searchable searchPlaceholder="搜索站点" disabled={disabled} onChange={changeSites} placeholder="请选择所属站点" /></label>
        <label className="text-sm">主导业务线 *<BusinessLineCascader selectProps={{ 'aria-label': '主导业务线' }} value={businessId || undefined} options={choices} disabled={disabled || businesses.isPending || businesses.isError} onChange={(value) => changeBusiness(value ?? null)} placeholder="请选择" searchable /></label>
        <label className="text-sm">协作业务线<BusinessLineMultiCascader value={attributes.collaborationBusinessIds} options={collaborationChoices} disabled={disabled || businesses.isPending || businesses.isError} onChange={(value) => onChange({ ...attributes, collaborationBusinessIds: value ?? [] })} searchable /></label>
        <label className="text-sm">主导业务模块<Select aria-label="主导业务模块" value={moduleSelection.value || null} data={moduleSelection.options} nothingFound={<EmptyState variant="compact" className="px-2 py-3" />} disabled={disabled || !businessId || businesses.isPending || businesses.isError} onChange={changeModule} searchable placeholder={businessId ? "请选择业务模块" : "请先选择主导业务线"} /></label>
        <label className="text-sm">所属端 *<MultiSelect aria-label="所属端" value={attributes.clientTypes} data={feedbackOptions(FEEDBACK_CLIENTS)} disabled={disabled} onChange={(value: string[]) => onChange({ ...attributes, clientTypes: value })} /></label>
        <label className="text-sm">反馈单打标 *<Select aria-label="反馈单打标" value={attributes.tagIds[0] ?? null} data={feedbackOptions(FEEDBACK_TAGS)} disabled={disabled} onChange={(value: string | null) => onChange({ ...attributes, tagIds: value ? [value] : [] })} /></label>
        {candidateError}
    </div>;
}
