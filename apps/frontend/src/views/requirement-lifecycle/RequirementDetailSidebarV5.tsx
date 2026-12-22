import { canAssignRequirementToProject } from '@/api/projectRequirementAssignment';
import { useSidebarFieldPointerDismiss } from '@/ui/PropertyFieldDismiss';
import { PropertySelect } from '@/ui/PropertySelect';
import { PropertySelectOption } from '@/ui/PropertySelectOption';
import { CascaderOptionLabel } from '@/ui/CascaderOptionViews';
import { SidebarMultilineTextField } from './SidebarMultilineTextField';
import { RequirementReviewResultDisplay, REQUIREMENT_REVIEW_RESULT_LABELS, type RequirementReviewResultValue } from './RequirementAttributeValue';
import { rememberCurrentBusinessLines } from '@/components/useRecentBusinessLines';
import { PropertyMembersPreview } from '@/ui/PropertyMembersPreview';
import { PropertyCalendarIcon } from '@/ui/PropertyIcons';
import { propertyPersonName } from '@/ui/propertyPresentation';
import { PropertyTag } from '@/ui/PropertyTag';
import { PropertyEmptyValue } from '@/ui/PropertyEmptyValue';
import { IconArrowUpRight } from '@/ui/icons';
import { usePropertyEditFocus } from '@/ui/usePropertyEditFocus';
import { PropertySelectionFeedback } from '@/ui/PropertySelectionFooter';
import { RequirementMultiValueProperty } from './RequirementMultiValueProperty';
import { searchQueryPlatform } from '@/api/queryPlatformApi';
import { requirementBusinessLabel, requirementBusinessDisplayItems, resolveRequirementBusinessName } from './requirementBusinessDisplay';
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useDebounce } from 'ahooks';
import dayjs from 'dayjs';
import { Avatar as GateAvatar, Checkbox as GateCheckbox, showNotification } from '@gate/gate-ui';
import { InlineLoading, SidebarUserOptionRow, SidebarUserSelect } from '@/ui';
import { useUserPickerOrder } from '@/ui/useUserPickerOrder';
import { EmptyState } from '@/ui/EmptyState';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
    normalizeBusinessLineSelectionIds,
    resolveBusinessLineOptionSelection,
    type BusinessLineCascaderOption,
} from '@/api/parentBusinessApi';
import { formatIterationOptionLabel, useIterationsQuery, type IterationType } from '@/api/iterationApi';
import { SidebarBusinessLineSelect } from '@/components/SidebarBusinessLineSelect';
import { SidebarBusinessLineMultiCascader } from '@/components/SidebarBusinessLineMultiCascader';
import { addRequirementMembers, deleteRequirementMember, useProjectsQuery, useUsersQuery, type RequirementPatchPayload } from '@/api/requirementApi';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { useRequirementInteractionPolicyQuery } from '@/api/tagApi';
import { scheduleActivityTimelineRefresh } from '@/api/activityApi';
import { PRIORITY_MAP } from './constants';
import { areAllVisibleFlowCardsDone, resolveRequirementDetailStatusLabel, type FlowPhaseList } from './requirementDetailStatusDisplay';
import {
    resolveRequirementIterationDisplayText,
    type RequirementIterationOption,
} from './basicInfoDisplay';
import type { Priority, Requirement } from '@/types/requirementWorkflow';
import { buildRequirementWatcherDelta, getRequirementWatcherMembers } from './participantMembers';
import { notifyRequirementDetailEditStart, useRequirementDetailEditReset } from './requirementDetailEditSession';
import { isRequirementFrozen, isRequirementTerminated } from './requirementLifecycle';
import { RequirementStatusValue, RequirementPriorityValue, RequirementPriorityIcon as PriorityIcon } from './RequirementFieldValue';
import { ActualProposerField } from './ActualProposerField';
import { CreateRequirementLanguageIcon } from '@/views/requirement-create/createRequirementSidebarIcons';
import { IterationEditableField } from '@/components/properties/IterationEditableField';
import {
    SIDEBAR_FIELD_LEADING_CLASS,
    SIDEBAR_SELECT_SEARCH_DROPDOWN_CLASS,
    SIDEBAR_FIELD_VALUE_TEXT_CLASS,
    SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS,
    SidebarFieldEditor,
    SidebarFieldRow,
    SidebarFieldSelectSlot,
    SidebarFieldTrigger,
    sidebarFieldValueTextClass,
    sidebarRowInnerClass,
} from './requirementDetailSidebarRowLayout';
import { showErrorToast } from '@/utils/errorToast';
import { WorkItemTagField } from '@/components/work-item-tags/WorkItemTagField';
import { RelatedRequirementsSidebarField } from './RelatedRequirementsSidebarField';
import { RequirementInfoSidebarField } from './RequirementInfoSidebarField';
import { RequirementSitesSidebarField } from './RequirementSitesSidebarField';
import { RequirementTypeSwitchField } from './RequirementTypeSwitchField';
import { RegionalRequirementFields } from './RegionalRequirementFields';
import { SidebarDateField } from './SidebarDateField';



const SIDEBAR_BUSINESS_MULTI_CASCADER_OVERLAY_CLASS = [
    'h-full w-full',
    '[--gui-multiSelect-active-bg:transparent]',
    '[--gui-multiSelect-bg:transparent]',
    '[--gui-multiSelect-border-c:transparent]',
    '[--gui-multiSelect-border-w:0px]',
    '[--gui-multiSelect-fz:14px]',
    '[--gui-multiSelect-h:30px]',
    '[--gui-multiSelect-hover-bg:transparent]',
    '[--gui-multiSelect-input-py:0px]',
    '[--gui-multiSelect-pressed-bg:transparent]',
    '[--gui-multiSelect-r:999px]',
    '[&_.gui-multiSelect-pill]:!hidden',
    '[&_input]:!h-[30px]',
    '[&_input]:!min-h-[30px]',
    '[&_input]:!rounded-full',
    '[&_input]:!border-0',
    '[&_input]:!bg-transparent',
    '[&_input]:!text-transparent',
    '[&_input]:!caret-transparent',
].join(' ');

function resolveBusinessLineOptionLabels(ids: string[], options: BusinessLineCascaderOption[], labels?: Record<string, string>, loading = false): string[] {
    return ids.map(id => requirementBusinessLabel(id, options, labels, loading));
}

function SidebarSelectNothingFound({ loading, label }: { loading?: boolean; label: string }) {
    if (loading) {
        return (
            <div className="flex items-center justify-center px-3 py-4 text-[13px] leading-[1.3] text-[var(--color-text-text-tertiary,#a0a3a7)]">
                <InlineLoading />
            </div>
        );
    }
    return <EmptyState variant="compact" label={label} className="justify-center px-2 py-3" />;
}

const SIDEBAR_FLAT_SELECT_DROPDOWN_PROPS = {
    popoverWidth: 240,
    dropdownPosition: 'bottom-start' as const,
};

function startSidebarFieldEdit(readOnly: boolean | undefined, start: () => void) {
    if (readOnly) return;
    notifyRequirementDetailEditStart();
    start();
}

interface RequirementDetailSidebarV5Props {
    requirement: Requirement;
    businessOptions?: BusinessLineCascaderOption[];
    businessLoading?: boolean;
    currentNodeTitle?: string;
    /** 流程阶段结构（用于「全部完成」判定）；缺省时只依赖 currentNodeTitle */
    phases?: FlowPhaseList;
    onPatch?: (patch: RequirementPatchPayload) => void | Promise<unknown>;
    saving?: boolean;
    /** 详情浮层内弹窗层级，需高于详情抽屉。 */
    modalZIndex?: number;
}

const PRIORITY_OPTIONS: Array<{ value: Priority; label: string }> = [
    { value: 'P0', label: '紧急 P0' },
    { value: 'P1', label: '高 P1' },
    { value: 'P2', label: '中 P2' },
    { value: 'P3', label: '低 P3' },
];


function SidebarFieldClearButton({
    ariaLabel,
    onClear,
}: {
    ariaLabel: string;
    onClear?: () => void;
}) {
    return (
        <button
            type="button"
            data-sidebar-field-clear=""
            onClick={onClear}
            className="inline-flex size-6 shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 text-[var(--color-icon-icon-secondary,#484b51)] hover:bg-[var(--color-cmpt-button-soft,#f5f6f7)]"
            aria-label={ariaLabel}
        >
            <svg width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" aria-hidden><path d="m4 4 8 8M12 4l-8 8" /></svg>
        </button>
    );
}

