import { canAssignRequirementToProject } from '@/api/projectRequirementAssignment';
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import {
    Alert as GateAlert,
    Avatar as GateAvatar,
    Button as GateButton,
    Input as GateInput,
    MultiSelect as GateMultiSelect,
    SearchMultiSelect as GateSearchMultiSelect,
    Select as GateSelect,
    SelectItemCheckIcon,
    Tooltip,
    showNotification,
} from '@gate/gate-ui';
import { useDebounce } from 'ahooks';
import { useSearchParams } from 'react-router-dom';
import {
    useConfirmRequirementInfoReviewMutation,
    useRequirementInfoReviewQuery,
    useRetryRequirementInfoReviewMutation,
    type RequirementInfoReviewValues,
    type RequirementInfoReviewContent,
    type RequirementInfoReviewFields,
    type RequirementReviewNamedValue,
} from '@/api/requirementReviewApi';
import {
    getEditableBusinessTreeCascaderOptions,
    normalizeBusinessLineSelectionIds,
    resolveBusinessLineOptionSelection,
    useBusinessTreeQuery,
    type BusinessLineCascaderOption,
} from '@/api/parentBusinessApi';
import { formatIterationOptionLabel, useIterationsQuery, type IterationType } from '@/api/iterationApi';
import { useProjectsQuery, useUsersQuery } from '@/api/requirementApi';
import { BusinessLineCascader } from '@/components/BusinessLineCascader';
import { BusinessLineMultiCascader } from '@/components/BusinessLineMultiCascader';
import { RichTextEditor } from '@/components/RichTextEditor';
import { RichTextHtmlPreview } from '@/components/RichTextHtmlPreview';
import { RICH_TEXT_HTML_PREVIEW_CLASS, sanitizeRichTextHtml } from '@/components/richTextHtml';
import { previewImageFromEvent } from '@/components/richTextImagePreview';
import type { Requirement, WorkItem } from '@/types/requirementWorkflow';
import { SelectChevronIcon } from '@/ui';
import { pickAddedUserIds, useUserPickerOrder } from '@/ui/useUserPickerOrder';
import { useSearchBoxAutoFocusClass } from '@/ui/SidebarUserSelect';
import { showErrorToast } from '@/utils/errorToast';
import { getApiErrorCode } from '@/utils/request';
import { RequirementReviewAiIcon } from '../RequirementReviewAiIcon';
import { resolveRequirementDetailSpaceId } from '../basicInfoDisplay';
import { getRequirementWatcherMembers } from '../participantMembers';
import { ReviewProcessingOverlay } from './ReviewProcessingOverlay';
import {
    REQUIREMENT_REVIEW_CLIENT_TYPES,
    REQUIREMENT_INFO_FIELD_KEYS,
    requirementInfoFieldEqual,
    type RequirementInfoFieldKey,
    REQUIREMENT_REVIEW_COMPLEXITIES,
    REQUIREMENT_REVIEW_COMPLEXITY_LABELS,
    REQUIREMENT_REVIEW_PRIORITIES,
    REQUIREMENT_REVIEW_SITES,
    REQUIREMENT_REVIEW_SITE_LABELS,
    REQUIREMENT_REVIEW_SITES_TOOLTIP,
    REQUIREMENT_REVIEW_TYPES,
    createEmptyRequirementInfoReviewValues,
    ensureRequirementInfoReviewSelectedOptions,
    filterRequirementInfoReviewCollaborationBusinessIds,
    filterRequirementInfoReviewCollaborationOptions,
    formatRequirementInfoReviewClientType,
    formatRequirementInfoReviewClientTypes,
    formatRequirementInfoReviewComplexity,
    formatRequirementInfoReviewOriginalValue,
    formatRequirementInfoReviewRichTextOriginalValue,
    formatRequirementInfoReviewSites,
    isRequirementInfoReviewProcessing,
    mergeRequirementInfoReviewSelectOptions,
    normalizeRequirementInfoReviewValues,
    reconcileRequirementInfoReviewBusinessValues,
    reconcileManualReviewContent,
    resolveRequirementInfoReviewValues,
    updateRequirementInfoReviewBusinessIdentity,
    toggleRequirementInfoReviewSiteSelection,
    validateRequirementInfoReviewValues,
    type RequirementInfoReviewFieldErrors,
    type RequirementInfoReviewSelectOption,
} from './requirementInfoReviewModel';
import { EmptyState } from '@/ui/EmptyState';
import { OverflowTooltipText } from '@/ui/OverflowTooltipText';

const FIELD_CONTROL_CLASS = 'w-full min-w-0';
const FIELD_CONTROL_CLASSES = {
    wrapper: '!w-full',
    input: '!h-10 !w-full !rounded-[6px] !border-0 !bg-[var(--color-cmpt-input,#f5f6f7)] !px-2 !text-[14px] !font-medium !leading-[1.3] !text-[var(--color-text-text-primary,#070808)]',
};
const FIELD_SELECT_CLASSES = {
    wrapper: '!w-full',
    input: '!h-10 !w-full !truncate !rounded-[6px] !border-0 !bg-[var(--color-cmpt-input,#f5f6f7)] !px-2 !text-[14px] !font-medium !leading-[1.3] !text-[var(--color-text-text-primary,#070808)]',
    dropdown: '!max-w-[calc(100vw-32px)]',
    option: '!min-w-0 !max-w-full !whitespace-nowrap',
};
const TRUNCATED_SELECT_CLASSES = {
    ...FIELD_SELECT_CLASSES,
    dropdown: `${FIELD_SELECT_CLASSES.dropdown} !overflow-x-hidden`,
    options: '!overflow-x-hidden',
    option: `${FIELD_SELECT_CLASSES.option} !min-h-10 !shrink-0`,
};
const FIELD_MULTI_SELECT_CLASSES = {
    input: '!min-h-10 !w-full !rounded-[6px] !border-0 !bg-[var(--color-cmpt-input,#f5f6f7)] !px-2 !text-[14px] !font-medium !leading-[1.3] !text-[var(--color-text-text-primary,#070808)]',
    dropdown: '!max-w-[calc(100vw-32px)]',
    option: '!min-w-0 !max-w-full !whitespace-nowrap',
};
const FOLLOWER_MULTI_SELECT_CLASSES = {
    ...FIELD_MULTI_SELECT_CLASSES,
    dropdown: `${FIELD_MULTI_SELECT_CLASSES.dropdown} !overflow-x-hidden [--gui-select-item-checked-bg:var(--app-status-inprogress-bg)] [--gui-select-item-mih:40px] [--gui-select-item-my:2px] [--gui-select-item-px:8px] [--gui-select-item-r:6px] [&_.mantine-Combobox-header_input]:!h-8 [&_.mantine-Combobox-header_input]:!min-h-8`,
    options: '!overflow-x-hidden',
    option: `${FIELD_MULTI_SELECT_CLASSES.option} !h-10 !min-h-10 !overflow-hidden !px-2 !py-0 !text-[14px] !font-medium`,
};
const REQUIREMENT_REVIEW_DROPDOWN_Z_INDEX = 1100;
const REQUIREMENT_REVIEW_DROPDOWN_WIDTH = 280;
const REQUIREMENT_REVIEW_DROPDOWN_MAX_WIDTH = 'calc(100vw - 32px)';
const FIELD_DROPDOWN_PROPS = {
    popoverWidth: REQUIREMENT_REVIEW_DROPDOWN_WIDTH,
    popoverMaxWidth: REQUIREMENT_REVIEW_DROPDOWN_MAX_WIDTH,
    dropdownPosition: 'bottom-start',
    middlewares: {
        shift: { padding: 16 },
        flip: true,
        size: true,
    },
    withinPortal: true,
    zIndex: REQUIREMENT_REVIEW_DROPDOWN_Z_INDEX,
} as const;
const DESCRIPTION_PREVIEW_CLASS = RICH_TEXT_HTML_PREVIEW_CLASS;
const INFORMATION_REVIEW_AI_RETRY_ENABLED = false;
const INFORMATION_REVIEW_SITES_CHANGED_MESSAGE = '所属站点已被修改，请刷新后重新确认';
const INFORMATION_REVIEW_INFO_FIELDS_CHANGED_MESSAGE = '分类、复杂度或所属端已被修改，请刷新后重新确认';
const INFO_FIELD_LABELS = { requirementType: '分类', complexity: '复杂度', clientTypes: '所属端' };

