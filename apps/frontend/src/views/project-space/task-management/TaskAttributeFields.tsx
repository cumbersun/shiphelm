import { PropertyTag } from '@/ui/PropertyTag';
import { usePropertySelectionDraft, propertySelectionEqual } from '@/ui/usePropertySelectionDraft';
import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
import { CascaderOptionLabel } from '@/ui/CascaderOptionViews';
import { propertyPersonName } from '@/ui/propertyPresentation';
import { TASK_PRIORITY_OPTIONS } from './TaskPropertyValues';
import { withTaskScheduleEstimate } from './taskManagementModel';
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { resolveBusinessLineOptionSelection } from '@/api/parentBusinessApi';
import { Avatar, Button } from '@gate/gate-ui';
import { IconCalendar, IconCircleMinus, IconClock } from '@/ui/icons';
import { SidebarFieldRow, sidebarRowInnerClass } from '@/views/requirement-lifecycle/requirementDetailSidebarRowLayout';
import './TaskAttributeFields.css';
import { SidebarUserSelect, SidebarUserMultiSelect, SidebarUserOptionRow, SidebarUserOptionCheck } from '@/ui/SidebarUserSelect';
import { EmptyState } from '@/ui/EmptyState';
import { ManagementDateRangePicker } from '@/components/advanced-entity/ManagementDatePicker';
import { SidebarBusinessLineSelect } from '@/components/SidebarBusinessLineSelect';
import { CreateRequirementPriorityIcon } from '@/views/requirement-create/createRequirementSidebarIcons';
import { RequirementUserPlaceholderIcon } from '@/views/requirement-lifecycle/RequirementUserPlaceholderIcon';
import { Input } from '@gate/gate-ui';
import { PropertySelect as Select } from '@/ui/PropertySelect';
import { PropertySelectOption } from '@/ui/PropertySelectOption';
import { PropertyMembersPreview } from '@/ui/PropertyMembersPreview';
import { PROPERTY_MUTED_TEXT_CLASS, PROPERTY_NEUTRAL_ICON_CLASS, PROPERTY_VALUE_TEXT_CLASS, propertyMenuProps } from '@/ui/propertyPresentation';
import { TASK_STATUS_OPTIONS, TASK_STATUSES, type TaskDraft, type TaskOptions } from './taskManagementModel';
function DetailRow({ label, children, readOnly = false, fieldClassName }: { fieldClassName?: string; label: ReactNode; children: ReactNode; readOnly?: boolean }) {
    return <SidebarFieldRow>
        <span className="flex h-6 w-[72px] shrink-0 items-center property-label">{label}</span>
        <div className={sidebarRowInnerClass({ interactive: !readOnly, className: fieldClassName })}>{children}</div>
    </SidebarFieldRow>;
}