export function RequirementDetailSidebarV5({
    requirement,
    businessOptions = [],
    businessLoading,
    currentNodeTitle,
    phases,
    onPatch: persistPatch,
    saving = false,
    modalZIndex,
}: RequirementDetailSidebarV5Props) {
    const onPatch = (patch: RequirementPatchPayload) => {
        if (saving || isRequirementTerminated(requirement) || requirement.status === 'suspended') return;
        // The mutation owns error feedback; callers that close on selection
        // still consume the rejection. Text editing awaits persistPatch to retain its draft.
        void Promise.resolve(persistPatch?.(patch)).catch(() => undefined);
    };
    const interactionPolicyQuery = useRequirementInteractionPolicyQuery(requirement.id);
    const currentUser = useCurrentUserStore((state) => state.user);
    const queryClient = useQueryClient();
    const patchAndRefreshActivity = (patch: RequirementPatchPayload) => {
        onPatch?.(patch);
        scheduleActivityTimelineRefresh(queryClient, 'requirement', requirement.id);
    };
    const displayBusinessIds = [...new Set([requirement.leadBusinessId, ...(requirement.businessIds ?? [])].filter((id): id is string => Boolean(id)))];
    const missingBusinessNames = displayBusinessIds.some(id => !resolveBusinessLineOptionSelection(businessOptions, id));
    // Reuse the authorized requirement query dictionary, not a broader selectable tree.
    // Direct detail links work too; this does not depend on a previously visited list.
    const businessDisplayQuery = useQuery({
        queryKey: ['requirement-business-display', requirement.spaceId, requirement.id, displayBusinessIds],
        queryFn: () => searchQueryPlatform({ entity: 'requirement', spaceId: requirement.spaceId,
            filter: { field: 'id', operator: 'equals', value: requirement.id }, page: 1, pageSize: 1 }, { skipErrorToast: true }),
        enabled: Boolean(requirement.id && requirement.spaceId && missingBusinessNames),
        staleTime: 60_000,
        retry: 1,
    });
    const businessDisplayNames = {
        ...(requirement.leadBusinessId && requirement.leadBusinessId === requirement.businessId && requirement.businessName
            ? { [requirement.leadBusinessId]: requirement.businessName } : {}),
        ...businessDisplayQuery.data?.dicts?.lead_business,
        ...businessDisplayQuery.data?.dicts?.collaborator_business,
    };
    const businessNamesLoading = businessDisplayQuery.isFetching || Boolean(businessLoading);
    const businessNamesFailed = businessDisplayQuery.isError && !businessNamesLoading;
    const missingDisplayNames = displayBusinessIds.some(id => !resolveRequirementBusinessName(id, businessOptions, businessDisplayNames));
    const leadBusiness = requirement.leadBusinessId
        ? requirementBusinessLabel(requirement.leadBusinessId, businessOptions, businessDisplayNames, businessNamesLoading, businessNamesFailed)
        : undefined;
    const collaborationBusinesses = requirementBusinessDisplayItems(
        requirement.businessIds ?? [], businessOptions, businessDisplayNames, businessNamesLoading, businessNamesFailed,
    );
    const selectedPrimaryBusinessLine = useMemo(
        () => resolveBusinessLineOptionSelection(businessOptions, requirement.leadBusinessId || undefined),
        [businessOptions, requirement.leadBusinessId],
    );
    const selectedIterationMode = selectedPrimaryBusinessLine?.iterationType ?? undefined;
    const selectedIterationType = selectedIterationMode === 'week' || selectedIterationMode === 'biweek'
        ? selectedIterationMode as IterationType
        : undefined;
    const shouldSelectIteration = Boolean(selectedIterationType);
    const {
        data: iterationsData,
        isLoading: isIterationsLoading,
        isError: isIterationsError,
    } = useIterationsQuery(
        shouldSelectIteration ? { iterationType: selectedIterationType } : undefined,
        { enabled: shouldSelectIteration },
    );
    const iterationOptions = useMemo(() => {
        const options: RequirementIterationOption[] = (iterationsData?.list ?? [])
            .slice()
            .sort((a, b) => String(a.startDate).localeCompare(String(b.startDate)))
            .map((iteration) => ({
                value: iteration.id ?? `${iteration.iterationType}-${iteration.year}-${iteration.sequence}`,
                label: formatIterationOptionLabel(iteration),
                startDate: iteration.startDate,
                endDate: iteration.endDate,
            }));
        if (requirement.iterationId && requirement.iterationName && !options.some((item) => item.value === requirement.iterationId)) {
            options.unshift({
                value: requirement.iterationId,
                label: requirement.iterationName,
            });
        }
        return options;
    }, [iterationsData?.list, requirement.iterationId, requirement.iterationName]);
    const iterationDisplayValue = resolveRequirementIterationDisplayText(
        iterationOptions,
        requirement.iterationId || undefined,
        requirement.iterationName,
    );
    const { data: projectsData, isLoading: isProjectsLoading } = useProjectsQuery(
        requirement.spaceId ? { spaceId: requirement.spaceId } : undefined,
    );
    const projectOptions = useMemo(() => {
        const list = (projectsData?.list ?? []).filter((project) => project.id === requirement.projectId || canAssignRequirementToProject(project));
        const options = list.map((project) => ({ value: project.id, label: project.name }));
        if (requirement.projectId && !list.some((project) => project.id === requirement.projectId)) {
            options.unshift({ value: requirement.projectId, label: requirement.projectName || requirement.projectId });
        }
        return options;
    }, [projectsData?.list, requirement.projectId, requirement.projectName]);
    const statusLabel = resolveRequirementDetailStatusLabel(requirement, {
        currentNodeTitle,
        phases,
    });
    const displayStatus = areAllVisibleFlowCardsDone(phases, requirement.cards) ? 'completed' : requirement.status;
    const priorityMeta = PRIORITY_MAP[requirement.priority];
    const readOnly = isRequirementTerminated(requirement) || requirement.status === 'suspended';
    const regional = Boolean(requirement.regionalInfo);
    const legacyRegionalFlow = Boolean(requirement.regionalFlow);
    const [businessEditingKey, setBusinessEditingKey] = useState<string | null>(null);
    useRequirementDetailEditReset(() => setBusinessEditingKey(null));

    useEffect(() => {
        if (readOnly) setBusinessEditingKey(null);
    }, [readOnly]);
    useEffect(() => {
        void interactionPolicyQuery.refetch();
    }, [requirement.leadBusinessId]);

    const createBusinessEditingHandler = (key: string) => (nextEditing: boolean) => {
        if (readOnly) return;
        setBusinessEditingKey((currentKey) => {
            if (nextEditing) return key;
            return currentKey === key ? null : currentKey;
        });
    };

    return (
        <fieldset disabled={saving} aria-busy={saving} className="relative m-0 flex w-full min-w-0 flex-col gap-6 border-0 p-0" data-node-id="1221:131391">
            {saving ? <span role="status" className="absolute right-0 top-0 flex items-center gap-1 text-[11px] text-[var(--color-text-text-secondary,#84888c)]"><InlineLoading />正在保存</span> : null}
            <SidebarGroup title="属性">
                <SidebarPill value={<RequirementStatusValue status={displayStatus} label={statusLabel} />} label="状态" />
                <RequirementTypeSwitchField
                    requirement={requirement}
                    currentUser={currentUser}
                    editable={!legacyRegionalFlow && !readOnly && !isRequirementFrozen(requirement)}
                    modalZIndex={modalZIndex}
                />
                <PrioritySidebarField
                    priority={requirement.priority}
                    label={priorityMeta.label || '优先级'}
                    readOnly={readOnly}
                    onChange={readOnly ? undefined : (priority) => onPatch?.({ priority })}
                />
                <RequirementInfoSidebarField key={`${requirement.id}-requirementType`} field="requirementType"
                    value={requirement.infoReviewRequirementType ?? ''} readOnly={isRequirementFrozen(requirement) || !persistPatch} saving={saving}
                    onSave={(value) => persistPatch?.({ infoReviewRequirementType: value as string })} />
                <RequirementInfoSidebarField key={`${requirement.id}-complexity`} field="complexity"
                    value={requirement.infoReviewComplexity ?? ''} readOnly={isRequirementFrozen(requirement) || !persistPatch} saving={saving}
                    onSave={(value) => persistPatch?.({ infoReviewComplexity: value as string })} />
                <RequirementInfoSidebarField key={`${requirement.id}-clientTypes`} field="clientTypes"
                    value={requirement.infoReviewClientTypes ?? []} readOnly={isRequirementFrozen(requirement) || !persistPatch} saving={saving}
                    onSave={(value) => persistPatch?.({ infoReviewClientTypes: value as string[] })} />
                <RequirementSitesSidebarField
                    key={`${requirement.id}-sites`}
                    value={requirement.infoReviewSites ?? []}
                    regional={regional}
                    required={regional}
                    readOnly={isRequirementFrozen(requirement) || !persistPatch}
                    saving={saving}
                    onSave={(infoReviewSites) => persistPatch?.({ infoReviewSites })}
                />
                <ReviewResultSidebarField
                    value={requirement.reviewResult}
                    readOnly={readOnly}
                    onChange={readOnly ? undefined : (reviewResult) => onPatch?.({ reviewResult })}
                />
                <TranslationInvolvementSidebarField
                    value={requirement.requiresTranslation === true}
                    readOnly={readOnly}
                    onChange={readOnly ? undefined : (requiresTranslation) => onPatch?.({ requiresTranslation })}
                />
                <div data-requirement-person-field="requirement_creator">
                <CreatorSidebarField avatarSize={16} creatorId={requirement.creatorId ?? ''} creatorName={requirement.creatorName ?? ''} creatorAvatarUrl={requirement.creatorAvatarUrl} readOnly={readOnly || legacyRegionalFlow} onChange={readOnly || legacyRegionalFlow ? undefined : ({ creatorId, creatorName }) => onPatch?.({ creatorId, creatorName })} />
                </div>
                <div data-requirement-person-field="actual_proposer">
                <ActualProposerField
                    label="实际提出人"
                    value={requirement.actualProposer ?? ''}
                    readOnly={readOnly}
                    onChange={(actualProposer) => persistPatch?.({ actualProposer: actualProposer || null })}
                />
                </div>
                <div className="flex min-h-[28px] w-full min-w-0 items-start">
                    <span className="flex h-[28px] w-[72px] shrink-0 items-center property-label">标签</span>
                    <div className="min-w-0 flex-1">
                    <WorkItemTagField
                        entity="requirement"
                        id={requirement.id}
                        spaceId={requirement.spaceId ?? ''}
                        tags={requirement.tags}
                        disabledTagCodes={interactionPolicyQuery.data?.disabledTagCodes ?? []}
                        readOnly={readOnly}
                        compact
                    />
                    </div>
                </div>
            </SidebarGroup>

            {regional && <SidebarGroup title="分站信息">
                <RegionalRequirementFields key={requirement.id} value={requirement.regionalInfo}
                    readOnly={isRequirementFrozen(requirement) || !persistPatch} saving={saving}
                    onChange={async (regionalInfo) => {
                        await persistPatch?.({ regionalInfo });
                        scheduleActivityTimelineRefresh(queryClient, 'requirement', requirement.id);
                    }} />
            </SidebarGroup>}
            <SidebarGroup title="时间计划">
                <SidebarPill icon={<ExpectedGoLiveCalendarIcon />} value={formatRequirementDate(requirement.createdAt)} muted={!requirement.createdAt} label="创建日期" />
                <ProposedAtField value={requirement.proposedAt} readOnly={readOnly} onChange={readOnly ? undefined : (proposedAt) => patchAndRefreshActivity({ proposedAt })} />
                <IterationEditableField
                    value={requirement.iterationId || ''}
                    displayValue={iterationDisplayValue}
                    emptyDisplay={selectedIterationType ? '选择迭代' : '未启用迭代'}
                    options={iterationOptions}
                    loading={isIterationsLoading}
                    disabled={readOnly || !selectedIterationType || isIterationsLoading || isIterationsError}
                    editable={!readOnly && Boolean(selectedIterationType)}
                    iterationEnabled={Boolean(selectedIterationType)}
                    placeholder={selectedIterationType ? '选择迭代' : '未启用迭代'}
                    label="所属迭代"
                    onChange={readOnly ? undefined : (iterationId) => patchAndRefreshActivity({ iterationId })}
                />
                {!legacyRegionalFlow && <ExpectedGoLiveField requirement={requirement} />}
            </SidebarGroup>

            <SidebarGroup title="归属关联">
                <BusinessLineEditableRow
                    label="主导业务线"
                    value={requirement.leadBusinessId}
                    displayValue={leadBusiness || '选择业务线'}
                    muted={!leadBusiness}
                    options={businessOptions}
                    displayNames={businessDisplayNames}
                    loading={businessLoading}
                    allowClear={false}
                    placeholder="选择主导业务线"
                    readOnly={readOnly}
                    editing={businessEditingKey === 'lead'}
                    onEditingChange={createBusinessEditingHandler('lead')}
                    onChange={readOnly ? undefined : (leadBusinessId) => {
                        const nextLeadBusinessId = typeof leadBusinessId === 'string' ? leadBusinessId : '';
                        const currentCollaborationBusinessIds = requirement.businessIds ?? [];
                        const nextCollaborationBusinessIds = currentCollaborationBusinessIds.filter((businessId) => businessId !== nextLeadBusinessId);
                        if (nextCollaborationBusinessIds.length !== currentCollaborationBusinessIds.length) {
                            showNotification({ type: 'warning', message: '该业务线已从协作业务线中移除' });
                        }
                        patchAndRefreshActivity({
                            leadBusinessId: nextLeadBusinessId,
                            iterationId: '',
                            ...(nextCollaborationBusinessIds.length !== currentCollaborationBusinessIds.length ? { businessIds: nextCollaborationBusinessIds } : {}),
                        });
                        void interactionPolicyQuery.refetch();
                    }}
                />
                <BusinessLineEditableRow
                    label="协作业务线"
                    value={requirement.businessIds ?? []}
                    displayValue={collaborationBusinesses.map(item => item.label).join('、') || '选择业务线'}
                    displayItems={collaborationBusinesses}
                    muted={collaborationBusinesses.length === 0}
                    options={businessOptions}
                    displayNames={businessDisplayNames}
                    loading={businessLoading}
                    multiple
                    placeholder="选择协作业务线"
                    readOnly={readOnly}
                    editing={businessEditingKey === 'collaboration'}
                    onEditingChange={createBusinessEditingHandler('collaboration')}
                    getSelectionError={(businessId) => businessId === requirement.leadBusinessId ? '协作业务线不能与主导业务线相同' : undefined}
                    onChange={readOnly ? undefined : (businessIds) => persistPatch?.({ businessIds: normalizeBusinessLineSelectionIds(businessOptions, Array.isArray(businessIds) ? businessIds : []) })}
                />
                {businessNamesFailed && missingDisplayNames && <div className="flex items-center justify-between gap-2 px-2 text-[12px] font-normal">
                    <span role="alert" className="text-[var(--function-error)]">业务线名称加载失败</span>
                    <button type="button" className="h-7 shrink-0 cursor-pointer rounded-full border-0 bg-transparent px-3 hover:bg-[var(--color-cmpt-component-hover)]"
                        aria-label="重试加载业务线名称" onClick={() => void businessDisplayQuery.refetch()}>重试</button>
                </div>}
                <ProjectEditableField value={requirement.projectId || ''} displayValue={requirement.projectName || '选择项目'} muted={!requirement.projectName} options={projectOptions} loading={isProjectsLoading} readOnly={readOnly} onChange={readOnly ? undefined : (projectId, projectName) => onPatch?.({ projectId, projectName })} />
                <RelatedRequirementsSidebarField
                    selectedRequirements={requirement.relatedRequirements ?? []}
                    readOnly={readOnly}
                    excludeId={requirement.id}
                    multiple
                    onChange={async (relatedRequirementIds) => { await persistPatch?.({ relatedRequirementIds }); }}
                />
            </SidebarGroup>

        </fieldset>
    );
}