type ReviewSelectOption = RequirementInfoReviewSelectOption;

interface RequirementInfoReviewWorkspaceProps {
    requirement: Requirement;
    workItem: WorkItem;
    onConfirmed: () => void;
}

type ReviewEditingField = keyof Pick<
    RequirementInfoReviewValues,
    | 'title'
    | 'description'
    | 'priority'
    | 'complexity'
    | 'requirementType'
    | 'clientTypes'
    | 'sites'
    | 'projectId'
    | 'iterationId'
    | 'initiatingBusinessId'
    | 'leadBusinessId'
    | 'collaborationBusinessIds'
    | 'actualProposer'
    | 'followerUserIds'
>;

function ReviewField({
    label,
    labelHint,
    required,
    ai,
    originalValue,
    originalValueFormat = 'text',
    error,
    fullWidth,
    editing,
    editable,
    displayValue,
    displayHtml,
    placeholder,
    dropdown,
    onEdit,
    children,
}: {
    label: string;
    labelHint?: string;
    required?: boolean;
    ai?: boolean;
    originalValue?: unknown;
    originalValueFormat?: 'text' | 'rich-text';
    error?: string;
    fullWidth?: boolean;
    editing?: boolean;
    editable?: boolean;
    displayValue?: ReactNode;
    displayHtml?: string;
    placeholder?: string;
    dropdown?: boolean;
    onEdit?: () => void;
    children: ReactNode;
}) {
    const originalValueHtml = originalValueFormat === 'rich-text'
        ? sanitizeRichTextHtml(String(originalValue ?? '').trim())
        : '';
    const originalValueText = originalValueFormat === 'rich-text'
        ? formatRequirementInfoReviewRichTextOriginalValue(originalValueHtml)
        : formatRequirementInfoReviewOriginalValue(originalValue);
    const hasRichTextOriginalValue = originalValueFormat === 'rich-text'
        && originalValueText !== '未填写';
    const tooltipLabel = (
        <div className="max-w-[360px] break-words text-[12px] leading-5 text-[var(--color-text-inverse-primary,#fff)]">
            <div className="text-[rgba(255,255,255,0.64)]">原值：</div>
            {hasRichTextOriginalValue ? (
                <RichTextHtmlPreview
                    className={`${RICH_TEXT_HTML_PREVIEW_CLASS} max-h-[240px] overflow-auto whitespace-normal !text-[var(--color-text-inverse-primary,#fff)] [&_*]:!text-inherit`}
                    hideCodeCopy
                    html={originalValueHtml}
                />
            ) : (
                <span className="whitespace-pre-wrap">{originalValueText}</span>
            )}
        </div>
    );
    return (
        <div className={`flex min-w-0 items-start gap-2 ${fullWidth ? 'lg:col-span-2' : ''}`}>
            <div className="flex min-h-10 w-[112px] shrink-0 items-center gap-1 py-2.5 text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">
                {required ? <span className="text-[var(--function-error,#f7594b)]">*</span> : null}
                <span>{label}</span>
                {labelHint ? (
                    <Tooltip
                        label={labelHint}
                        position="top"
                        zIndex={REQUIREMENT_REVIEW_DROPDOWN_Z_INDEX}
                    >
                        <span
                            className="inline-flex size-3.5 shrink-0 cursor-help items-center justify-center rounded-full border border-solid border-[var(--color-icon-icon-tertiary,#84888c)] text-[10px] font-semibold leading-none text-[var(--color-icon-icon-tertiary,#84888c)]"
                            tabIndex={0}
                            aria-label={`${label}提示：${labelHint}`}
                        >
                            !
                        </span>
                    </Tooltip>
                ) : null}
                {ai ? (
                    <Tooltip
                        label={tooltipLabel}
                        position="top"
                        zIndex={REQUIREMENT_REVIEW_DROPDOWN_Z_INDEX}
                    >
                        <span
                            className="ml-auto inline-flex cursor-help items-center"
                            tabIndex={0}
                            aria-label={`${label}原值：${originalValueText}`}
                        >
                            <RequirementReviewAiIcon />
                        </span>
                    </Tooltip>
                ) : null}
            </div>
            <div className="flex min-w-0 flex-1 flex-col gap-1">
                {editing ? children : (
                    <button
                        type="button"
                        // 富文本字段不整块禁用：评审结束后仍要能点开图片看大图，
                        // 能不能进编辑由下面的 onClick 判断
                        disabled={!editable && displayHtml == null}
                        className={`group/review-field flex w-full min-w-0 rounded-[6px] border-0 bg-transparent px-2 text-left text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)] outline-none transition-colors ${
                            displayHtml != null ? 'min-h-10 items-start py-2.5' : 'min-h-10 items-center'
                        } ${
                            editable
                                ? 'cursor-pointer hover:bg-[var(--color-cmpt-input,#f5f6f7)] focus-visible:bg-[var(--color-cmpt-input,#f5f6f7)]'
                                : 'cursor-default'
                        }`}
                        onClick={(event) => {
                            if (previewImageFromEvent(event.target)) {
                                event.preventDefault();
                                event.stopPropagation();
                                return;
                            }
                            if (!editable) return;
                            onEdit?.();
                        }}
                    >
                        {displayHtml != null ? (
                            displayHtml ? (
                                <RichTextHtmlPreview
                                    data-slate-editor="true"
                                    className={`${DESCRIPTION_PREVIEW_CLASS} w-full !text-[14px] !leading-[1.3] [&>:first-child]:!mt-0 [&>:last-child]:!mb-0`}
                                    hideCodeCopy
                                    html={displayHtml}
                                />
                            ) : (
                                <span className="text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                    {placeholder}
                                </span>
                            )
                        ) : (
                            <span className={`min-w-0 flex-1 truncate ${displayValue ? '' : 'text-[var(--color-text-text-tertiary,var(--app-text-muted))]'}`}>
                                {displayValue || placeholder}
                            </span>
                        )}
                        {dropdown && editable ? (
                            <SelectChevronIcon className="ml-2 opacity-0 transition-opacity group-hover/review-field:opacity-100 group-focus-visible/review-field:opacity-100" />
                        ) : null}
                    </button>
                )}
                {error ? (
                    <span className="text-[12px] leading-[1.3] text-[var(--function-error,#f7594b)]">
                        {error}
                    </span>
                ) : null}
            </div>
        </div>
    );
}