export function TaskAttributeFields({ value, onChange, options, disabled, metadataDisabled = disabled, creating, terminal, readOnlyStatus = false, creatorName, creatorAvatarUrl, createdAt, iterationEnabled = true, onPeopleSearch, peopleLoading = false, peopleError, onPeopleRetry, errors = {} }: { value: TaskDraft; onChange: (value: TaskDraft) => void; options: TaskOptions; disabled?: boolean; metadataDisabled?: boolean; creating?: boolean; terminal?: boolean; readOnlyStatus?: boolean; creatorName: string; creatorAvatarUrl?: string; createdAt?: string; iterationEnabled?: boolean; onPeopleSearch?: (keyword: string) => void; peopleLoading?: boolean; peopleError?: string; onPeopleRetry?: () => void; errors?: Record<string, string> }) {

    const [editingSchedule, setEditingSchedule] = useState(false);
    const [estimateDraft, setEstimateDraft] = useState<string>();
    const estimateCancelled = useRef(false);
    const set = <K extends keyof TaskDraft>(key: K, next: TaskDraft[K]) => onChange({ ...value, [key]: next });
    const followers = usePropertySelectionDraft({ value: value.followerIds, equal: propertySelectionEqual, readOnly: disabled, closeOnCommit: true, onSave: next => set('followerIds', next), onClose: () => onPeopleSearch?.('') });
    useEffect(() => {
        if (!followers.opened) return;
        // The search input lives in Gate's portal; consume Escape before the outer drawer.
        const dismiss = (event: KeyboardEvent) => {
            if (event.key !== 'Escape' || event.isComposing) return;
            event.preventDefault(); event.stopPropagation(); void followers.commit();
        };
        document.addEventListener('keydown', dismiss, true);
        return () => document.removeEventListener('keydown', dismiss, true);
    }, [followers.opened, followers.commit]);
    const visibleFollowers = followers.opened ? followers.draft : value.followerIds;
    const crossYear = Boolean(value.startDate && value.endDate && value.startDate.slice(0, 4) !== value.endDate.slice(0, 4));
    const compactDate = (date: string) => date.slice(crossYear ? 2 : 5).replace(/-/g, '/');
    const scheduleLabel = value.startDate ? `${compactDate(value.startDate)} ~ ${value.endDate ? compactDate(value.endDate) : '待选择'}` : '设置排期';
    const businessLabel = resolveBusinessLineOptionSelection(options.businessLines, value.businessLineId)?.label || '';
    const scheduleTitle = value.startDate ? `${value.startDate} ~ ${value.endDate || '待选择'}` : '设置排期';
    const fieldError = (key: string) => errors[key] ? <p className="m-0 text-xs text-[var(--color-text-text-error,var(--app-danger))]">{errors[key]}</p> : null;
    return <aside className="mission-detail-attributes">
        <h3>属性</h3>
        <DetailRow label="状态" readOnly={readOnlyStatus || disabled || creating || terminal}><IconClock size={16} stroke={1.5} className={`shrink-0 ${PROPERTY_NEUTRAL_ICON_CLASS}`} aria-hidden />{readOnlyStatus ? <span className={PROPERTY_VALUE_TEXT_CLASS}>{TASK_STATUSES[value.status]}</span> : <Select rightSection={null} zIndex={1300} aria-label="状态" data={Object.entries(TASK_STATUS_OPTIONS).map(([value, label]) => ({ value, label }))} value={value.status} disabled={disabled || creating || terminal} clearable={false} onChange={(next: string | null) => next && set('status', next as TaskDraft['status'])} />}</DetailRow>
        <DetailRow label="优先级" readOnly={metadataDisabled}><span className="mission-detail-field-icon"><CreateRequirementPriorityIcon priority={value.priority} /></span><Select rightSection={null} zIndex={1300} aria-label="优先级 *" renderOption={({ option, checked }) => {
            const priority = (typeof option === 'string' ? option : option.value) as TaskDraft['priority'];
            const label = typeof option === 'string' ? option : option.label ?? option.value;
            return <PropertySelectOption checked={checked}><span className="mission-detail-field-icon"><CreateRequirementPriorityIcon priority={priority} /></span><span className="min-w-0 truncate">{label}</span></PropertySelectOption>;
        }} data={TASK_PRIORITY_OPTIONS} value={value.priority} disabled={metadataDisabled} clearable={false} onChange={(next: string | null) => next && set('priority', next as TaskDraft['priority'])} /></DetailRow>
        <DetailRow label="创建人" readOnly><Avatar size={16} src={creatorAvatarUrl} name={creatorName}>{!creatorAvatarUrl && creatorName.slice(0, 1)}</Avatar><CascaderOptionLabel text={creatorName} alwaysShow className={PROPERTY_VALUE_TEXT_CLASS}>{propertyPersonName(creatorName)}</CascaderOptionLabel></DetailRow>
        <DetailRow label="经办人" readOnly={disabled}><span className="mission-detail-field-icon"><Avatar size={16} src={options.users.find(user => user.value === value.assigneeId)?.avatarUrl} name={options.users.find(user => user.value === value.assigneeId)?.label}>{!value.assigneeId && <RequirementUserPlaceholderIcon size={16} />}</Avatar></span><SidebarUserSelect appearance="mirror" className="min-w-0 flex-1" {...propertyMenuProps('people')} aria-label="经办人 *" placeholder={disabled ? "未设置经办人" : "选择经办人"} renderValue={() => { const name = options.users.find(user => user.value === value.assigneeId)?.label || value.assigneeId; return <CascaderOptionLabel text={name} alwaysShow>{propertyPersonName(name)}</CascaderOptionLabel>; }} data={options.users} value={value.assigneeId} disabled={disabled} loading={peopleLoading} searchBoxLoading={peopleLoading} searchPlaceholder="搜索经办人" nothingFound={<EmptyState variant="compact" label="暂无匹配人员" />} onSearchChange={onPeopleSearch} onDropdownClose={() => onPeopleSearch?.('')} clearable={false}
            renderOption={({ option, checked }) => { const id = typeof option === 'string' ? option : option.value; const user = options.users.find(item => item.value === id); return <SidebarUserOptionRow avatarUrl={user?.avatarUrl} label={user?.label || id} trailing={<SidebarUserOptionCheck checked={checked} />} />; }}
            onChange={(next: string | null) => { if (next) set('assigneeId', next); onPeopleSearch?.(''); }} /></DetailRow>
        {fieldError('assigneeId')}
        <h3>时间计划</h3>
        <DetailRow label="创建时间" readOnly><IconCalendar size={16} stroke={1.5} className={`shrink-0 ${PROPERTY_NEUTRAL_ICON_CLASS}`} aria-hidden /><span className={PROPERTY_VALUE_TEXT_CLASS}>{createdAt?.slice(0, 10) || <PropertyEmptyValue label="暂无创建时间" />}</span></DetailRow>
        <DetailRow label="任务排期" readOnly={disabled}><IconCalendar size={16} stroke={1.5} className={`shrink-0 ${PROPERTY_NEUTRAL_ICON_CLASS}`} aria-hidden /><div className="task-schedule-field">{!editingSchedule ? <button type="button" aria-label="编辑任务排期" title={scheduleTitle} className="task-schedule-trigger" disabled={disabled} onClick={() => setEditingSchedule(true)}><span className={value.startDate ? PROPERTY_VALUE_TEXT_CLASS : PROPERTY_MUTED_TEXT_CLASS}>{value.startDate ? scheduleLabel : <PropertyEmptyValue field="任务排期" readOnly={disabled} />}</span></button> : <ManagementDateRangePicker inputFormat={crossYear ? 'YY/MM/DD' : 'MM/DD'} hideIcons dropdownPosition="bottom-end" popoverOffset={4} px="0px" initiallyOpened onDropdownClose={() => setEditingSchedule(false)} aria-label="任务排期" withinPortal zIndex={1300} h="28px" fz="12px" placeholder="设置排期" value={[value.startDate ? new Date(`${value.startDate}T00:00:00`) : null, value.endDate ? new Date(`${value.endDate}T00:00:00`) : null]} disabled={disabled} onChange={next => { const format = (date: Date | null | undefined) => date ? `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}` : null; onChange(withTaskScheduleEstimate({ ...value, startDate: format(next?.[0]), endDate: format(next?.[1]) })); }} />}</div></DetailRow>
        <DetailRow label="预估工时" readOnly={metadataDisabled}><Input placeholder={metadataDisabled ? "未设置预估工时" : "填写预估工时"} aria-label="预估工时（人天）" htmlType="number" min={0} step={0.1} value={estimateDraft ?? value.estimate ?? ''} disabled={metadataDisabled} onChange={event => { estimateCancelled.current = false; setEstimateDraft(event.target.value); }} onKeyDown={event => {
            if (event.nativeEvent.isComposing) return;
            if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); estimateCancelled.current = true; setEstimateDraft(undefined); event.currentTarget.blur(); }
            else if (event.key === 'Enter') { event.preventDefault(); event.stopPropagation(); event.currentTarget.blur(); }
        }} onBlur={() => {
            if (estimateCancelled.current) { estimateCancelled.current = false; return; }
            if (estimateDraft === undefined) return;
            const next = estimateDraft === '' ? null : Number(estimateDraft);
            setEstimateDraft(undefined);
            if (next !== value.estimate) set('estimate', next);
        }} /><span className="task-estimate-unit" aria-hidden>人天</span></DetailRow>
        {fieldError('estimate')}
        <DetailRow label="所属迭代" readOnly={metadataDisabled || !value.businessLineId || !iterationEnabled}><IconCircleMinus size={16} stroke={1.5} className={`shrink-0 ${PROPERTY_NEUTRAL_ICON_CLASS}`} aria-hidden /><Select rightSection={null} zIndex={1300} placeholder={iterationEnabled ? "选择迭代" : "当前业务线不启用迭代"} aria-label="所属迭代" data={options.iterations} value={value.iterationId} disabled={metadataDisabled || !value.businessLineId || !iterationEnabled} clearable onChange={(next: string | null) => set('iterationId', next)} /></DetailRow>
        {fieldError('schedule')}
        <h3>归属关联</h3>
        <DetailRow label="主导业务线" readOnly={disabled}><SidebarBusinessLineSelect renderValue={() => <>{businessLabel ? <PropertyTag variant="mono" tone="brand" className="requirement-business-tag"><CascaderOptionLabel text={businessLabel} alwaysShow>{businessLabel.split(' / ').pop()}</CascaderOptionLabel></PropertyTag> : <PropertyEmptyValue field="主导业务线" readOnly={disabled} />}</>} selectProps={{ 'aria-label': '主导业务线 *', rightSection: null, classNames: { section: '!hidden' } }} zIndex={1300} withinPortal placeholder="选择业务线" options={options.businessLines} value={value.businessLineId} disabled={disabled} searchable allowClear={false} onChange={next => onChange({ ...value, businessLineId: next ?? '', iterationId: next === value.businessLineId ? value.iterationId : null })} /></DetailRow>
        {fieldError('businessLineId')}
        <h3>参与人员</h3>
        <DetailRow label="关注人" readOnly={disabled} fieldClassName="!px-0 [&>div]:w-full"><PropertyMembersPreview readOnly={disabled} disabled={followers.opened} users={value.followerIds.map(id => ({ userId: id, label: options.users.find(user => user.value === id)?.label || id, avatarUrl: options.users.find(user => user.value === id)?.avatarUrl }))}><SidebarUserMultiSelect className="min-w-0 w-full" {...propertyMenuProps('people')} searchPlaceholder="搜索关注人" searchBoxLoading={peopleLoading} nothingFound={<EmptyState variant="compact" label="暂无匹配人员" />} onDropdownOpen={followers.open} onDropdownClose={() => void followers.commit()} renderOption={({ option, checked }) => { const id = typeof option === 'string' ? option : option.value; const user = options.users.find(item => item.value === id); return <SidebarUserOptionRow avatarUrl={user?.avatarUrl} label={user?.label || id} trailing={<SidebarUserOptionCheck checked={checked} />} />; }} dropdownOpened={followers.opened} onKeyDownCapture={event => { if (event.key === 'Escape' && !event.nativeEvent.isComposing) { event.preventDefault(); event.stopPropagation(); void followers.commit(); } }} targetComponent={({ dropdownOpened }) => <button type="button" aria-label="选择关注人" aria-expanded={dropdownOpened} disabled={disabled} onClick={() => { if (followers.opened) void followers.commit(); else followers.open(); }} className="flex h-6 min-w-0 w-full cursor-pointer items-center gap-1 rounded-full border-0 bg-transparent px-2 py-0 disabled:cursor-default">{visibleFollowers.length ? visibleFollowers.slice(0, 3).map(id => { const user = options.users.find(item => item.value === id); return <span key={id}><Avatar size={16} src={user?.avatarUrl} name={user?.label}>{!user?.avatarUrl && (user?.label || id).slice(0, 1)}</Avatar></span>; }) : <PropertyEmptyValue field="关注人" readOnly={disabled} />}{visibleFollowers.length > 3 && <span className="property-count">+{visibleFollowers.length - 3}</span>}</button>} classNames={{ section: '!hidden' }} rightSection={null} placeholder="可选" aria-label="关注人" data={options.users} value={followers.opened ? followers.draft : value.followerIds} disabled={disabled} onSearchChange={onPeopleSearch} onChange={followers.updateDraft} /></PropertyMembersPreview></DetailRow>
        {peopleError && <div role="alert" className="flex items-center gap-1 text-xs text-[var(--color-text-text-error,var(--app-danger))]">{peopleError}<Button type="text" size="xs" onClick={onPeopleRetry}>重试</Button></div>}
    </aside>;
}
