import './TaskAttributeFields.css';
import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
import { CascaderOptionLabel } from '@/ui/CascaderOptionViews';
import { propertyPersonName } from '@/ui/propertyPresentation';
import { useEffect, useRef, useState } from 'react';
import { IconCalendar, IconClock } from '@/ui/icons';
import { Avatar, Button, Input } from '@gate/gate-ui';
import { ManagementDatePicker } from '@/components/advanced-entity/ManagementDatePicker';
import { REQUIREMENT_CREATE_SIDEBAR_Z_INDEX, SidebarGroup, PrioritySidebarField, BusinessLineEditableRow, IterationEditableField, ParticipantRoleRow } from '@/views/requirement-create/CreateRequirementSidebar';
import { SidebarFieldTrigger, SidebarFieldEditor, SIDEBAR_FIELD_VALUE_TEXT_CLASS } from '@/views/requirement-lifecycle/requirementDetailSidebarRowLayout';
import { notifyRequirementDetailEditStart, useRequirementDetailEditReset } from '@/views/requirement-lifecycle/requirementDetailEditSession';
import { TASK_STATUSES, withTaskScheduleEstimate, type TaskDraft, type TaskOptions } from './taskManagementModel';

const dateValue = (value: string | null) => value ? new Date(`${value}T00:00:00`) : null;
const dateString = (value: Date | null) => value ? `${value.getFullYear()}-${String(value.getMonth() + 1).padStart(2, '0')}-${String(value.getDate()).padStart(2, '0')}` : null;

function CreateDateField({ label, value, disabled, onChange }: { label: string; value: string | null; disabled: boolean; onChange: (value: string | null) => void }) {
    const [editing, setEditing] = useState(false);
    useRequirementDetailEditReset(() => setEditing(false));
    useEffect(() => {
        if (!editing) return;
        const escape = (event: KeyboardEvent) => {
            if (event.key !== 'Escape' || event.isComposing || event.keyCode === 229) return;
            event.preventDefault(); event.stopPropagation(); setEditing(false);
        };
        document.addEventListener('keydown', escape, true);
        return () => document.removeEventListener('keydown', escape, true);
    }, [editing]);
    const ariaLabel = `计划${label}`;
    if (editing && !disabled) return <SidebarFieldEditor label={ariaLabel} innerClassName="!px-2">
        <ManagementDatePicker aria-label={ariaLabel} value={dateValue(value)} initiallyOpened
            withinPortal zIndex={REQUIREMENT_CREATE_SIDEBAR_Z_INDEX} dropdownPosition="bottom-end"
            onDropdownClose={() => setEditing(false)}
            onChange={next => { onChange(dateString(next)); setEditing(false); }}
            h="24px" r="999px" fz="12px" placeholder={`选择${label}日期`} />
    </SidebarFieldEditor>;
    return <SidebarFieldTrigger label={ariaLabel} readOnly={disabled} innerClassName="!px-2" aria-label={ariaLabel}
        onClick={() => { notifyRequirementDetailEditStart(); setEditing(true); }}>
        <IconCalendar size={16} stroke={1.5} className="shrink-0 text-[var(--color-text-text-secondary)]" />
        <span className={SIDEBAR_FIELD_VALUE_TEXT_CLASS}>{value?.replace(/-/g, '/') || <PropertyEmptyValue field={`${label}日期`} />}</span>
    </SidebarFieldTrigger>;
}

function CreateEstimateField({ value, disabled, onChange }: { value: number | null; disabled: boolean; onChange: (value: number | null) => void }) {
    const [editing, setEditing] = useState(false);
    const [draft, setDraft] = useState('');
    const active = useRef(false);
    const finish = (save: boolean) => {
        if (!active.current) return;
        active.current = false;
        if (save) onChange(draft === '' ? null : Number(draft));
        setEditing(false);
    };
    useRequirementDetailEditReset(() => finish(true));
    if (editing && !disabled) return <SidebarFieldEditor label="预估工时" innerClassName="!px-2">
        <Input aria-label="预估工时（人天）" htmlType="number" min={0} step={0.1} autoFocus
            value={draft} onChange={event => setDraft(event.target.value)} onBlur={() => finish(true)}
            onKeyDown={event => {
                if (event.nativeEvent.isComposing || event.keyCode === 229) return;
                if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); finish(false); }
                if (event.key === 'Enter' && !event.nativeEvent.isComposing) { event.preventDefault(); finish(true); }
            }} size="xs" h={24} className="min-w-0 flex-1" />
        <span className="task-estimate-unit" aria-hidden>人天</span>
    </SidebarFieldEditor>;
    return <SidebarFieldTrigger label="预估工时" readOnly={disabled} innerClassName="!px-2" aria-label="预估工时（人天）"
        onClick={() => { notifyRequirementDetailEditStart(); setDraft(value == null ? '' : String(value)); active.current = true; setEditing(true); }}>
        <IconClock size={16} stroke={1.5} className="shrink-0 text-[var(--color-text-text-secondary)]" />
        <span className={SIDEBAR_FIELD_VALUE_TEXT_CLASS}>{value ?? <PropertyEmptyValue field="预估工时" action="填写" />}</span>
        <span className="task-estimate-unit" aria-hidden>人天</span>
    </SidebarFieldTrigger>;
}