export function RequirementSecurityAcceptanceSidebarSection({
    requirement,
    onPatch: persistPatch,
    saving = false,
}: Pick<RequirementDetailSidebarV5Props, 'requirement' | 'onPatch' | 'saving'>) {
    const readOnly = isRequirementTerminated(requirement);
    const hasSecurityAcceptanceTag = requirement.tags?.some((tag) => tag.code === 'security_acceptance' || tag.name === '安全验收') ?? false;
    if (!hasSecurityAcceptanceTag) return null;
    return <SidebarGroup title="安全验收">
        <SidebarMultilineTextField key={requirement.id} resetKey={requirement.id} label="验收信息"
            value={requirement.securityAcceptanceInfo ?? ''}
            readOnly={readOnly || !persistPatch} saving={saving}
            placeholder="填写验收信息"
            hint="补充测试地址、测试账号、仓库分支或接口文档。"
            onSave={value => {
                // Preserve the existing business rule: an empty draft never clears saved acceptance information.
                if (!value.trim()) return;
                return persistPatch?.({ securityAcceptanceInfo: value });
            }} />
    </SidebarGroup>;
}



export function RequirementWatcherSidebarSection({ requirement }: { requirement: Requirement }) {
    return <WatcherSidebarField requirement={requirement} />;
}

function normalizeUserId(value: unknown): string {
    if (value == null) return '';
    return String(value).trim();
}