function optionLabel(
    options: ReviewSelectOption[],
    value: string | undefined,
): string {
    if (!value) return '';
    return options.find((option) => option.value === value)?.label ?? value;
}

function optionLabels(
    options: ReviewSelectOption[],
    values: string[] | undefined,
): string {
    return (values ?? []).map((value) => optionLabel(options, value)).filter(Boolean).join('、');
}

function ReviewSelectOptionContent({
    label,
    checked,
    avatarUrl,
    showAvatar = false,
}: {
    label: string;
    checked?: boolean;
    avatarUrl?: string;
    showAvatar?: boolean;
}) {
    return (
        <Tooltip
            label={label}
            position="right"
            zIndex={REQUIREMENT_REVIEW_DROPDOWN_Z_INDEX}
        >
            <span className="flex w-full min-w-0 items-center gap-2 overflow-hidden">
                {showAvatar ? (
                    <GateAvatar
                        size={20}
                        src={avatarUrl || null}
                        name={label}
                        rounded
                        autoContrast
                        className="shrink-0"
                    >
                        {!avatarUrl && label.slice(0, 1)}
                    </GateAvatar>
                ) : null}
                <span className="min-w-0 flex-1 truncate">{label}</span>
                <SelectItemCheckIcon
                    checked={checked}
                    className="ml-auto size-4 shrink-0 text-[var(--color-icon-icon-primary,var(--color-text-text-primary,#070808))]"
                />
            </span>
        </Tooltip>
    );
}


function businessOptionLabel(
    options: BusinessLineCascaderOption[],
    value: string | undefined,
): string {
    if (!value) return '';
    return resolveBusinessLineOptionSelection(options, value)?.label ?? '';
}

function mergeNamedOption(
    options: ReviewSelectOption[],
    selected: RequirementReviewNamedValue | null | undefined,
) {
    if (!selected?.id || options.some((item) => item.value === selected.id)) return options;
    return [{ value: selected.id, label: selected.name || selected.id }, ...options];
}

function mergeNamedOptions(
    options: ReviewSelectOption[],
    selected: Array<RequirementReviewNamedValue & { avatarUrl?: string }> | undefined,
) {
    const byId = new Map(options.map((item) => [item.value, item]));
    for (const item of selected ?? []) {
        if (item.id && !byId.has(item.id)) {
            byId.set(item.id, {
                value: item.id,
                label: item.name || item.id,
                avatarUrl: item.avatarUrl,
            });
        }
    }
    return [...byId.values()];
}