export function TaskCreateAttributes({ value, onChange, options, disabled, creatorName, creatorAvatarUrl, errors = {}, peopleLoading, peopleError, onPeopleSearch = () => {}, onPeopleRetry, businessLineLabel, businessLoading, businessError, onBusinessRetry, iterationLoading, iterationEnabled, iterationError, onIterationRetry }: { value: TaskDraft; onChange: (value: TaskDraft) => void; options: TaskOptions; disabled: boolean; creatorName: string; creatorAvatarUrl?: string; errors?: Record<string, string>; peopleLoading?: boolean; peopleError?: string; onPeopleSearch?: (keyword: string) => void; onPeopleRetry?: () => void; businessLineLabel?: string; businessLoading?: boolean; businessError?: string; onBusinessRetry?: () => void; iterationLoading?: boolean; iterationEnabled?: boolean; iterationError?: string; onIterationRetry?: () => void }) {
    const set = <K extends keyof TaskDraft>(key: K, next: TaskDraft[K]) => onChange(key === 'startDate' || key === 'endDate' ? withTaskScheduleEstimate({ ...value, [key]: next }) : { ...value, [key]: next });
    const fieldError = (key: string) => errors[key] ? <p className="m-0 flex items-center gap-1 px-3 text-xs text-[var(--app-danger)]">{errors[key]}</p> : null;
    return <div data-property-sidebar className="min-w-0">
        <fieldset disabled={disabled} className="m-0 flex min-w-0 flex-col items-start gap-6 border-0 p-0">
            <SidebarGroup title="属性">
                <SidebarFieldTrigger label="状态" readOnly innerClassName="!px-2" aria-label="状态">
                    <span className={SIDEBAR_FIELD_VALUE_TEXT_CLASS}>{TASK_STATUSES[value.status]}</span>
                </SidebarFieldTrigger>
                <PrioritySidebarField rowLabel="优先级" value={value.priority} onChange={next => set('priority', next)} />
                <SidebarFieldTrigger label="创建人" readOnly innerClassName="!px-2">
                    <Avatar size={16} src={creatorAvatarUrl || null} name={creatorName} className="shrink-0">{!creatorAvatarUrl && creatorName.slice(0, 1)}</Avatar><CascaderOptionLabel text={creatorName} alwaysShow className={SIDEBAR_FIELD_VALUE_TEXT_CLASS}>{propertyPersonName(creatorName)}</CascaderOptionLabel>
                </SidebarFieldTrigger>
                <ParticipantRoleRow detailLayout roleKey="经办人" multiple={false} selectedIds={value.assigneeId ? [value.assigneeId] : []} options={options.users} loading={peopleLoading} onSearch={onPeopleSearch} onSelectedIdsChange={ids => set('assigneeId', ids[0] ?? '')} />
                {fieldError('assigneeId')}
                {peopleError && <p role="alert" className="m-0 flex items-center gap-1 px-3 text-xs text-[var(--app-danger)]">{peopleError}<Button type="text" size="xs" onClick={onPeopleRetry}>重试</Button></p>}
            </SidebarGroup>
            <SidebarGroup title="时间计划">
                <CreateDateField label="开始" value={value.startDate} disabled={disabled} onChange={next => set('startDate', next)} />
                <CreateDateField label="完成" value={value.endDate} disabled={disabled} onChange={next => set('endDate', next)} />
                <CreateEstimateField value={value.estimate} disabled={disabled} onChange={next => set('estimate', next)} />
                {fieldError('estimate')}
                {fieldError('schedule')}
            </SidebarGroup>
            <SidebarGroup title="业务线">
                <BusinessLineEditableRow rowLabel="主导业务线" label="主导" value={value.businessLineId} displayValue={businessLineLabel || '选择业务线'} muted={!value.businessLineId} options={options.businessLines} loading={businessLoading} disabled={disabled} placeholder="选择业务线" onChange={next => { const businessLineId = typeof next === 'string' ? next : ''; onChange({ ...value, businessLineId, iterationId: businessLineId === value.businessLineId ? value.iterationId : null }); }} />
                {fieldError('businessLineId')}
                {businessError && <p role="alert" className="m-0 flex items-center gap-1 px-3 text-xs text-[var(--app-danger)]">{businessError}<Button type="text" size="xs" onClick={onBusinessRetry}>重试</Button></p>}
            </SidebarGroup>
            <SidebarGroup title="迭代">
                <IterationEditableField label="所属迭代" value={value.iterationId ?? ''} displayValue={options.iterations.find(item => item.value === value.iterationId)?.label ?? ''} emptyDisplay={!value.businessLineId ? '请先选择业务线' : iterationEnabled ? '选择迭代' : '当前业务线不启用迭代'} options={options.iterations} loading={iterationLoading} disabled={disabled || iterationLoading || Boolean(iterationError)} editable={!disabled && Boolean(value.businessLineId) && Boolean(iterationEnabled)} iterationEnabled={iterationEnabled} placeholder="选择迭代" onChange={next => set('iterationId', next || null)} />
                {iterationError && <p role="alert" className="m-0 flex items-center gap-1 px-3 text-xs text-[var(--app-danger)]">{iterationError}<Button type="text" size="xs" onClick={onIterationRetry}>重试</Button></p>}
            </SidebarGroup>
            <SidebarGroup title="参与人员">
                <ParticipantRoleRow detailLayout roleKey="关注人" selectedIds={value.followerIds} options={options.users} loading={peopleLoading} onSearch={onPeopleSearch} onSelectedIdsChange={ids => set('followerIds', ids)} />
            </SidebarGroup>
        </fieldset>
    </div>;
}