function resolveWatcherDisplayName(
    userId: string,
    fallbackLabel?: ReactNode,
    labels?: Record<string, string>,
): string {
    const cached = labels?.[userId];
    if (cached) return cached;
    if (typeof fallbackLabel === 'string') return fallbackLabel;
    return userId;
}

function WatcherSidebarField({ requirement }: { requirement: Requirement }) {
    const readOnly = isRequirementFrozen(requirement);
    const queryClient = useQueryClient();
    const watchers = useMemo(() => getRequirementWatcherMembers(requirement.members), [requirement.members]);
    const [editing, setEditing] = useState(false);
    const triggerRef = usePropertyEditFocus(editing);
    const [searchInput, setSearchInput] = useState('');
    const debouncedKeyword = useDebounce(searchInput, { wait: 300 });
    const [draft, setDraft] = useState<string[]>([]);
    const [labels, setLabels] = useState<Record<string, string>>({});
    const [avatars, setAvatars] = useState<Record<string, string>>({});
    const [dropdownOpened, setDropdownOpened] = useState(false);
    const loadedLabelsRef = useRef<Map<string, string>>(new Map());
    const loadedAvatarsRef = useRef<Map<string, string>>(new Map());
    const draftRef = useRef<string[]>([]);
    const savingRef = useRef(false);
    const [localSaving, setLocalSaving] = useState(false);
    const [saveError, setSaveError] = useState('');
    const keepDropdownOpenRef = useRef(false);
    const keyword = debouncedKeyword.trim();
    const hasKeyword = keyword.length > 0;
    const { orderOptions, rememberPicks } = useUserPickerOrder();
    const { data: pagedUsersData, isLoading: isPagedUsersLoading } = useUsersQuery(
        { status: 'ACTIVE', page: 1, pageSize: 20 },
    );
    const { data: searchedUsersData, isFetching: isSearchFetching } = useUsersQuery(
        { status: 'ACTIVE', keyword },
        { enabled: hasKeyword },
    );

    useRequirementDetailEditReset(() => { if (editing) void commit(); });

    useEffect(() => {
        if (readOnly) {
            setEditing(false);
            setSearchInput('');
            setDropdownOpened(false);
        }
    }, [readOnly]);

    useEffect(() => {
        if (editing || savingRef.current || saveError) return;
        const nextDraft = watchers.map((watcher) => watcher.userId).filter(Boolean);
        const nextLabels: Record<string, string> = {};
        const nextAvatars: Record<string, string> = {};
        watchers.forEach((watcher) => {
            if (watcher.username) {
                nextLabels[watcher.userId] = watcher.username;
                loadedLabelsRef.current.set(watcher.userId, watcher.username);
            }
            if (watcher.avatarUrl) {
                nextAvatars[watcher.userId] = watcher.avatarUrl;
                loadedAvatarsRef.current.set(watcher.userId, watcher.avatarUrl);
            }
        });
        setDraft([...new Set(nextDraft)]);
        draftRef.current = [...new Set(nextDraft)];
        setLabels((prev) => ({ ...prev, ...nextLabels }));
        setAvatars((prev) => ({ ...prev, ...nextAvatars }));
    }, [watchers, editing, localSaving, saveError]);

    const userOptions = useMemo(() => {
        const list = hasKeyword ? searchedUsersData?.list : pagedUsersData?.list;
        const fromApi = (list ?? []).map((user) => {
            const cachedAvatar = loadedAvatarsRef.current.get(user.id) || avatars[user.id] || undefined;
            return {
                value: user.id,
                label: user.username || user.userKey || user.id,
                avatarUrl: user.avatarUrl || cachedAvatar,
            };
        });
        fromApi.forEach((option) => {
            loadedLabelsRef.current.set(option.value, option.label);
            if (option.avatarUrl) loadedAvatarsRef.current.set(option.value, option.avatarUrl);
        });
        const byValue = new Map(fromApi.map((option) => [option.value, option]));
        draft.forEach((userId) => {
            if (!userId || byValue.has(userId)) return;
            byValue.set(userId, {
                value: userId,
                label: loadedLabelsRef.current.get(userId) || labels[userId] || userId,
                avatarUrl: loadedAvatarsRef.current.get(userId) || avatars[userId],
            });
        });
        return orderOptions([...byValue.values()], { selectedIds: draft, searching: hasKeyword });
    }, [avatars, draft, hasKeyword, labels, orderOptions, pagedUsersData?.list, searchedUsersData?.list]);

    const rememberOptions = (options = userOptions) => {
        setLabels((prev) => {
            const next = { ...prev };
            options.forEach((option) => {
                const id = normalizeUserId(option.value);
                if (!id) return;
                next[id] = option.label;
                loadedLabelsRef.current.set(id, option.label);
            });
            return next;
        });
        setAvatars((prev) => {
            const next = { ...prev };
            options.forEach((option) => {
                const id = normalizeUserId(option.value);
                if (!id || !option.avatarUrl) return;
                next[id] = option.avatarUrl;
                loadedAvatarsRef.current.set(id, option.avatarUrl);
            });
            return next;
        });
    };

    const selectedUsers = draft.map((userId) => {
        const option = userOptions.find((item) => item.value === userId);
        return {
            userId,
            label: resolveWatcherDisplayName(userId, option?.label, labels),
            avatarUrl: option?.avatarUrl || avatars[userId],
        };
    });

    const commit = async (nextDraft = draftRef.current) => {
        if (readOnly || savingRef.current) return;
        const normalizedDraft = [...new Set(nextDraft.map(normalizeUserId).filter(Boolean))];
        const delta = buildRequirementWatcherDelta(requirement.members, normalizedDraft);
        if (delta.added.length === 0 && delta.removed.length === 0) {
            setEditing(false);
            setSearchInput('');
            setDropdownOpened(false);
            return;
        }
        savingRef.current = true;
        setLocalSaving(true); setSaveError('');
        setEditing(false); setSearchInput(''); setDropdownOpened(false);
        try {
            for (const watcher of delta.removed) {
                if (!watcher.roleKey) {
                    throw new Error(`关注人 ${watcher.userId} 缺少角色信息，无法精确移除`);
                }
                await deleteRequirementMember(requirement.id, {
                    userId: watcher.userId,
                    memberType: 'WATCHER',
                    roleKey: watcher.roleKey,
                });
            }
            if (delta.added.length > 0) {
                await addRequirementMembers(requirement.id, {
                    memberType: 'WATCHER',
                    users: delta.added,
                });
            }
            await queryClient.refetchQueries({ queryKey: ['requirement', requirement.id], type: 'active' });
            scheduleActivityTimelineRefresh(queryClient, 'requirement', requirement.id);
            showNotification({ type: 'success', message: '关注人已保存' });
        } catch (error: unknown) {
            await queryClient.invalidateQueries({ queryKey: ['requirement', requirement.id] });
            showErrorToast(error, '关注人保存失败，请重试');
            setSaveError('保存失败，请重试');
        } finally {
            savingRef.current = false;
            setLocalSaving(false);
        }
    };

    const startEditing = () => {
        startSidebarFieldEdit(readOnly || savingRef.current, () => {
            setEditing(true);
            setDropdownOpened(true);
        });
    };

    if (editing) {
        return (
            <SidebarFieldEditor onCancel={() => void commit()} label="关注人" innerClassName="overflow-hidden [&>div]:!w-full [&>div]:!min-w-0 [&>div]:!max-w-full">
                <div className="relative flex h-full min-w-0 flex-1 items-center">
                    <div className="pointer-events-none relative z-[2] flex min-w-0 items-center overflow-hidden">
                        <WatcherPillList users={selectedUsers} readOnly={readOnly} />
                    </div>
                    <div className="absolute inset-0 z-[1]">
                        <SidebarUserSelect
                            disabled={localSaving}
                            {...SIDEBAR_FLAT_SELECT_DROPDOWN_PROPS}
                            appearance="mirror"
                            h={24}
                            value={null}
                            data={userOptions.map(({ value, label }) => ({ value, label }))}
                            searchPlaceholder="搜索关注人"
                            emptyLabel="暂无匹配关注人"
                            dropdownOpened={dropdownOpened}
                            zIndex={1600}
                            popoverWidth={200}
                            loading={hasKeyword ? isSearchFetching : isPagedUsersLoading}
                            searchBoxLoading={hasKeyword ? isSearchFetching : isPagedUsersLoading}
                            placeholder=""
                            className="h-full w-full cursor-pointer [&_*]:cursor-pointer"
                            noDefaultCheckIcon
                            classNames={{ dropdown: SIDEBAR_SELECT_SEARCH_DROPDOWN_CLASS, input: SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS }}
                            onSearchChange={setSearchInput}
                            onChange={(value: string | null) => {
                                const userId = normalizeUserId(value);
                                if (!userId) return;
                                keepDropdownOpenRef.current = true;
                                const currentDraft = draftRef.current;
                                if (!currentDraft.includes(userId)) rememberPicks([userId], userOptions);
                                const nextDraft = currentDraft.includes(userId)
                                    ? currentDraft.filter((id) => id !== userId)
                                    : [...currentDraft, userId];
                                setDraft(nextDraft);
                                draftRef.current = nextDraft;
                                rememberOptions();
                                setDropdownOpened(true);
                            }}
                            onDropdownOpen={() => setDropdownOpened(true)}
                            onDropdownClose={() => {
                                if (keepDropdownOpenRef.current) {
                                    keepDropdownOpenRef.current = false;
                                    window.setTimeout(() => setDropdownOpened(true), 0);
                                    return;
                                }
                                void commit();
                            }}
                            renderOption={({ option }) => {
                                const value = typeof option === 'string' ? option : option.value;
                                const optionLabel = typeof option === 'string' ? option : option.label ?? option.value;
                                const userOption = userOptions.find((item) => item.value === value);
                                const selected = draft.includes(value);
                                return (
                                    <SidebarUserOptionRow
                                        avatarUrl={userOption?.avatarUrl}
                                        label={optionLabel}
                                        trailing={(
                                            <GateCheckbox
                                                size={16}
                                                checked={selected}
                                                readOnly
                                                className="pointer-events-none ml-auto shrink-0"
                                            />
                                        )}
                                    />
                                );
                            }}
                        />
                    </div>
                </div>
            </SidebarFieldEditor>
        );
    }

    return (
        <><PropertyMembersPreview users={selectedUsers} readOnly={readOnly || localSaving}>
            <SidebarFieldTrigger buttonRef={triggerRef}
                readOnly={readOnly || localSaving}
                label="关注人"
                innerClassName="overflow-hidden"
                aria-label={selectedUsers.length > 0 ? '编辑关注人' : '添加关注人'}
                onClick={startEditing}
            >
                <WatcherPillList users={selectedUsers} readOnly={readOnly} />
            </SidebarFieldTrigger>
        </PropertyMembersPreview>
        <PropertySelectionFeedback saving={localSaving} error={saveError} onRetry={() => void commit()} /></>
    );
}