export function RequirementInfoReviewWorkspace({
    requirement,
    workItem,
    onConfirmed,
}: RequirementInfoReviewWorkspaceProps) {
    const [searchParams] = useSearchParams();
    const detailQuery = useRequirementInfoReviewQuery(workItem.id, true, requirement.id);
    const retryMutation = useRetryRequirementInfoReviewMutation(workItem.id);
    const confirmMutation = useConfirmRequirementInfoReviewMutation(workItem.id, requirement.id);
    const detail = detailQuery.data;
    const contextFields = detail?.sourceSnapshot?.contextFields;
    const [values, setValues] = useState<RequirementInfoReviewValues>(createEmptyRequirementInfoReviewValues);
    const [editingField, setEditingField] = useState<ReviewEditingField | null>(null);
    const [errors, setErrors] = useState<RequirementInfoReviewFieldErrors>({});
    const [dirty, setDirty] = useState(false);
    const expectedContentRef = useRef<RequirementInfoReviewContent>();
    const editedContentRef = useRef({ title: false, description: false });
    const editedSitesRef = useRef(false);
    const expectedSitesRef = useRef<string[]>([]);
    const [sitesConflict, setSitesConflict] = useState(false);
    const expectedInfoFieldsRef = useRef<RequirementInfoReviewFields>({ requirementType: null, complexity: null, clientTypes: null });
    const editedInfoFieldsRef = useRef({ requirementType: false, complexity: false, clientTypes: false });
    const [infoFieldsConflict, setInfoFieldsConflict] = useState<RequirementInfoFieldKey[]>([]);
    const conflictLatestInfoFieldsRef = useRef<RequirementInfoReviewFields>();
    const conflictLatestSitesRef = useRef<string[]>();
    const [followerKeyword, setFollowerKeyword] = useState('');
    const [rememberedFollowerOptions, setRememberedFollowerOptions] = useState<ReviewSelectOption[]>([]);
    const invalidBusinessWarningShownRef = useRef(false);
    const debouncedFollowerKeyword = useDebounce(followerKeyword, { wait: 300 });
    const spaceId = resolveRequirementDetailSpaceId(requirement.spaceId, searchParams.get('spaceId'));
    const currentWatchers = useMemo(
        () => getRequirementWatcherMembers(requirement.members),
        [requirement.members],
    );
    const reviewFallbackValues = useMemo(() => ({
        actualProposer: requirement.actualProposer ?? '',
        followerUserIds: currentWatchers.map((watcher) => watcher.userId),
        collaborationBusinessIds: requirement.businessIds,
        sites: requirement.infoReviewSites ?? [],
    }), [currentWatchers, requirement.actualProposer, requirement.businessIds, requirement.infoReviewSites]);

    const completed = detail?.reviewStatus === 'completed' || detail?.taskStatus === 'completed';
    const processing = detailQuery.isLoading || isRequirementInfoReviewProcessing(detail);
    const aiProcessing = Boolean(detail && ['pending', 'queued', 'running'].includes(detail.aiStatus));
    const currentRoundAttempts = detail?.currentRound?.attempts ?? [];
    const currentAttemptNo = detail?.currentRound?.currentAttemptNo;
    const currentAttemptStartedAt = detail?.optimisticAttemptStartedAt
        ?? currentRoundAttempts.find((attempt) => (
            attempt.attemptNo === currentAttemptNo
        ))?.startedAt
        ?? currentRoundAttempts[currentRoundAttempts.length - 1]?.startedAt
        ?? null;
    const manualFallback = Boolean(detail?.currentRound?.manualFallback);
    const failed = !manualFallback && (detail?.aiStatus === 'failed' || Boolean(detail?.error));
    const canEdit = Boolean(
        detail?.reviewStatus === 'pending_confirm'
        && detail.permissions.canConfirm,
    );
    const canEditSites = canEdit && !confirmMutation.isPending;
    const canEditInfoFields = canEdit && !confirmMutation.isPending;
    const businessesQuery = useBusinessTreeQuery(
        spaceId,
        { enabled: Boolean(spaceId) },
    );
    const { data: businessesData, isLoading: businessesLoading } = businessesQuery;
    const businessOptions = useMemo(
        () => getEditableBusinessTreeCascaderOptions(businessesData?.list ?? []),
        [businessesData?.list],
    );
    const businessTreeReady = businessesQuery.isSuccess;
    const canConfirm = canEdit && businessTreeReady;
    const descriptionPreviewHtml = useMemo(
        () => sanitizeRichTextHtml(values.description),
        [values.description],
    );
    const descriptionBlank = useMemo(
        () => formatRequirementInfoReviewRichTextOriginalValue(descriptionPreviewHtml) === '未填写',
        [descriptionPreviewHtml],
    );

    const readInfoFields = (currentDetail = detail): RequirementInfoReviewFields => ({
        requirementType: currentDetail?.latestInfoFields?.requirementType ?? (currentDetail?.latestInfoFields ? null : requirement.infoReviewRequirementType ?? null),
        complexity: currentDetail?.latestInfoFields?.complexity ?? (currentDetail?.latestInfoFields ? null : requirement.infoReviewComplexity ?? null),
        clientTypes: currentDetail?.latestInfoFields?.clientTypes ?? (currentDetail?.latestInfoFields ? null : requirement.infoReviewClientTypes ?? null),
    });

    useEffect(() => {
        setValues(createEmptyRequirementInfoReviewValues());
        setEditingField(null);
        setErrors({});
        setDirty(false);
        expectedContentRef.current = undefined;
        editedContentRef.current = { title: false, description: false };
        editedSitesRef.current = false;
        editedInfoFieldsRef.current = { requirementType: false, complexity: false, clientTypes: false };
        expectedInfoFieldsRef.current = { requirementType: null, complexity: null, clientTypes: null };
        setInfoFieldsConflict([]);
        conflictLatestInfoFieldsRef.current = undefined;
        expectedSitesRef.current = [];
        setSitesConflict(false);
        conflictLatestSitesRef.current = undefined;
        setFollowerKeyword('');
        setRememberedFollowerOptions([]);
        invalidBusinessWarningShownRef.current = false;
    }, [workItem.id, detail?.currentRound?.roundId]);

    useEffect(() => {
        if (!canEdit) setEditingField(null);
    }, [canEdit]);

    useEffect(() => {
        if (!detail || (dirty && !completed)) return;
        expectedContentRef.current = detail.latestContent;
        expectedInfoFieldsRef.current = readInfoFields();
        const nextValues = resolveRequirementInfoReviewValues(detail, reviewFallbackValues);
        expectedSitesRef.current = [...(detail.latestSites ?? nextValues.sites)];
        const normalizedValues = {
            ...nextValues,
            collaborationBusinessIds: filterRequirementInfoReviewCollaborationBusinessIds(
                nextValues.collaborationBusinessIds,
                nextValues.leadBusinessId,
            ),
        };
        const reconciled = businessesQuery.isSuccess
            ? reconcileRequirementInfoReviewBusinessValues(normalizedValues, businessOptions)
            : {
                values: normalizedValues,
                removedInvalidBusiness: false,
                removedInvalidVisibleBusiness: false,
            };
        setValues(reconciled.values);
        setErrors({});
        if (canEdit && reconciled.removedInvalidBusiness) {
            setDirty(true);
        }
        if (
            canEdit
            && reconciled.removedInvalidVisibleBusiness
            && !invalidBusinessWarningShownRef.current
        ) {
            invalidBusinessWarningShownRef.current = true;
            showNotification({
                type: 'warning',
                message: '部分已失效的业务线已自动移除，请确认后提交',
            });
        }
    }, [businessOptions, businessesQuery.isSuccess, canEdit, completed, detail, dirty, reviewFallbackValues]);

    useEffect(() => {
        if (!dirty || completed || !detail?.latestContent) return;
        const merged = reconcileManualReviewContent(values, expectedContentRef.current, detail.latestContent, editedContentRef.current);
        expectedContentRef.current = merged.expected;
        if (values.title !== merged.content.title || values.description !== merged.content.description) {
            setValues((current) => ({ ...current, ...merged.content }));
        }
    }, [dirty, completed, detail, values.title, values.description]);

    useEffect(() => {
        if (!dirty || completed || editedSitesRef.current || !detail?.latestSites) return;
        expectedSitesRef.current = [...detail.latestSites];
        if (JSON.stringify(values.sites) !== JSON.stringify(detail.latestSites)) {
            setValues((current) => ({ ...current, sites: [...detail.latestSites!] }));
        }
    }, [dirty, completed, detail?.latestSites, values.sites]);

    useEffect(() => {
        if (!dirty || completed || !detail) return;
        const latest = readInfoFields();
        const resolved = resolveRequirementInfoReviewValues(detail, reviewFallbackValues);
        const updates: Partial<RequirementInfoReviewFields> = {};
        for (const key of REQUIREMENT_INFO_FIELD_KEYS) {
            if (editedInfoFieldsRef.current[key]) continue;
            // Use raw SQL values for the guard, and resolved values for the display (NULL keeps AI fallback).
            expectedInfoFieldsRef.current = { ...expectedInfoFieldsRef.current, [key]: latest[key] };
            if (!requirementInfoFieldEqual(values[key], resolved[key])) Object.assign(updates, { [key]: resolved[key] });
        }
        if (Object.keys(updates).length > 0) setValues((current) => ({ ...current, ...updates } as RequirementInfoReviewValues));
    }, [dirty, completed, detail, reviewFallbackValues, values.requirementType, values.complexity, values.clientTypes]);

    const updateValue = <K extends keyof RequirementInfoReviewValues>(
        key: K,
        value: RequirementInfoReviewValues[K],
    ) => {
        if (!canEdit) return;
        if (REQUIREMENT_INFO_FIELD_KEYS.includes(key as RequirementInfoFieldKey)) {
            if (!canEditInfoFields) return;
            const field = key as RequirementInfoFieldKey;
            if (infoFieldsConflict.includes(field)) {
                const latest = conflictLatestInfoFieldsRef.current;
                if (!latest || requirementInfoFieldEqual(values[field], value as string | string[])) return;
                // Acknowledge only this field; another conflicted draft must retain its old baseline.
                expectedInfoFieldsRef.current = { ...expectedInfoFieldsRef.current, [field]: latest[field] };
                setInfoFieldsConflict((current) => current.filter((item) => item !== field));
            }
            editedInfoFieldsRef.current[field] = true;
        }
        if (key === 'title') editedContentRef.current.title = true;
        if (key === 'description') editedContentRef.current.description = true;
        if (key === 'sites') {
            if (!canEditSites) return;
            if (sitesConflict && !conflictLatestSitesRef.current) return;
            if (sitesConflict) {
                const nextSites = value as string[];
                if (nextSites.length === values.sites.length && nextSites.every((site) => values.sites.includes(site))) return;
                // Only a new user selection acknowledges the refreshed sites; automatic refetch must not rebase an old draft.
                expectedSitesRef.current = [...conflictLatestSitesRef.current!];
                setSitesConflict(false);
                conflictLatestSitesRef.current = undefined;
            }
            editedSitesRef.current = true;
        }
        setValues((current) => ({ ...current, [key]: value }));
        setErrors((current) => ({ ...current, [key]: undefined }));
        setDirty(true);
    };

    const updateBusinessIdentity = (
        key: 'initiatingBusinessId' | 'leadBusinessId',
        value: string,
    ) => {
        if (!canEdit) return;
        setValues((current) => updateRequirementInfoReviewBusinessIdentity(current, key, value));
        setErrors((current) => ({
            ...current,
            [key]: undefined,
            collaborationBusinessIds: undefined,
        }));
        setDirty(true);
    };

    const startEditing = (field: ReviewEditingField) => {
        if (field === 'sites' && !canEditSites) return;
        if (REQUIREMENT_INFO_FIELD_KEYS.includes(field as RequirementInfoFieldKey) && !canEditInfoFields) return;
        if (canEdit) setEditingField(field);
    };

    const { data: projectsData, isLoading: projectsLoading } = useProjectsQuery(
        spaceId ? { spaceId } : undefined,
        { enabled: Boolean(spaceId) },
    );
    const projectOptions = useMemo(() => mergeNamedOption(
        (projectsData?.list ?? []).filter((project) => project.id === contextFields?.project?.id || canAssignRequirementToProject(project)).map((project) => ({ value: project.id, label: project.name })),
        contextFields?.project,
    ), [contextFields?.project, projectsData?.list]);

    const collaborationBusinessOptions = useMemo(
        () => filterRequirementInfoReviewCollaborationOptions(
            businessOptions,
            values.leadBusinessId,
        ),
        [businessOptions, values.leadBusinessId],
    );
    const selectedLeadBusiness = useMemo(
        () => resolveBusinessLineOptionSelection(businessOptions, values.leadBusinessId || undefined),
        [businessOptions, values.leadBusinessId],
    );
    const selectedIterationMode = selectedLeadBusiness?.iterationType;
    const selectedIterationType = selectedIterationMode === 'week' || selectedIterationMode === 'biweek'
        ? selectedIterationMode as IterationType
        : undefined;
    const iterationsQuery = useIterationsQuery(
        selectedIterationType ? { iterationType: selectedIterationType } : undefined,
        { enabled: Boolean(selectedIterationType) },
    );
    const iterationOptions = useMemo(() => mergeNamedOption(
        (iterationsQuery.data?.list ?? [])
            .slice()
            .sort((a, b) => String(a.startDate).localeCompare(String(b.startDate)))
            .map((iteration) => ({
                value: iteration.id ?? `${iteration.iterationType}-${iteration.year}-${iteration.sequence}`,
                label: formatIterationOptionLabel(iteration),
            })),
        contextFields?.iteration,
    ), [contextFields?.iteration, iterationsQuery.data?.list]);

    const followerUsersQuery = useUsersQuery(
        { status: 'ACTIVE', keyword: debouncedFollowerKeyword.trim() || undefined, page: 1, pageSize: 20 },
    );
    const visibleFollowerOptions = useMemo(() => mergeNamedOptions(
        (followerUsersQuery.data?.list ?? []).map((user) => ({
            value: user.id,
            label: user.username || user.userKey || user.id,
            avatarUrl: user.avatarUrl || undefined,
        })),
        [
            ...(contextFields?.followers ?? []),
            ...currentWatchers.map((watcher) => ({
                id: watcher.userId,
                name: watcher.username || watcher.userId,
                avatarUrl: watcher.avatarUrl,
            })),
        ],
    ), [contextFields?.followers, currentWatchers, followerUsersQuery.data?.list]);
    useEffect(() => {
        setRememberedFollowerOptions((current) => (
            mergeRequirementInfoReviewSelectOptions(current, visibleFollowerOptions)
        ));
    }, [visibleFollowerOptions]);
    const { orderOptions: orderFollowerOptions, rememberPicks: rememberFollowerPicks } = useUserPickerOrder();
    const followerFocusClass = useSearchBoxAutoFocusClass(editingField === 'followerUserIds');
    // 统一选人规则：屏蔽接口巡检账号，已选置顶，其后是最近选过的人
    const followerOptions = useMemo(() => orderFollowerOptions(
        ensureRequirementInfoReviewSelectedOptions(
            mergeRequirementInfoReviewSelectOptions(rememberedFollowerOptions, visibleFollowerOptions),
            values.followerUserIds,
        ),
        { selectedIds: values.followerUserIds, searching: Boolean(debouncedFollowerKeyword.trim()) },
    ), [debouncedFollowerKeyword, orderFollowerOptions, rememberedFollowerOptions, values.followerUserIds, visibleFollowerOptions]);

    const handleRetry = async () => {
        if (!INFORMATION_REVIEW_AI_RETRY_ENABLED
            || !detail?.permissions.canRetry
            || retryMutation.isPending
            || processing) return;
        try {
            setDirty(false);
            await retryMutation.mutateAsync(detail.currentRound?.roundId);
            showNotification({ type: 'success', message: '已重新发起信息审查' });
        } catch (error: unknown) {
            showErrorToast(error, '重新审查失败，请稍后重试');
        }
    };

    const handleConfirm = async () => {
        if (!canConfirm || confirmMutation.isPending) return;
        if (infoFieldsConflict.length > 0) {
            showNotification({ type: 'warning', message: '分类、复杂度或所属端已更新，请重新选择冲突字段后确认' });
            return;
        }
        if (sitesConflict) {
            showNotification({ type: 'warning', message: '所属站点已更新，请重新选择后确认' });
            return;
        }
        const nextValues = normalizeRequirementInfoReviewValues(values);
        const nextErrors = validateRequirementInfoReviewValues(nextValues);
        setErrors(nextErrors);
        if (Object.keys(nextErrors).length > 0) {
            showNotification({ type: 'warning', message: '请补充完整必填信息' });
            return;
        }
        const roundId = detail?.currentRound?.roundId;
        if (!roundId) {
            showNotification({ type: 'error', message: '缺少当前审查轮次，请刷新后重试' });
            return;
        }
        try {
            await confirmMutation.mutateAsync({
                roundId,
                values: nextValues,
                expectedSites: [...expectedSitesRef.current],
                expectedInfoFields: { ...expectedInfoFieldsRef.current, clientTypes: expectedInfoFieldsRef.current.clientTypes === null ? null : [...expectedInfoFieldsRef.current.clientTypes] },
                ...(detail?.latestContent ? { expectedContent: expectedContentRef.current } : {}),
            });
            showNotification({ type: 'success', message: '需求信息审查已确认' });
            onConfirmed();
        } catch (error: unknown) {
            // This review endpoint wraps its business code in data.code; the request interceptor retains the fixed message.
            if (getApiErrorCode(error) === 'REVIEW_SITES_CHANGED'
                || (error instanceof Error && error.message === INFORMATION_REVIEW_SITES_CHANGED_MESSAGE)) {
                setSitesConflict(true);
                editedSitesRef.current = true;
                setDirty(true);
                conflictLatestSitesRef.current = undefined;
                setErrors((current) => ({ ...current, sites: '所属站点已更新，正在刷新，请重新选择后确认' }));
                try {
                    const refreshed = await detailQuery.refetch();
                    const latestSites = refreshed.data?.latestSites;
                    if (refreshed.isError || !latestSites) throw new Error('站点信息刷新失败');
                    conflictLatestSitesRef.current = [...latestSites];
                    setErrors((current) => ({ ...current, sites: `所属站点已更新（当前：${formatRequirementInfoReviewSites(latestSites) || '未填写'}），请重新选择后确认` }));
                } catch {
                    setErrors((current) => ({ ...current, sites: '站点信息刷新失败，请刷新页面后重新选择并确认' }));
                }
            }
            if (getApiErrorCode(error) === 'REVIEW_INFO_FIELDS_CHANGED'
                || (error instanceof Error && error.message === INFORMATION_REVIEW_INFO_FIELDS_CHANGED_MESSAGE)) {
                const previouslyEdited = { ...editedInfoFieldsRef.current };
                editedInfoFieldsRef.current = { requirementType: true, complexity: true, clientTypes: true };
                setInfoFieldsConflict([...REQUIREMENT_INFO_FIELD_KEYS]);
                setDirty(true);
                conflictLatestInfoFieldsRef.current = undefined;
                const errorsFor = (message: string) => Object.fromEntries(REQUIREMENT_INFO_FIELD_KEYS.map((key) => [key, `${INFO_FIELD_LABELS[key]}${message}`]));
                setErrors((current) => ({ ...current, ...errorsFor('已更新，正在刷新，请重新选择后确认') }));
                try {
                    const refreshed = await detailQuery.refetch();
                    if (refreshed.isError || !refreshed.data?.latestInfoFields) throw new Error('基本信息刷新失败');
                    const latest = readInfoFields(refreshed.data);
                    const conflicts = REQUIREMENT_INFO_FIELD_KEYS.filter((key) => !requirementInfoFieldEqual(expectedInfoFieldsRef.current[key], latest[key]));
                    if (conflicts.length === 0) throw new Error('基本信息刷新失败');
                    conflictLatestInfoFieldsRef.current = latest;
                    setInfoFieldsConflict(conflicts);
                    editedInfoFieldsRef.current = Object.fromEntries(REQUIREMENT_INFO_FIELD_KEYS.map((key) => [key, previouslyEdited[key] || conflicts.includes(key)])) as typeof previouslyEdited;
                    setErrors((current) => {
                        const next = { ...current };
                        for (const key of REQUIREMENT_INFO_FIELD_KEYS) next[key] = conflicts.includes(key) ? `${INFO_FIELD_LABELS[key]}已更新，请重新选择后确认` : undefined;
                        return next;
                    });
                } catch {
                    setErrors((current) => ({ ...current, ...errorsFor('信息刷新失败，请刷新页面后重新选择并确认') }));
                }
            }
            showErrorToast(error, '确认信息审查失败，请重试');
        }
    };

    if (detailQuery.isError && !detail) {
        return (
            <div className="px-4 sm:px-8">
                <GateAlert
                    type="error"
                    title="信息审查加载失败"
                    rightSection={(
                        <GateButton type="secondary" size="xs" onClick={() => void detailQuery.refetch()}>
                            重试
                        </GateButton>
                    )}
                >
                    {detailQuery.error instanceof Error ? detailQuery.error.message : '请稍后重试'}
                </GateAlert>
            </div>
        );
    }

    return (
        <section className="relative flex min-h-[520px] min-w-0 flex-col gap-8 rounded-[8px] border border-solid border-[var(--color-line-border-subtle,#f2f3f4)] bg-[var(--color-bg-primary,#fff)] p-6">
            <header className="flex items-center">
                <h2 className="m-0 text-[16px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,#070808)]">
                    需求信息审查工作区
                </h2>
            </header>

            <div className="grid min-w-0 grid-cols-1 gap-x-10 gap-y-2 lg:grid-cols-2">
                <ReviewField
                    label="需求名称"
                    required
                    ai={!detail?.currentRound?.manualReview && !detail?.latestContent}
                    originalValue={detail?.sourceSnapshot?.editableFields.title}
                    error={errors.title}
                    fullWidth
                    editing={editingField === 'title'}
                    editable={canEdit}
                    displayValue={values.title}
                    placeholder="请输入需求名称"
                    onEdit={() => startEditing('title')}
                >
                    <GateInput
                        autoFocus
                        value={values.title}
                        disabled={!canEdit}
                        invalid={Boolean(errors.title)}
                        className={FIELD_CONTROL_CLASS}
                        classNames={FIELD_CONTROL_CLASSES}
                        placeholder="请输入需求名称"
                        onChange={(event) => updateValue('title', event.currentTarget.value)}
                        onBlur={() => setEditingField(null)}
                        onKeyDown={(event) => {
                            if (event.key === 'Enter') event.currentTarget.blur();
                            if (event.key === 'Escape') setEditingField(null);
                        }}
                    />
                </ReviewField>
                <ReviewField
                    label="需求描述"
                    required
                    ai={!detail?.currentRound?.manualReview && !detail?.latestContent}
                    originalValue={detail?.sourceSnapshot?.editableFields.description}
                    originalValueFormat="rich-text"
                    error={errors.description}
                    fullWidth
                    editing={editingField === 'description'}
                    editable={canEdit}
                    displayHtml={descriptionBlank ? '' : descriptionPreviewHtml}
                    placeholder="请输入需求描述"
                    onEdit={() => startEditing('description')}
                >
                    {canEdit ? (
                        <RichTextEditor
                            autoFocus
                            value={values.description}
                            onChange={(html) => updateValue('description', html)}
                            projectId={values.projectId || requirement.projectId}
                            placeholder="请输入需求描述"
                            minHeight={120}
                        />
                    ) : (
                        <div className="w-full rounded-[6px] bg-[var(--color-cmpt-input,#f5f6f7)] p-2">
                            {descriptionBlank ? (
                                <span className="text-[14px] leading-7 text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                    暂无描述
                                </span>
                            ) : (
                                <RichTextHtmlPreview
                                    data-slate-editor="true"
                                    className={DESCRIPTION_PREVIEW_CLASS}
                                    html={descriptionPreviewHtml}
                                    hideCodeCopy
                                />
                            )}
                        </div>
                    )}
                </ReviewField>

                <ReviewField
                    label="优先级"
                    required
                    ai={!detail?.currentRound?.manualReview}
                    originalValue={detail?.sourceSnapshot?.editableFields.priority}
                    error={errors.priority}
                    editing={editingField === 'priority'}
                    editable={canEdit}
                    displayValue={values.priority}
                    placeholder="请选择优先级"
                    dropdown
                    onEdit={() => startEditing('priority')}
                >
                    <GateSelect
                        {...FIELD_DROPDOWN_PROPS}
                        defaultDropdownOpened
                        value={values.priority || null}
                        data={REQUIREMENT_REVIEW_PRIORITIES.map((value) => ({ value, label: value }))}
                        disabled={!canEdit}
                        allowDeselect={false}
                        invalid={Boolean(errors.priority)}
                        className={FIELD_CONTROL_CLASS}
                        classNames={FIELD_SELECT_CLASSES}
                        placeholder="请选择优先级"
                        onChange={(value: string | null) => updateValue('priority', value ?? '')}
                        onDropdownClose={() => setEditingField(null)}
                    />
                </ReviewField>
                <ReviewField
                    label="复杂度"
                    required
                    ai={!detail?.currentRound?.manualReview && detail?.latestInfoFields?.complexity == null}
                    originalValue={formatRequirementInfoReviewComplexity(
                        detail?.sourceSnapshot?.editableFields.complexity,
                    )}
                    error={errors.complexity}
                    editing={editingField === 'complexity'}
                    editable={canEditInfoFields}
                    displayValue={formatRequirementInfoReviewComplexity(values.complexity)}
                    placeholder="请选择复杂度"
                    dropdown
                    onEdit={() => startEditing('complexity')}
                >
                    <GateSelect
                        {...FIELD_DROPDOWN_PROPS}
                        defaultDropdownOpened
                        value={values.complexity || null}
                        data={REQUIREMENT_REVIEW_COMPLEXITIES.map((value) => ({
                            value,
                            label: REQUIREMENT_REVIEW_COMPLEXITY_LABELS[value],
                        }))}
                        disabled={!canEditInfoFields}
                        allowDeselect={false}
                        invalid={Boolean(errors.complexity)}
                        className={FIELD_CONTROL_CLASS}
                        classNames={FIELD_SELECT_CLASSES}
                        placeholder="请选择复杂度"
                        onChange={(value: string | null) => updateValue('complexity', value ?? '')}
                        onDropdownClose={() => setEditingField(null)}
                    />
                </ReviewField>
                <ReviewField
                    label="需求类型"
                    required
                    ai={!detail?.currentRound?.manualReview && detail?.latestInfoFields?.requirementType == null}
                    originalValue={detail?.sourceSnapshot?.editableFields.requirementType}
                    error={errors.requirementType}
                    editing={editingField === 'requirementType'}
                    editable={canEditInfoFields}
                    displayValue={values.requirementType}
                    placeholder="请选择需求类型"
                    dropdown
                    onEdit={() => startEditing('requirementType')}
                >
                    <GateSelect
                        {...FIELD_DROPDOWN_PROPS}
                        defaultDropdownOpened
                        value={values.requirementType || null}
                        data={REQUIREMENT_REVIEW_TYPES.map((value) => ({ value, label: value }))}
                        disabled={!canEditInfoFields}
                        allowDeselect={false}
                        invalid={Boolean(errors.requirementType)}
                        className={FIELD_CONTROL_CLASS}
                        classNames={FIELD_SELECT_CLASSES}
                        placeholder="请选择需求类型"
                        onChange={(value: string | null) => updateValue('requirementType', value ?? '')}
                        onDropdownClose={() => setEditingField(null)}
                    />
                </ReviewField>
                <ReviewField
                    label="所属端"
                    labelHint="请勾选需求发布受影响的具体端"
                    required
                    ai={!detail?.currentRound?.manualReview && detail?.latestInfoFields?.clientTypes == null}
                    originalValue={detail?.sourceSnapshot?.editableFields.clientTypes?.map(formatRequirementInfoReviewClientType)}
                    error={errors.clientTypes}
                    editing={editingField === 'clientTypes'}
                    editable={canEditInfoFields}
                    displayValue={formatRequirementInfoReviewClientTypes(values.clientTypes)}
                    placeholder="请选择所属端"
                    dropdown
                    onEdit={() => startEditing('clientTypes')}
                >
                    <GateMultiSelect
                        {...FIELD_DROPDOWN_PROPS}
                        defaultDropdownOpened
                        value={values.clientTypes}
                        data={REQUIREMENT_REVIEW_CLIENT_TYPES.map((value) => ({
                            value,
                            label: formatRequirementInfoReviewClientType(value),
                        }))}
                        disabled={!canEditInfoFields}
                        invalid={Boolean(errors.clientTypes)}
                        enablePill
                        className={FIELD_CONTROL_CLASS}
                        classNames={FIELD_MULTI_SELECT_CLASSES}
                        placeholder="请选择所属端"
                        onChange={(value) => updateValue('clientTypes', value)}
                        onDropdownClose={() => setEditingField(null)}
                    />
                </ReviewField>
                <ReviewField
                    label="所属站点"
                    labelHint={REQUIREMENT_REVIEW_SITES_TOOLTIP}
                    required
                    error={errors.sites}
                    editing={editingField === 'sites'}
                    editable={canEditSites}
                    displayValue={formatRequirementInfoReviewSites(values.sites)}
                    placeholder="请选择所属站点"
                    dropdown
                    onEdit={() => startEditing('sites')}
                >
                    <GateMultiSelect
                        {...FIELD_DROPDOWN_PROPS}
                        defaultDropdownOpened
                        value={values.sites}
                        data={REQUIREMENT_REVIEW_SITES.map((value) => ({
                            value,
                            label: REQUIREMENT_REVIEW_SITE_LABELS[value],
                        }))}
                        disabled={!canEditSites}
                        invalid={Boolean(errors.sites)}
                        enablePill
                        className={FIELD_CONTROL_CLASS}
                        classNames={FIELD_MULTI_SELECT_CLASSES}
                        placeholder="请选择所属站点"
                        onChange={(nextSites) => {
                            const added = nextSites.find((site) => !values.sites.includes(site));
                            updateValue('sites', added
                                ? toggleRequirementInfoReviewSiteSelection(values.sites, added)
                                : nextSites);
                        }}
                        onDropdownClose={() => setEditingField(null)}
                    />
                </ReviewField>
                <ReviewField
                    label="所属项目"
                    required
                    error={errors.projectId}
                    editing={editingField === 'projectId'}
                    editable={canEdit}
                    displayValue={optionLabel(projectOptions, values.projectId)}
                    placeholder="请选择所属项目"
                    dropdown
                    onEdit={() => startEditing('projectId')}
                >
                    <GateSelect
                        {...FIELD_DROPDOWN_PROPS}
                        defaultDropdownOpened
                        value={values.projectId || null}
                        data={projectOptions}
                        loading={projectsLoading}
                        disabled={!canEdit}
                        allowDeselect={false}
                        searchable
                        invalid={Boolean(errors.projectId)}
                        className={FIELD_CONTROL_CLASS}
                        classNames={TRUNCATED_SELECT_CLASSES}
                        placeholder="请选择所属项目"
                        nothingFound={<EmptyState label="暂无项目" />}
                        onChange={(value: string | null) => updateValue('projectId', value ?? '')}
                        onDropdownClose={() => setEditingField(null)}
                        renderOption={({ option, checked }) => {
                            const label = typeof option === 'string'
                                ? option
                                : option.label ?? option.value;
                            return (
                                <ReviewSelectOptionContent
                                    label={label}
                                    checked={checked}
                                />
                            );
                        }}
                    />
                </ReviewField>
                <ReviewField
                    label="所属迭代"
                    error={errors.iterationId}
                    editing={editingField === 'iterationId'}
                    editable={canEdit && Boolean(selectedIterationType)}
                    displayValue={optionLabel(iterationOptions, values.iterationId)}
                    placeholder={selectedIterationMode === 'none' ? '当前业务线不启用迭代' : '请选择所属迭代'}
                    dropdown
                    onEdit={() => startEditing('iterationId')}
                >
                    <GateSelect
                        {...FIELD_DROPDOWN_PROPS}
                        defaultDropdownOpened
                        value={values.iterationId || null}
                        data={iterationOptions}
                        loading={iterationsQuery.isLoading}
                        disabled={!canEdit || !selectedIterationType}
                        allowDeselect
                        searchable
                        className={FIELD_CONTROL_CLASS}
                        classNames={FIELD_SELECT_CLASSES}
                        placeholder={selectedIterationMode === 'none' ? '当前业务线不启用迭代' : '请选择所属迭代'}
                        onChange={(value: string | null) => updateValue('iterationId', value ?? '')}
                        onDropdownClose={() => setEditingField(null)}
                    />
                </ReviewField>
                <ReviewField
                    label="主导业务线"
                    required
                    error={errors.leadBusinessId}
                    editing={editingField === 'leadBusinessId'}
                    editable={canEdit && businessTreeReady}
                    displayValue={businessOptionLabel(businessOptions, values.leadBusinessId)}
                    placeholder="请选择主导业务线"
                    dropdown
                    onEdit={() => startEditing('leadBusinessId')}
                >
                    <BusinessLineCascader
                        value={values.leadBusinessId || undefined}
                        options={businessOptions}
                        loading={businessesLoading}
                        disabled={!canEdit || !businessTreeReady}
                        allowClear={false}
                        searchable
                        withinPortal
                        maxWidth={REQUIREMENT_REVIEW_DROPDOWN_MAX_WIDTH}
                        matchTriggerWidth={false}
                        zIndex={REQUIREMENT_REVIEW_DROPDOWN_Z_INDEX}
                        className="w-full"
                        defaultOpened
                        placeholder="请选择主导业务线"
                        onChange={(value) => {
                            updateBusinessIdentity('leadBusinessId', value ?? '');
                            updateValue('iterationId', '');
                        }}
                        onDropdownClose={() => setEditingField(null)}
                    />
                </ReviewField>
                <ReviewField
                    label="协作业务线"
                    error={errors.collaborationBusinessIds}
                    editing={editingField === 'collaborationBusinessIds'}
                    editable={canEdit && businessTreeReady}
                    displayValue={values.collaborationBusinessIds
                        .map((value) => businessOptionLabel(businessOptions, value))
                        .filter(Boolean)
                        .join('、')}
                    placeholder="请选择协作业务线（选填）"
                    dropdown
                    onEdit={() => startEditing('collaborationBusinessIds')}
                >
                    <BusinessLineMultiCascader
                        value={values.collaborationBusinessIds}
                        options={collaborationBusinessOptions}
                        loading={businessesLoading}
                        disabled={!canEdit || !businessTreeReady}
                        searchable
                        withinPortal
                        zIndex={REQUIREMENT_REVIEW_DROPDOWN_Z_INDEX}
                        popoverWidth={REQUIREMENT_REVIEW_DROPDOWN_WIDTH}
                        popoverMaxWidth={REQUIREMENT_REVIEW_DROPDOWN_MAX_WIDTH}
                        matchTriggerWidth={false}
                        dropdownClassName="!max-w-[calc(100vw-32px)] !overflow-x-hidden"
                        optionClassName="!min-h-10 !min-w-0 !max-w-full !shrink-0 !whitespace-nowrap [&>span:first-child]:!truncate [&>*:last-child]:!shrink-0"
                        className="w-full"
                        defaultDropdownOpened
                        placeholder="请选择协作业务线（选填）"
                        onChange={(selected) => updateValue(
                            'collaborationBusinessIds',
                            normalizeBusinessLineSelectionIds(collaborationBusinessOptions, selected ?? []),
                        )}
                        onDropdownClose={() => setEditingField(null)}
                    />
                </ReviewField>
                <ReviewField
                    label="需求实际提出人"
                    error={errors.actualProposer}
                    editing={editingField === 'actualProposer'}
                    editable={canEdit}
                    displayValue={values.actualProposer}
                    placeholder="请输入需求实际提出人"
                    onEdit={() => startEditing('actualProposer')}
                >
                    <GateInput
                        autoFocus
                        value={values.actualProposer}
                        disabled={!canEdit}
                        className={FIELD_CONTROL_CLASS}
                        classNames={FIELD_CONTROL_CLASSES}
                        maxLength={64}
                        placeholder="请输入需求实际提出人"
                        onChange={(event) => updateValue('actualProposer', event.currentTarget.value)}
                        onBlur={() => setEditingField(null)}
                        onKeyDown={(event) => {
                            if (event.key === 'Enter') event.currentTarget.blur();
                            if (event.key === 'Escape') setEditingField(null);
                        }}
                    />
                </ReviewField>
                <ReviewField
                    label="关注人"
                    error={errors.followerUserIds}
                    editing={editingField === 'followerUserIds'}
                    editable={canEdit}
                    displayValue={optionLabels(followerOptions, values.followerUserIds)}
                    placeholder="请选择关注人"
                    dropdown
                    onEdit={() => startEditing('followerUserIds')}
                >
                    <GateSearchMultiSelect
                        {...FIELD_DROPDOWN_PROPS}
                        defaultDropdownOpened
                        value={values.followerUserIds}
                        data={followerOptions}
                        loading={followerUsersQuery.isLoading}
                        searchBoxLoading={followerUsersQuery.isFetching}
                        disabled={!canEdit}
                        withSearchBox
                        enablePill
                        className={`${FIELD_CONTROL_CLASS} overflow-hidden [&>input]:min-w-0 [&>input]:truncate`}
                        classNames={{ ...FOLLOWER_MULTI_SELECT_CLASSES, dropdown: `${FOLLOWER_MULTI_SELECT_CLASSES.dropdown} ${followerFocusClass}` }}
                        placeholder="请选择关注人"
                        searchPlaceholder="搜索用户"
                        nothingFound={<EmptyState label="暂无匹配用户" />}
                        onSearchChange={setFollowerKeyword}
                        onChange={(value) => {
                            const selectedValues = new Set(value);
                            rememberFollowerPicks(pickAddedUserIds(values.followerUserIds, value), followerOptions);
                            setRememberedFollowerOptions((current) => mergeRequirementInfoReviewSelectOptions(
                                current,
                                followerOptions.filter((option) => selectedValues.has(option.value)),
                            ));
                            updateValue('followerUserIds', value);
                        }}
                        onDropdownClose={() => setEditingField(null)}
                        renderOption={({ option, checked }) => {
                            const value = typeof option === 'string' ? option : option.value;
                            const label = typeof option === 'string'
                                ? option
                                : option.label ?? option.value;
                            const user = followerOptions.find((item) => item.value === value);
                            const avatarUrl = user?.avatarUrl;
                            return (
                                <span className="flex w-full min-w-0 items-center gap-2">
                                    <GateAvatar
                                        size={20}
                                        src={avatarUrl || null}
                                        name={label}
                                        rounded
                                        autoContrast
                                        className="shrink-0"
                                    >
                                        {!avatarUrl && label.slice(0, 1)}
                                    </GateAvatar>
                                    <OverflowTooltipText className="min-w-0 flex-1 truncate">{label}</OverflowTooltipText>
                                    <SelectItemCheckIcon
                                        checked={checked}
                                        className="ml-auto size-4 shrink-0 text-[var(--color-icon-icon-primary,var(--color-text-text-primary,#070808))]"
                                    />
                                </span>
                            );
                        }}
                    />
                </ReviewField>
            </div>

            {businessesQuery.isError ? (
                <GateAlert
                    type="error"
                    title="业务线加载失败，请重试"
                    rightSection={(
                        <GateButton
                            type="secondary"
                            size="xs"
                            loading={businessesQuery.isFetching}
                            onClick={() => void businessesQuery.refetch()}
                        >
                            重试
                        </GateButton>
                    )}
                >
                    暂时无法校验当前可用业务线，请重试后再确认
                </GateAlert>
            ) : null}

            {failed ? (
                <div className="flex items-center justify-between gap-4 rounded-[6px] bg-[var(--function-error-soft,rgba(247,89,75,0.08))] px-3 py-2 text-[13px] text-[var(--function-error,#f7594b)]">
                    <span>{detail?.error?.message ?? 'AI 执行失败，请重试。'}</span>
                    {INFORMATION_REVIEW_AI_RETRY_ENABLED && detail?.permissions.canRetry ? (
                        <GateButton
                            type="secondary"
                            size="sm"
                            loading={retryMutation.isPending}
                            disabled={retryMutation.isPending || processing}
                            onClick={() => void handleRetry()}
                        >
                            重新审查
                        </GateButton>
                    ) : null}
                </div>
            ) : null}

            {detail?.reviewStatus === 'pending_confirm' && detail.permissions.canConfirm ? (
                <footer className="flex justify-end">
                    <GateButton
                        type="primary"
                        size="lg"
                        className="!h-10 !min-h-10"
                        loading={confirmMutation.isPending}
                        disabled={!canConfirm}
                        onClick={() => void handleConfirm()}
                    >
                        确认
                    </GateButton>
                </footer>
            ) : null}

            {processing ? (
                <ReviewProcessingOverlay
                    message={detailQuery.isLoading ? '正在加载审查信息' : 'AI信息审查中，预计3-5分钟，请稍后'}
                    startedAt={aiProcessing ? currentAttemptStartedAt : null}
                />
            ) : null}
        </section>
    );
}