function WatcherPlaceholderAvatar({ readOnly }: { readOnly?: boolean }) { return <PropertyEmptyValue field="关注人" readOnly={readOnly} />; }

function WatcherPillList({
    users, readOnly,
}: {
    readOnly?: boolean;
    users: Array<{ userId: string; label: string; avatarUrl?: string }>;
}) {
    if (users.length === 0) return <WatcherPlaceholderAvatar readOnly={readOnly} />;

    const visibleUsers = users.slice(0, 4);
    const hiddenCount = Math.max(0, users.length - visibleUsers.length);
    return (
        <span className="inline-flex min-w-0 items-center">
            {visibleUsers.map((user, index) => (
                <WatcherDisplayPill key={user.userId} user={user} overlapped={index > 0} />
            ))}
            {hiddenCount > 0 ? (
                <span className="-ml-1 inline-flex h-4 min-w-4 shrink-0 items-center justify-center rounded-full border border-solid border-[var(--color-bg-primary,#fff)] bg-[var(--color-cmpt-button-soft,#f5f6f7)] px-1 property-count">
                    +{hiddenCount}
                </span>
            ) : null}
        </span>
    );
}

function WatcherDisplayPill({
    user,
    overlapped,
}: {
    user: { userId: string; label: string; avatarUrl?: string };
    overlapped?: boolean;
}) {
    return (
        <GateAvatar
            size={16}
            src={user.avatarUrl || null}
            name={user.label}
            rounded
            autoContrast
            className={`${overlapped ? '!-ml-1' : ''} shrink-0 !border !border-solid !border-[var(--color-bg-primary,#fff)]`}
        >
            {!user.avatarUrl && user.label.slice(0, 1)}
        </GateAvatar>
    );
}

function formatRequirementDate(value?: number | string | null): string {
    if (value == null || value === '') return '';
    const numeric = typeof value === 'number' ? value : Number(value);
    const parsed = Number.isFinite(numeric) ? dayjs(numeric > 9_999_999_999 ? numeric : numeric * 1000) : dayjs(value);
    return parsed.isValid() ? parsed.format('YYYY-MM-DD') : '';
}

function CreatorSidebarField({
    creatorId,
    creatorName,
    creatorAvatarUrl,
    readOnly,
    avatarSize = 20,
    onChange,
}: {
    creatorId: string;
    creatorName: string;
    creatorAvatarUrl?: string;
    readOnly?: boolean;
    avatarSize?: number;
    onChange?: (patch: { creatorId: string; creatorName: string }) => void;
}) {
    const [editing, setEditing] = useState(false);
    const triggerRef = usePropertyEditFocus(editing);
    const [searchKeyword, setSearchKeyword] = useState('');
    const debouncedKeyword = useDebounce(searchKeyword, { wait: 300 });
    useRequirementDetailEditReset(() => {
        setEditing(false);
        setSearchKeyword('');
    });
    useEffect(() => {
        if (readOnly) {
            setEditing(false);
            setSearchKeyword('');
        }
    }, [readOnly]);
    const { orderOptions, rememberPicks } = useUserPickerOrder();
    const { data: usersData, isLoading: isUsersLoading } = useUsersQuery(
        { keyword: debouncedKeyword || undefined, pageSize: 20 },
    );
    const userOptions = useMemo(() => {
        const list = usersData?.list ?? [];
        const options = list.map((user) => ({
            value: user.id,
            label: user.username || user.userKey || user.id,
            avatarUrl: user.avatarUrl || undefined,
        }));
        if (creatorId && !list.some((user) => user.id === creatorId)) {
            options.unshift({
                value: creatorId,
                label: creatorName || creatorId,
                avatarUrl: creatorAvatarUrl,
            });
        }
        return orderOptions(options, { selectedIds: creatorId ? [creatorId] : [], searching: Boolean(debouncedKeyword) });
    }, [creatorAvatarUrl, creatorId, creatorName, debouncedKeyword, orderOptions, usersData?.list]);

    if (editing) {
        return (
                <SidebarFieldEditor onCancel={() => setEditing(false)} label="创建人">
                <SidebarFieldSelectSlot
                    leading={(
                        <GateAvatar size={avatarSize} src={creatorAvatarUrl || null} name={creatorName || creatorId} rounded autoContrast className="shrink-0">
                            {!creatorAvatarUrl && (creatorName?.slice(0, 1) || '-')}
                        </GateAvatar>
                    )}
                    label={propertyPersonName(creatorName) || '创建人'}
                    labelClassName={sidebarFieldValueTextClass(!creatorName)}
                >
                    <SidebarUserSelect
                        {...SIDEBAR_FLAT_SELECT_DROPDOWN_PROPS}
                        appearance="mirror"
                        value={creatorId || null}
                        data={userOptions.map(({ value, label }) => ({ value, label }))}
                        defaultDropdownOpened
                        loading={isUsersLoading}
                        searchBoxLoading={isUsersLoading}
                        searchPlaceholder="搜索创建人"
                        placeholder="搜索创建人"
                        className="h-full w-full"
                        classNames={{ dropdown: SIDEBAR_SELECT_SEARCH_DROPDOWN_CLASS }}
                    renderOption={({ option }) => {
                        const optionValue = typeof option === 'string' ? option : option.value;
                        const optionLabel = typeof option === 'string' ? option : option.label ?? option.value;
                        const data = userOptions.find((item) => item.value === optionValue);
                        return (
                            <SidebarUserOptionRow avatarUrl={data?.avatarUrl} label={data?.label || optionLabel} />
                        );
                    }}
                    onSearchChange={setSearchKeyword}
                    onChange={(value: string | null) => {
                        const selected = userOptions.find((option) => option.value === value);
                        if (value && selected && value !== creatorId) {
                            rememberPicks([value], userOptions);
                            onChange?.({ creatorId: value, creatorName: selected.label });
                        }
                        setEditing(false);
                        setSearchKeyword('');
                    }}
                    onDropdownClose={() => {
                        setEditing(false);
                        setSearchKeyword('');
                    }}
                    />
                </SidebarFieldSelectSlot>
            </SidebarFieldEditor>
        );
    }

    return (
        <SidebarFieldTrigger buttonRef={triggerRef}
            label="创建人"
            readOnly={readOnly}
            onClick={() => startSidebarFieldEdit(readOnly, () => {
                setSearchKeyword('');
                setEditing(true);
            })}
        >
            {creatorId || creatorName ? <>
                <GateAvatar size={avatarSize} src={creatorAvatarUrl || null} name={creatorName || creatorId} rounded autoContrast className="shrink-0">
                    {!creatorAvatarUrl && (creatorName?.slice(0, 1) || '-')}
                </GateAvatar>
                <CascaderOptionLabel text={creatorName} disabled={!creatorName} alwaysShow={Boolean(creatorName && propertyPersonName(creatorName) !== creatorName)} zIndex={1400} className={sidebarFieldValueTextClass(!creatorName)}>{propertyPersonName(creatorName) || '名称不可用'}</CascaderOptionLabel>
            </> : <PropertyEmptyValue field="创建人" readOnly />}
        </SidebarFieldTrigger>
    );
}

function ProposedAtField({ value, readOnly, onChange }: {
    value?: number | null;
    readOnly?: boolean;
    onChange?: (proposedAt: number) => void;
}) {
    const ms = value && (value > 9_999_999_999 ? value : value * 1000);
    const date = ms ? dayjs(ms) : null;
    return <SidebarDateField label="提出日期" placeholder="需求实际提出时间"
        value={date?.isValid() ? date.toDate() : null} readOnly={readOnly}
        onChange={(next) => onChange?.(next ? dayjs(next).unix() : 0)} />;
}

function ExpectedGoLiveField({ requirement }: { requirement: Requirement }) {
    // 发布日期由后端按 Work Item 聚合，不回退到旧的人工填写日期。
    const hasClientReleaseDate = Boolean(requirement.appExpectedReleaseDate || requirement.feExpectedReleaseDate);
    const dates = [
        { label: 'APP', value: requirement.appExpectedReleaseDate },
        { label: 'WEB', value: requirement.feExpectedReleaseDate },
        { label: '服务端', value: hasClientReleaseDate ? null : requirement.serverExpectedReleaseDate },
    ].filter((item) => Boolean(item.value));

    if (dates.length === 0) return null;
    return <>
        <div className="py-2 text-[12px] font-normal text-[var(--detail-property-text)]">发布日期</div>
        {dates.map((item) => (
            <SidebarPill
                key={item.label}
                label={item.label}
                icon={<ExpectedGoLiveCalendarIcon />}
                value={item.value}
            />
        ))}
    </>;
}


function PrioritySidebarField({
    priority,
    label,
    readOnly,
    onChange,
}: {
    priority: Priority;
    label: string;
    readOnly?: boolean;
    onChange?: (priority: Priority) => void;
}) {
    const [editing, setEditing] = useState(false);
    const triggerRef = usePropertyEditFocus(editing);
    useRequirementDetailEditReset(() => setEditing(false));
    useEffect(() => {
        if (readOnly) setEditing(false);
    }, [readOnly]);
    if (editing) {
        return (
                <SidebarFieldEditor onCancel={() => setEditing(false)} label="优先级">
                <SidebarFieldSelectSlot
                    leading={(
                        <span className={SIDEBAR_FIELD_LEADING_CLASS}>
                            <PriorityIcon priority={priority} />
                        </span>
                    )}
                    label={label}
                >
                    <PropertySelect
                        menuKind="enum"
                        h={24}
                        value={priority}
                        data={PRIORITY_OPTIONS}
                        defaultDropdownOpened
                        className="h-full w-full"
                        classNames={{
                            input: SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS,
                            section: '!hidden',
                        }}
                    renderOption={({ option, checked }) => {
                        const value = typeof option === 'string' ? option : option.value;
                        const optionLabel = typeof option === 'string' ? option : option.label ?? option.value;
                        return (
                            <PropertySelectOption checked={checked}><RequirementPriorityValue priority={value as Priority} label={optionLabel} /></PropertySelectOption>
                        );
                    }}
                    onChange={(value: string | null) => {
                        const nextPriority = value as Priority | null;
                        if (nextPriority && nextPriority !== priority) {
                            onChange?.(nextPriority);
                        }
                        setEditing(false);
                    }}
                    onDropdownClose={() => setEditing(false)}
                    />
                </SidebarFieldSelectSlot>
            </SidebarFieldEditor>
        );
    }

    return (
        <SidebarFieldTrigger buttonRef={triggerRef}
            label="优先级"
            readOnly={readOnly}
            onClick={() => startSidebarFieldEdit(readOnly, () => setEditing(true))}
        >
            <RequirementPriorityValue priority={priority} label={label} />
        </SidebarFieldTrigger>
    );
}


function normalizeRequirementReviewResult(value?: string | null): RequirementReviewResultValue | '' {
    if (value === 'passed' || value === 'failed' || value === 'unreviewed') return value;
    return '';
}

function ReviewResultSidebarField({
    value,
    readOnly,
    onChange,
}: {
    value?: string | null;
    readOnly?: boolean;
    onChange?: (value: RequirementReviewResultValue) => void;
}) {
    const normalized = normalizeRequirementReviewResult(value);
    const currentValue: RequirementReviewResultValue = normalized || 'unreviewed';
    const [editing, setEditing] = useState(false);
    const triggerRef = usePropertyEditFocus(editing);
    useRequirementDetailEditReset(() => setEditing(false));

    useEffect(() => {
        if (readOnly) setEditing(false);
    }, [readOnly]);

    const displayLabel = normalized ? REQUIREMENT_REVIEW_RESULT_LABELS[normalized] : readOnly ? '未设置评审结果' : '选择评审结果';

    if (editing) {
        return (
            <SidebarFieldEditor onCancel={() => setEditing(false)} label="评审结果">
                <SidebarFieldSelectSlot
                    leading={null}
                    label={<RequirementReviewResultDisplay value={currentValue} />}
                >
                    <PropertySelect
                        menuKind="enum"
                        h={24}
                        value={currentValue}
                        data={[
                            { value: 'unreviewed', label: REQUIREMENT_REVIEW_RESULT_LABELS.unreviewed },
                            { value: 'passed', label: REQUIREMENT_REVIEW_RESULT_LABELS.passed },
                            { value: 'failed', label: REQUIREMENT_REVIEW_RESULT_LABELS.failed },
                        ]}
                        renderOption={({ option, checked }) => <PropertySelectOption checked={checked}><RequirementReviewResultDisplay value={(typeof option === 'string' ? option : option.value) as RequirementReviewResultValue} /></PropertySelectOption>}
                        defaultDropdownOpened
                        className="h-full w-full"
                        classNames={{
                            input: SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS,
                            section: '!hidden',
                        }}
                        onChange={(nextValue: string | null) => {
                            if (nextValue === 'unreviewed' || nextValue === 'passed' || nextValue === 'failed') {
                                if (nextValue !== currentValue) onChange?.(nextValue);
                            }
                            setEditing(false);
                        }}
                        onDropdownClose={() => setEditing(false)}
                    />
                </SidebarFieldSelectSlot>
            </SidebarFieldEditor>
        );
    }

    return (
        <SidebarFieldTrigger buttonRef={triggerRef}
            label="评审结果"
            readOnly={readOnly}
            aria-label="编辑评审结果"
            onClick={() => startSidebarFieldEdit(readOnly, () => setEditing(true))}
        >
            <span className={sidebarFieldValueTextClass(!normalized)}>{normalized ? <RequirementReviewResultDisplay value={normalized} /> : <PropertyEmptyValue label={displayLabel} />}</span>
        </SidebarFieldTrigger>
    );
}

function TranslationInvolvementSidebarField({
    value,
    readOnly,
    onChange,
}: {
    value: boolean;
    readOnly?: boolean;
    onChange?: (value: boolean) => void;
}) {
    const [editing, setEditing] = useState(false);
    const triggerRef = usePropertyEditFocus(editing);
    const [draft, setDraft] = useState(value ? 'true' : 'false');
    const draftRef = useRef(draft);
    useRequirementDetailEditReset(() => setEditing(false));

    useEffect(() => {
        if (readOnly) setEditing(false);
    }, [readOnly]);

    const displayLabel = (editing ? draft : value ? 'true' : 'false') === 'true'
        ? '涉及翻译'
        : '不涉及翻译';

    if (editing) {
        return (
                <SidebarFieldEditor onCancel={() => setEditing(false)} label="翻译">
                <SidebarFieldSelectSlot
                    leading={(
                        <span className={SIDEBAR_FIELD_LEADING_CLASS}>
                            <CreateRequirementLanguageIcon involved={(editing ? draft === 'true' : value)} />
                        </span>
                    )}
                    label={displayLabel}
                >
                    <PropertySelect
                        menuKind="enum"
                        h={24}
                        value={draft}
                        data={[
                            { value: 'false', label: '不涉及翻译' },
                            { value: 'true', label: '涉及翻译' },
                        ]}
                        renderOption={({ option, checked }) => (
                            <PropertySelectOption checked={checked}>
                                <CreateRequirementLanguageIcon involved={(typeof option === 'string' ? option : option.value) === 'true'} />
                                <span>{typeof option === 'string' ? option : option.label}</span>
                            </PropertySelectOption>
                        )}
                        defaultDropdownOpened
                        className="h-full w-full"
                        classNames={{
                            input: SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS,
                            section: '!hidden',
                        }}
                        onChange={(nextValue: string | null) => {
                            if (!nextValue) return;
                            setDraft(nextValue);
                            draftRef.current = nextValue;
                            if ((nextValue === 'true') !== value) onChange?.(nextValue === 'true');
                            setEditing(false);
                        }}
                        onDropdownClose={() => setEditing(false)}
                    />
                </SidebarFieldSelectSlot>
            </SidebarFieldEditor>
        );
    }

    return (
        <SidebarFieldTrigger buttonRef={triggerRef}
            label="翻译"
            readOnly={readOnly}
            aria-label="编辑是否涉及翻译"
            onClick={() => startSidebarFieldEdit(readOnly, () => {
                const nextDraft = value ? 'true' : 'false';
                setDraft(nextDraft);
                draftRef.current = nextDraft;
                setEditing(true);
            })}
        >
            <span className={SIDEBAR_FIELD_LEADING_CLASS}>
                <CreateRequirementLanguageIcon involved={(editing ? draft === 'true' : value)} />
            </span>
            <span className={SIDEBAR_FIELD_VALUE_TEXT_CLASS}>{displayLabel}</span>
        </SidebarFieldTrigger>
    );
}

function ProjectEditableField({
    value,
    displayValue,
    muted,
    options,
    loading,
    readOnly,
    onChange,
}: {
    value: string;
    displayValue: string;
    muted?: boolean;
    options: Array<{ value: string; label: string }>;
    loading?: boolean;
    readOnly?: boolean;
    onChange?: (projectId: string, projectName?: string) => void;
}) {
    const [editing, setEditing] = useState(false);
    const triggerRef = usePropertyEditFocus(editing);
    const [searchValue, setSearchValue] = useState('');
    useRequirementDetailEditReset(() => setEditing(false));
    useEffect(() => {
        if (editing) {
            document.body.classList.add('project-select-dropdown-open');
        } else {
            document.body.classList.remove('project-select-dropdown-open');
        }
        return () => {
            document.body.classList.remove('project-select-dropdown-open');
        };
    }, [editing]);
    const displayedOptions = useMemo(() => {
        const keyword = searchValue.trim().toLowerCase();
        if (!keyword) return options;
        return options.filter((option) => option.label.toLowerCase().includes(keyword));
    }, [options, searchValue]);

    if (editing) {
        return (
                <SidebarFieldEditor onCancel={() => setEditing(false)} label="所属项目">
                <SidebarFieldSelectSlot
                    leading={null}
                    label={value ? <PropertyTag variant="mono" tone="brand" className="requirement-multi-tag requirement-business-tag" ><CascaderOptionLabel text={displayValue} zIndex={1400}>{displayValue}</CascaderOptionLabel></PropertyTag> : displayValue}
                    labelClassName={sidebarFieldValueTextClass(muted)}
                >
                    <PropertySelect
                        menuKind="project"
                        value={value || null}
                        data={displayedOptions}
                        loading={loading}
                        defaultDropdownOpened
                        className="h-full w-full"
                        classNames={{
                            dropdown: SIDEBAR_SELECT_SEARCH_DROPDOWN_CLASS,
                            input: SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS,
                            section: '!hidden',
                        }}
                    search={{ value: searchValue, onChange: setSearchValue, placeholder: "搜索项目" }}
                        renderOption={({ option, checked }) => {
                        const optionLabel = typeof option === 'string' ? option : option.label ?? option.value;
                        return (
                            <PropertySelectOption checked={checked}><CascaderOptionLabel lines={2} text={optionLabel}>{optionLabel}</CascaderOptionLabel></PropertySelectOption>
                        );
                    }}
                    nothingFound={<SidebarSelectNothingFound loading={loading} label="无匹配结果" />}
                    onChange={(projectId: string | null) => {
                        if (projectId) {
                            const selected = options.find((option) => option.value === projectId);
                            onChange?.(projectId, selected?.label);
                        }
                        setEditing(false);
                    }}
                    onDropdownClose={() => {
                        setSearchValue('');
                        setEditing(false);
                    }}
                    />
                </SidebarFieldSelectSlot>
            </SidebarFieldEditor>
        );
    }

    return (
        <div className="group/property-project flex min-w-0 items-center">
        <SidebarFieldTrigger buttonRef={triggerRef}
            label="所属项目"
            readOnly={readOnly}
            onClick={() => startSidebarFieldEdit(readOnly, () => {
                setSearchValue('');
                setEditing(true);
            })}
        >
            <span className={sidebarFieldValueTextClass(muted)}>
                {value ? <PropertyTag variant="mono" tone="brand" className="requirement-multi-tag requirement-business-tag" ><CascaderOptionLabel text={displayValue} zIndex={1400}>{displayValue}</CascaderOptionLabel></PropertyTag> : <PropertyEmptyValue field="所属项目" readOnly={readOnly} />}
            </span>
        </SidebarFieldTrigger>
        {value && <a href={`/project-space/projects/${encodeURIComponent(value)}`} target="_blank" rel="noopener noreferrer" aria-label={`打开项目：${displayValue}`} title="打开项目"
            className="inline-flex size-6 shrink-0 items-center justify-center rounded-full text-[var(--color-text-text-secondary)] opacity-0 group-hover/property-project:opacity-100 group-focus-within/property-project:opacity-100 hover:bg-[var(--color-cmpt-button-soft)] focus-visible:opacity-100">
            <IconArrowUpRight size={14} stroke={1.5} aria-hidden />
        </a>}
        </div>
    );
}


export function SidebarGroup({ title, children }: { title: string; children: ReactNode }) {
    return (
        <section className="flex w-full flex-col gap-2">
            <div className="requirement-sidebar-group-title flex h-[17px] items-center px-0 text-[13px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)]">
                {title}
            </div>
            <div className="flex flex-col gap-1">{children}</div>
        </section>
    );
}
function SidebarPill({
    icon,
    value,
    muted,
    label,
    tooltip,
    multiline,
}: {
    icon?: ReactNode;
    value: ReactNode;
    muted?: boolean;
    strong?: boolean;
    label: string;
    tooltip?: string;
    multiline?: boolean;
}) {
    const content = (
        <span className={`min-w-0 text-[12px] leading-[16px] property-value-weight ${multiline ? 'break-words' : 'truncate'} ${muted ? 'text-[var(--color-text-text-tertiary,#a0a3a7)]' : 'text-[var(--detail-property-text)]'}`}>
            {value == null || value === '' ? <PropertyEmptyValue field={label} readOnly /> : value}
        </span>
    );
    return (
        <SidebarFieldRow className={multiline ? '!h-auto min-h-[28px]' : undefined}>
            <span className="flex h-6 w-[72px] shrink-0 items-center property-label">{label}</span>
            <div className={sidebarRowInnerClass({ className: multiline ? '!h-auto min-h-6' : undefined })}>
                {icon ? <span className={SIDEBAR_FIELD_LEADING_CLASS}>{icon}</span> : null}
                {tooltip ? <CascaderOptionLabel text={tooltip} zIndex={1400}>{content}</CascaderOptionLabel> : content}
            </div>
        </SidebarFieldRow>
    );
}

function BusinessLineEditableRow({
    label,
    value,
    displayValue,
    displayItems,
    displayNames,
    muted,
    options,
    loading,
    multiple,
    allowClear,
    placeholder,
    readOnly,
    editing: editingProp,
    onEditingChange,
    getSelectionError,
    onChange,
}: {
    label: string;
    value?: string | string[];
    displayValue: string;
    displayItems?: Array<{ id: string; label: string }>;
    displayNames?: Record<string, string>;
    muted?: boolean;
    options: BusinessLineCascaderOption[];
    loading?: boolean;
    multiple?: boolean;
    allowClear?: boolean;
    placeholder: string;
    readOnly?: boolean;
    editing?: boolean;
    onEditingChange?: (editing: boolean) => void;
    getSelectionError?: (value: string) => string | undefined;
    onChange?: (value?: string | string[]) => void | Promise<unknown>;
}) {
    const [innerEditing, setInnerEditing] = useState(false);
    const [multiDraft, setMultiDraft] = useState<string[]>(() => (Array.isArray(value) ? value : []));
    const multiDraftRef = useRef<string[]>(Array.isArray(value) ? value : []);
    const rowRef = useRef<HTMLDivElement>(null);
    const multiCommitRef = useRef(false);
    const [localSaving, setLocalSaving] = useState(false);
    const [saveError, setSaveError] = useState('');
    const editing = editingProp ?? innerEditing;
    const triggerRef = usePropertyEditFocus(editing);
    useRequirementDetailEditReset(() => {
        if (editing && !readOnly) { if (multiple) void saveDraft(); else dismissEditing(); }
        else setEditing(false);
    });
    const setEditing = (nextEditing: boolean) => {
        if (editingProp === undefined) {
            setInnerEditing(nextEditing);
            return;
        }
        onEditingChange?.(nextEditing);
    };
    useEffect(() => {
        if (readOnly) setEditing(false);
    }, [readOnly]);

    useEffect(() => {
        if (!editing && multiple && !multiCommitRef.current && !saveError) {
            const nextValue = Array.isArray(value) ? value : [];
            multiDraftRef.current = nextValue;
            setMultiDraft(nextValue);
        }
    }, [editing, multiple, value, localSaving, saveError]);

    const clearSingleValue = useCallback(() => {
        onChange?.('');
        setEditing(false);
    }, [onChange]);

    const dismissEditing = () => {
        if (multiCommitRef.current) return;
        const original = Array.isArray(value) ? value : [];
        multiDraftRef.current = original;
        setMultiDraft(original);
        setSaveError('');
        setEditing(false);
    };
    const saveDraft = async () => {
        if (readOnly || multiCommitRef.current) return;
        const next = [...new Set(multiDraftRef.current)];
        const current = Array.isArray(value) ? value : [];
        if (next.length === current.length && next.every(id => current.includes(id))) { dismissEditing(); return; }
        multiCommitRef.current = true;
        setLocalSaving(true);
        setSaveError('');
        setEditing(false);
        try {
            await onChange?.(next);
            rememberCurrentBusinessLines(next.filter(id => !current.includes(id)).reverse());
        } catch { setSaveError('保存失败，请重试'); }
        finally { multiCommitRef.current = false; setLocalSaving(false); }
    };

    useSidebarFieldPointerDismiss({
        editing,
        containerRef: rowRef,
        onClear: clearSingleValue,
        onDismiss: () => { if (multiple) void saveDraft(); else dismissEditing(); },
    });

    if (editing) {
        const singleValue = typeof value === 'string' ? value : '';
        const canClear = !multiple && allowClear && Boolean(singleValue);
        const mirrorItems = multiple ? resolveBusinessLineOptionLabels(multiDraft, options, displayNames) : [];
        const singleParts = displayValue.split(' / ');
        const singleMirrorLabel = (singleParts[singleParts.length - 1] || displayValue) || placeholder;
        return (
                <SidebarFieldEditor onCancel={() => { if (multiple) void saveDraft(); else dismissEditing(); }} ref={rowRef} withClear={canClear} label={label}>
                <SidebarFieldSelectSlot
                    leading={null}
                    label={!multiple ? singleMirrorLabel : undefined}
                    labelClassName={!multiple ? sidebarFieldValueTextClass(muted && !displayValue) : undefined}
                    hideMirror={multiple}
                    overlayFullBleed
                >
                    {multiple ? (
                        <SidebarBusinessLineMultiCascader
                            dropdownOpened={editing}
                            value={multiDraft}
                            options={options}
                            loading={loading}
                            disabled={readOnly || localSaving}
                            placeholder={placeholder}
                            allowClear
                            className={SIDEBAR_BUSINESS_MULTI_CASCADER_OVERLAY_CLASS}
                            zIndex={1300}
                            targetComponent={({ onClick, dropdownOpened }) => (
                                <button
                                    type="button"
                                    className="flex h-full w-full min-w-0 cursor-pointer items-center gap-1 rounded-full bg-transparent px-2 text-left"
                                    aria-expanded={Boolean(dropdownOpened)}
                                    aria-label={`选择${label}业务线`}
                                    onClick={onClick}
                                >
                                    {mirrorItems.length > 0 ? (
                                        <BusinessLinePillOverflow items={mirrorItems} previewDisabled />
                                    ) : (
                                        <span className={sidebarFieldValueTextClass(true)}>{placeholder}</span>
                                    )}
                                </button>
                            )}
                            onChange={(nextValue) => {
                                const nextSelection = nextValue ?? [];
                                const newlyRejectedValue = nextSelection.find(
                                    (businessId) => !multiDraftRef.current.includes(businessId)
                                        && Boolean(getSelectionError?.(businessId)),
                                );
                                if (newlyRejectedValue) {
                                    showNotification({
                                        type: 'error',
                                        message: getSelectionError?.(newlyRejectedValue) ?? '该业务线不可选',
                                    });
                                }
                                const nextDraft = getSelectionError
                                    ? nextSelection.filter((businessId) => !getSelectionError(businessId))
                                    : nextSelection;
                                multiDraftRef.current = nextDraft;
                                setMultiDraft(nextDraft);
                            }}
                            onDropdownClose={() => void saveDraft()}
                        />
                    ) : (
                        <SidebarBusinessLineSelect
                            appearance="mirror"
                            value={typeof value === 'string' ? value : undefined}
                            options={options}
                            loading={loading}
                            placeholder={placeholder}
                            defaultOpened
                            onChange={(nextValue) => {
                                onChange?.(nextValue);
                                setEditing(false);
                            }}
                            onDropdownClose={() => setEditing(false)}
                        />
                    )}
                </SidebarFieldSelectSlot>
                {canClear ? (
                    <SidebarFieldClearButton ariaLabel={`清除${label}`} onClear={clearSingleValue} />
                ) : null}
            </SidebarFieldEditor>
        );
    }

    const startEdit = () => startSidebarFieldEdit(readOnly || multiCommitRef.current, () => {
        if (!saveError) {
            const nextValue = Array.isArray(value) ? value : [];
            multiDraftRef.current = nextValue;
            setMultiDraft(nextValue);
        }
        setEditing(true);
    });
    if (multiple) return <><RequirementMultiValueProperty buttonRef={triggerRef} label={label} readOnly={readOnly || localSaving} onEdit={startEdit} tone="neutral"
        onRemove={readOnly ? undefined : id => {
            if (multiCommitRef.current) return;
            const current = saveError ? multiDraftRef.current : Array.isArray(value) ? value : [];
            const next = current.filter(item => item !== id);
            multiDraftRef.current = next;
            setMultiDraft(next);
            void saveDraft();
        }}
        values={(displayItems ?? requirementBusinessDisplayItems(Array.isArray(value) ? value : [], options, displayNames, loading))
            .filter(item => !(localSaving || saveError) || multiDraft.includes(item.id))} /><PropertySelectionFeedback saving={localSaving} error={saveError} onRetry={() => void saveDraft()} /></>;
    return (
        <SidebarFieldTrigger buttonRef={triggerRef} label={label} readOnly={readOnly} onClick={startEdit}>

            {multiple && displayItems?.length ? (
                <BusinessLinePillOverflow items={displayItems.map(item => item.label)} />
            ) : (
                /* 业务线名字长了会被截断，hover 给全称；占位文案（未选择）不弹 */
                <CascaderOptionLabel text={displayValue} disabled={muted} zIndex={1400} className="!flex-initial max-w-full">
                    <span className={muted ? sidebarFieldValueTextClass(true) : 'inline-flex min-w-0 max-w-full'}>
                        {muted ? <PropertyEmptyValue field={label} readOnly={readOnly} /> : (
                            <PropertyTag variant="mono" tone="brand" className="requirement-multi-tag requirement-business-tag">
                                {displayValue}
                            </PropertyTag>
                        )}
                    </span>
                </CascaderOptionLabel>
            )}
        </SidebarFieldTrigger>
    );
}

function BusinessLinePillOverflow({ items, previewDisabled = false }: { items: string[]; previewDisabled?: boolean }) {
    const [firstItem, ...remainingItems] = items;
    if (!firstItem) return null;

    return (
        <CascaderOptionLabel text={items.join('、')} alwaysShow={remainingItems.length > 0} disabled={previewDisabled} zIndex={1400}>
            <span className="flex min-w-0 flex-1 items-center gap-1 overflow-hidden">
                <BusinessLineDisplayPill>{firstItem}</BusinessLineDisplayPill>
                {remainingItems.length > 0 ? (
                    <BusinessLineDisplayPill shrink={false}>+{remainingItems.length}</BusinessLineDisplayPill>
                ) : null}
            </span>
        </CascaderOptionLabel>
    );
}

function BusinessLineDisplayPill({ children, shrink = true }: { children: ReactNode; shrink?: boolean }) {
    return <PropertyTag variant="mono" tone="brand" className={`requirement-business-tag requirement-multi-tag ${shrink ? 'shrink truncate' : 'shrink-0'} max-w-[120px]`}>{children}</PropertyTag>;
}


function ExpectedGoLiveCalendarIcon() { return <PropertyCalendarIcon />; }
