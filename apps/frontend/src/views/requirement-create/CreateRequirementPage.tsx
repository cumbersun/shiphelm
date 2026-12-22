import { canAssignRequirementToProject } from '@/api/projectRequirementAssignment';
import { PropertyMultiSelect as SearchMultiSelect } from '@/ui/PropertySelect';
import { usePropertySelectionDraft, propertySelectionEqual } from '@/ui/usePropertySelectionDraft';
import { RequirementMultiValueCell } from '@/components/advanced-entity/RequirementMultiValueCell';
import { PropertyMenuFeedback } from '@/ui/PropertyMenuFeedback';
import { CascaderOptionLabel } from '@/ui/CascaderOptionViews';
import { Checkbox as GateCheckbox } from '@gate/gate-ui';
import { FeedbackFormItem, RequiredFieldLabel } from '@/ui/FormFieldFeedback';
import './requirementCreatePresentation.css';
import { PROPERTY_TAG_CLASS } from '@/ui/PropertyTag';
import { PROPERTY_OPTION_CLASS, PROPERTY_SEARCH_CLASS, propertyMenuProps } from '@/ui/propertyPresentation';
import { IconPlus, IconX } from '@/ui/icons';
import { useAnalyticsView } from '@/lib/analytics/AnalyticsRuntime';
import { REQUIREMENT_EVENTS } from '@/lib/analytics';
import { CountedInput, REQUIREMENT_CREATE_HEADER_CLASS_NAME, REQUIREMENT_CREATE_TITLE_CLASS_NAME, REQUIREMENT_CREATE_FOOTER_CLASS_NAME, REQUIREMENT_CREATE_BODY_CLASS_NAME, REQUIREMENT_CREATE_LEFT_CLASS_NAME, REQUIREMENT_CREATE_LEFT_SCROLL_CLASS_NAME } from './createRequirementFormLayout';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Form } from 'antd';
import {
    Alert as GateAlert,
    Button as GateButton,
    showNotification,
} from '@gate/gate-ui';
import { DrawerClose, FileUpload, type FileUploadItem } from '@/ui';
import { useUserPickerOrder } from '@/ui/useUserPickerOrder';
import { ConcentricRing as GateLoading } from '@/ui/ConcentricRing';
import { SelectInfiniteScroll } from '@/ui/SelectInfiniteScroll';
import {
    buildFormDraftKey,
    clearFormDraft,
    hasDraftChanges,
    readFormDraft,
    saveOrClearFormDraft,
} from '@/utils/formDraft';
import type { RequirementCreateDraftSnapshot } from './requirementCreateDraft';
import { resolveRequirementCreateInitialValues } from './requirementCreateInitialValues';
import {
    fromRequirementCreateDraftSnapshot,
    isRequirementCreateDraftRestorable,
    isRequirementCreateDraftSnapshot,
    toRequirementCreateDraftSnapshot,
} from './requirementCreateDraft';
import {
    findBusinessSpaceIdInTree,
    resolveLeadBusinessSpaceId,
    resolveRequirementCreateSpaceId,
} from './requirementCreateSpace';
import { RequirementAttachmentUploadButton } from '@/views/requirement-lifecycle/RequirementAttachmentUploadButton';
import { REQUIREMENT_DESCRIPTION_TEMPLATE, isRequirementDescriptionTemplate } from './requirementDescriptionTemplate';
import { RequirementConfirmDialogV5 } from '@/views/requirement-lifecycle/RequirementConfirmDialogV5';
import { filledRegionalFields, isRegionalTemplateKey } from '@/views/requirement-lifecycle/regionalRequirementModel';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { useDebounce } from 'ahooks';
import dayjs from 'dayjs';
import { RichTextEditor } from '@/components/rich-text-editor';
import { MANAGEMENT_FORM_CLASS_NAME } from '@/components/advanced-entity/managementFormStyles';
import {
    useCreateRequirementMutation,
    useProjectsQuery,
    useRecentRequirementSelectionQuery,
    useRequirementTemplateOptionsQuery,
    useSearchRequirementsForRelatedQuery,
    useUsersQuery,
} from '@/api/requirementApi';
import {
    isRelatedRequirementSearchOptionVisible,
    mergeRelatedRequirementOptions,
    toRelatedRequirementOption,
} from '@/views/requirement-lifecycle/relatedRequirementSelectModel';
import {
    countSelectableBusinessTreeOptions,
    flattenBusinessTree,
    getSelectableBusinessTreeCascaderOptions,
    normalizeBusinessLineSelectionIds,
    resolveBusinessLineSelection,
    resolveBusinessLineOptionLabels,
    resolveBusinessLineOptionSelection,
    useBusinessTreeQuery,
} from '@/api/parentBusinessApi';
import { formatIterationOptionLabel, useIterationsQuery, type IterationType } from '@/api/iterationApi';
import { useSpacesQuery } from '@/api/spaceApi';
import { CreateRequirementSidebar } from './CreateRequirementSidebar';
import {
    createAttachment,
    REQUIREMENT_ATTACHMENT_ENTITY_TYPE,
    REQUIREMENT_ATTACHMENT_MAX_COUNT,
    REQUIREMENT_ATTACHMENT_UPLOAD_CATEGORY,
} from '@/api/attachmentApi';
import { uploadProjectMaterial } from '@/api/projectMaterialsApi';
import { useRolesQuery } from '@/api/rolesApi';
import type { Priority, Requirement } from '@/types/requirementWorkflow';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import {
    findMissingRequiredRequirementParticipantRole,
    getRequirementParticipantRoles,
    isRegularRequirementTemplate,
    getRequirementParticipantRoleLabel,
    INITIAL_REQUIREMENT_CREATE_PARTICIPANT_ROLES,
    getParticipantRoleIdentity,
    isLegacyPmRoleKey,
    isRequirementParticipantRoleRemovable,
    syncParticipantRoleRequirements,
} from '@/constants/roleConfig';
import { scrollToFirstFormError } from '@/utils/formScroll';
import { getErrorMessage, wasErrorToastShown } from '@/utils/errorToast';
import { buildRoleCatalogOptions } from '@/utils/roleCatalogOptions';
import {
    isAllowedRequirementAttachmentFile,
    REQUIREMENT_ATTACHMENT_ACCEPT,
    REQUIREMENT_ATTACHMENT_MAX_SIZE_BYTES,
    REQUIREMENT_ATTACHMENT_MAX_SIZE_MIB,
    REQUIREMENT_ATTACHMENT_SUPPORTED_DESCRIPTION,
} from '@/views/requirement-lifecycle/requirementAttachmentModel';
import type { CreateRequirementInitialValues } from './requirementCopyModel';

/** 无 keyword 时按文档使用分页；与「仅 keyword、不传 pageSize」分支区分 */
const USERS_PAGE_SIZE = 20;
// TODO(Product): 当前按交互稿默认“不涉及翻译”；产品确认默认值后只需调整此处。
const DEFAULT_TRANSLATION_INVOLVEMENT = 'false';
/** 关联需求下拉固定高度 */
const RELATED_REQUIREMENT_DROPDOWN_MAX_HEIGHT = 249;
const REQUIREMENT_DROPDOWN_Z_INDEX = 1200;
const RELATED_REQUIREMENT_PILL_CLASS = 'inline-flex h-5 min-h-5 items-center rounded-full bg-[var(--color-cmpt-button-soft,#f5f6f7)] px-2 text-[12px] font-medium leading-none text-[var(--color-icon-icon-secondary,#484b51)]';


function hasRequirementDescriptionContent(value: unknown) {
    const raw = typeof value === 'string' ? value.trim() : '';
    if (!raw) return false;
    if (/<img\b/i.test(raw)) return true;
    return raw.replace(/<[^>]*>/g, '').replace(/&nbsp;|&#160;/gi, ' ').trim().length > 0;
}

function notifyError(error: unknown, fallback: string) {
    if (wasErrorToastShown(error)) return;
    showNotification({ type: 'error', message: getErrorMessage(error, fallback) });
}

interface CreateRequirementPageProps {
    embedded?: boolean;
    withHeader?: boolean;
    onSubmittingChange?: (submitting: boolean) => void;
    onCancel?: () => void;
    onCreated?: (createdRequirement: Requirement) => void;
    navigateAfterCreated?: boolean;
    spaceId?: string | null;
    initialProjectId?: string;
    initialValues?: CreateRequirementInitialValues;
    feedbackId?: string;
    competitorMonitorSource?: { deliveryId: string; itemId: string };
}

interface RequirementUserOption {
    value: string;
    label: string;
    avatarUrl?: string;
}

/** 创建需求 */
/** 表单草稿写入防抖，避免每敲一个字符都碰 localStorage */
const REQUIREMENT_CREATE_DRAFT_DEBOUNCE_MS = 400;

/** 初值来源最长等待时间：超过就用已到齐的部分先把表单填上，别让用户对着空表单干等。 */
const REQUIREMENT_CREATE_SEED_TIMEOUT_MS = 1500;

export function CreateRequirementPage({
    embedded = false,
    withHeader = true,
    onSubmittingChange,
    onCancel,
    onCreated,
    navigateAfterCreated = true,
    spaceId,
    initialProjectId,
    initialValues,
    feedbackId,
    competitorMonitorSource,
}: CreateRequirementPageProps = {}) {
    useAnalyticsView(REQUIREMENT_EVENTS.CREATE_OPEN, 'create', { source: embedded ? 'drawer' : 'page', space_id: spaceId, project_id: initialProjectId });
    const navigate = useNavigate();
    const [searchParams] = useSearchParams();
    const createReq = useCreateRequirementMutation({ skipErrorToast: true });
    const {
        data: templateOptionsData,
        isLoading: isTemplateOptionsLoading,
        isError: isTemplateOptionsError,
        error: templateOptionsError,
        refetch: refetchTemplates,
    } = useRequirementTemplateOptionsQuery('PUBLISHED');
    /** 无搜索关键字：分页首屏；解析当前创建人、参与人默认下拉 */
    const { data: pagedUsersData, isLoading: isPagedUsersLoading, isError: isUsersError, refetch: refetchUsers } = useUsersQuery({
        status: 'ACTIVE',
        page: 1,
        pageSize: USERS_PAGE_SIZE,
    });
    const [participantSearchInput, setParticipantSearchInput] = useState('');
    const debouncedParticipantKeyword = useDebounce(participantSearchInput, { wait: 300 });
    const participantKeyword = debouncedParticipantKeyword.trim();
    const hasParticipantKeyword = participantKeyword.length > 0;
    const { data: participantSearchedUsersData, isFetching: isParticipantSearchFetching, isError: isParticipantSearchError, refetch: refetchParticipantSearch } = useUsersQuery(
        { status: 'ACTIVE', keyword: participantKeyword },
        { enabled: hasParticipantKeyword },
    );
    const initialUserOptions = useMemo(() => initialValues?.userOptions ?? [], [initialValues]);
    const loadedUserLabelsRef = useRef<Map<string, string>>(
        new Map(initialUserOptions.map<[string, string]>((option) => [option.value, option.label])),
    );
    const loadedUserAvatarsRef = useRef<Map<string, string>>(
        new Map(initialUserOptions.flatMap<[string, string]>((option) => (
            option.avatarUrl ? [[option.value, option.avatarUrl]] : []
        ))),
    );
    const previousSpaceIdRef = useRef(initialValues?.spaceId ?? '');
    const primaryBusinessInitializedRef = useRef(false);
    const previousPrimaryBusinessIdRef = useRef<string | undefined>(undefined);
    const [form] = Form.useForm();
    const [isSubmitting, setIsSubmitting] = useState(false);
    const submissionPhase = useRef<'idle' | 'validating' | 'submitting'>('idle');
    const startSubmission = () => {
        if (submissionPhase.current !== 'idle') return;
        submissionPhase.current = 'validating';
        setIsSubmitting(true);
        onSubmittingChange?.(true);
    };
    const finishSubmission = () => {
        submissionPhase.current = 'idle';
        setIsSubmitting(false);
        onSubmittingChange?.(false);
    };
    const captureSubmission: React.FormEventHandler<HTMLFormElement> = (event) => {
        if (submissionPhase.current !== 'idle') {
            event.preventDefault();
            event.stopPropagation();
            return;
        }
        startSubmission();
    };
    const [participantRoles, setParticipantRoles] = useState<Array<{ role: string; required: boolean }>>(
        () => (initialValues?.participantRoles?.length
            ? initialValues.participantRoles
            : INITIAL_REQUIREMENT_CREATE_PARTICIPANT_ROLES).map((item) => ({ ...item })),
    );
    const [attachments, setAttachments] = useState<FileUploadItem[]>([]);
    const attachmentSectionRef = useRef<HTMLDivElement>(null);
    const formScrollRef = useRef<HTMLDivElement>(null);

    const selectedTemplateId = Form.useWatch('templateId', form);
    const [pendingRegionalTemplateId, setPendingRegionalTemplateId] = useState<string>();
    const selectedProjectId = Form.useWatch('project', form);
    const selectedLeadBusinessId = Form.useWatch('leadBusinessId', form) as string | undefined;
    const selectedCollaborationBusinessIds = Form.useWatch('collaborationBusinessIds', form) as string[] | undefined;
    const selectedIterationId = Form.useWatch('iterationId', form) as string | undefined;
    const participantsWatch = Form.useWatch('participants', form);
    const watcherIdsWatch = Form.useWatch('watcherIds', form) as string[] | undefined;
    // 关联需求同理：候选项只来自搜索接口，草稿恢复时没有搜索词就查不到标题
    const [draftRelatedRequirementOptions, setDraftRelatedRequirementOptions] = useState<
        Array<{ value: string; label: string }>
    >([]);
    const relatedRequirementOptionsRef = useRef<Array<{ value: string; label: string }>>([]);
    const [relatedRequirementSearch, setRelatedRequirementSearch] = useState('');
    const [relatedRequirementDropdownOpened, setRelatedRequirementDropdownOpened] = useState(false);
    const debouncedRelatedRequirementSearch = useDebounce(relatedRequirementSearch, { wait: 300 });
    const {
        data: relatedRequirementSearchData,
        isFetching: isRelatedRequirementSearchFetching,
        isError: isRelatedRequirementSearchError,
        refetch: refetchRelatedRequirements,
        isFetchingNextPage: isRelatedRequirementLoadingMore,
        isFetchNextPageError: isRelatedRequirementLoadMoreError,
        hasNextPage: hasMoreRelatedRequirements,
        fetchNextPage: fetchMoreRelatedRequirements,
    } = useSearchRequirementsForRelatedQuery(
        debouncedRelatedRequirementSearch,
        { enabled: relatedRequirementDropdownOpened || debouncedRelatedRequirementSearch.trim().length > 0 },
    );
    const relatedRequirementSearchOptions = useMemo(
        () => mergeRelatedRequirementOptions(
            [
                ...(initialValues?.relatedRequirements ?? []).map(toRelatedRequirementOption),
                ...draftRelatedRequirementOptions,
            ],
            (relatedRequirementSearchData ?? []).map(toRelatedRequirementOption),
        ),
        [draftRelatedRequirementOptions, initialValues?.relatedRequirements, relatedRequirementSearchData],
    );
    relatedRequirementOptionsRef.current = relatedRequirementSearchOptions;

    const templateOptions = templateOptionsData?.list ?? [];

    const {
        data: rolesCatalog = [],
        isLoading: isRolesLoading,
        isError: isRolesError,
    } = useRolesQuery();
    const roleOptions = useMemo(() => buildRoleCatalogOptions(rolesCatalog), [rolesCatalog]);
    const displayedParticipantRoles = useMemo(() => {
        const categoryOrder = ['PMO', 'PM', 'PD', 'DEV', 'QC', 'UI', 'OPS', 'TS', 'ADMIN', 'OTHER'];
        const categoryByRole = new Map(rolesCatalog.map((role) => [role.roleKey, role.category]));
        const rank = (role: string) => {
            const index = categoryOrder.indexOf((categoryByRole.get(role) || role || 'OTHER').toUpperCase());
            return index === -1 ? Number.MAX_SAFE_INTEGER : index;
        };
        const baseOrder = getRequirementParticipantRoles().map(({ role }) => getParticipantRoleIdentity(role));
        return [...participantRoles].sort((a, b) => {
            const categoryDiff = rank(a.role) - rank(b.role);
            if (categoryDiff) return categoryDiff;
            const aOrder = baseOrder.indexOf(getParticipantRoleIdentity(a.role));
            const bOrder = baseOrder.indexOf(getParticipantRoleIdentity(b.role));
            if (aOrder !== -1 || bOrder !== -1) return (aOrder === -1 ? Number.MAX_SAFE_INTEGER : aOrder) - (bOrder === -1 ? Number.MAX_SAFE_INTEGER : bOrder);
            return a.role.localeCompare(b.role);
        });
    }, [participantRoles, rolesCatalog]);
    const addableRoleOptions = useMemo(() => {
        const selectedRoleIdentities = new Set(
            participantRoles.map((participant) => getParticipantRoleIdentity(participant.role)),
        );
        const seenRoleIdentities = new Set<string>();
        return roleOptions.filter((option) => {
            const identity = getParticipantRoleIdentity(option.value);
            if (
                isLegacyPmRoleKey(option.value)
                || selectedRoleIdentities.has(identity)
                || seenRoleIdentities.has(identity)
            ) {
                return false;
            }
            seenRoleIdentities.add(identity);
            return true;
        });
    }, [participantRoles, roleOptions]);
    const { data: spacesData, isLoading: isSpacesLoading } = useSpacesQuery({ page: 1, pageSize: 100 });
    const spaces = spacesData?.list ?? [];

    // 工作台入口（无 spaceId prop / URL 参数）时，由表单字段控制空间
    const showSpaceSelector = spaceId == null && !searchParams.get('spaceId');
    const selectedFormSpaceId = Form.useWatch('spaceId', form) as string | undefined;

    const currentSpaceId = (() => {
        if (showSpaceSelector) return selectedFormSpaceId ?? '';
        const fixedSpaceId = spaceId ?? searchParams.get('spaceId');
        if ((feedbackId || competitorMonitorSource) && fixedSpaceId) return fixedSpaceId;
        const matched = spaces.find((item) => item.id === fixedSpaceId) ?? spaces[0];
        return matched?.id ?? fixedSpaceId ?? '';
    })();
    const initialExpectedGoLive = initialValues?.expectedGoLive
        ? dayjs(typeof initialValues.expectedGoLive === 'number'
            ? initialValues.expectedGoLive * 1000
            : initialValues.expectedGoLive)
        : undefined;
    const formInitialValues = {
        title: initialValues?.title ?? '',
        description: initialValues?.description ?? REQUIREMENT_DESCRIPTION_TEMPLATE,
        spaceId: initialValues?.spaceId,
        priority: initialValues?.priority ?? 'P2',
        requiresTranslation: DEFAULT_TRANSLATION_INVOLVEMENT,
        project: initialValues?.projectId ?? initialProjectId,
        templateId: initialValues?.templateId,
        regionalInfo: initialValues?.regionalInfo,
        infoReviewSites: initialValues?.infoReviewSites,
        initiatingBusinessId: initialValues?.initiatingBusinessId,
        leadBusinessId: initialValues?.leadBusinessId,
        collaborationBusinessIds: initialValues?.collaborationBusinessIds ?? [],
        iterationId: initialValues?.iterationId,
        actualProposer: initialValues?.actualProposer ?? undefined,
        date: initialExpectedGoLive?.isValid() ? initialExpectedGoLive : undefined,
        participants: initialValues?.participants ?? Object.fromEntries(
            INITIAL_REQUIREMENT_CREATE_PARTICIPANT_ROLES.map(({ role }) => [role, []]),
        ),
        watcherIds: initialValues?.watcherIds ?? [],
        relatedRequirementIds: initialValues?.relatedRequirements?.map((item) => item.id) ?? [],
    };

    const draftStorageKey = useMemo(
        () => buildFormDraftKey('requirement-create', feedbackId ? [currentSpaceId, feedbackId] : [currentSpaceId]),
        [currentSpaceId, feedbackId],
    );
    // 复制需求复用的是同一个表单，但它自带预填内容：既不该被草稿覆盖，
    // 也不该把这份预填写进普通「新建需求」的草稿里。
    const draftEnabled = !initialValues;
    const draftBaseline = useMemo(
        () => toRequirementCreateDraftSnapshot(formInitialValues as Record<string, unknown>),
        [formInitialValues],
    );
    const draftTimerRef = useRef<ReturnType<typeof setTimeout>>();
    const draftRestoredKeyRef = useRef<string | null>(null);
    /**
     * 表单初值是否已经落位。落位之前不接受任何「联动清空」——
     * 那些 effect 的语义是「用户改了 A 所以 B 失效」，初始化阶段的字段变化不是用户改的。
     */
    const [formSeeded, setFormSeeded] = useState(false);
    const participantRolesRef = useRef(participantRoles);
    participantRolesRef.current = participantRoles;
    // 草稿里被选中的人：用户列表是分页拉的，光有 ID 恢复出来只会显示一串 userId
    const [draftUserOptions, setDraftUserOptions] = useState<RequirementUserOption[]>([]);
    const memberOptionsRef = useRef<RequirementUserOption[]>([]);

    const pendingDraftRef = useRef<RequirementCreateDraftSnapshot | null>(null);

    const clearDraftTimer = useCallback(() => {
        if (draftTimerRef.current) clearTimeout(draftTimerRef.current);
        draftTimerRef.current = undefined;
    }, []);

    /** 立刻把最后一次输入落盘。关抽屉时必须走这条路，等防抖到点就来不及了。 */
    const flushDraft = useCallback(() => {
        clearDraftTimer();
        const pending = pendingDraftRef.current;
        pendingDraftRef.current = null;
        if (!pending) return;
        saveOrClearFormDraft(
            draftStorageKey,
            hasDraftChanges(pending.values, draftBaseline.values) ? pending : null,
        );
    }, [clearDraftTimer, draftBaseline.values, draftStorageKey]);

    /** 丢弃还没落盘的输入。只有创建成功后才该这么做。 */
    const cancelPendingDraftWrite = useCallback(() => {
        clearDraftTimer();
        pendingDraftRef.current = null;
    }, [clearDraftTimer]);

    /**
     * 附件是 File 对象，进不了 localStorage，只保存表单字段与参与人角色行。
     * 存的是传进来的这份快照而不是 form.getFieldsValue()：关闭抽屉会 resetFields，
     * 延迟到那之后再读表单只会读到一张空表。
     */
    const persistDraft = useCallback((values: Record<string, unknown>) => {
        // 初值还没落位就写草稿，会把默认值当成用户输入存进去，
        // 把真正要恢复的那份草稿覆盖掉。
        if (!formSeeded || !draftEnabled || !currentSpaceId) return;
        pendingDraftRef.current = toRequirementCreateDraftSnapshot(
            values,
            participantRolesRef.current,
            memberOptionsRef.current,
            relatedRequirementOptionsRef.current,
        );
        clearDraftTimer();
        draftTimerRef.current = setTimeout(flushDraft, REQUIREMENT_CREATE_DRAFT_DEBOUNCE_MS);
    }, [clearDraftTimer, currentSpaceId, draftEnabled, flushDraft, formSeeded]);

    // 卸载（关掉抽屉）时补一次写入，否则「输入完立刻关」这一下永远存不进去
    useEffect(() => flushDraft, [flushDraft]);

    // 参与人角色行是表单外的 state，增删角色同样要落进草稿
    useEffect(() => {
        if (!formSeeded || !draftEnabled || !currentSpaceId) return;
        persistDraft(form.getFieldsValue() as Record<string, unknown>);
    }, [currentSpaceId, draftEnabled, form, formSeeded, participantRoles, persistDraft]);

    const {
        data: businessTreeData,
        isLoading: isBusinessLinesLoading,
        isError: isBusinessLinesError,
        error: businessLinesError,
        refetch: refetchBusinessLines,
    } = useBusinessTreeQuery(
        currentSpaceId,
        { enabled: Boolean(currentSpaceId) },
    );
    const businessTree = useMemo(
        () => (businessTreeData?.list ?? []).filter((space) => (!feedbackId && !competitorMonitorSource) || space.id === currentSpaceId),
        [businessTreeData?.list, Boolean(feedbackId || competitorMonitorSource), currentSpaceId],
    );
    const businessLines = useMemo(
        () => flattenBusinessTree(businessTree),
        [businessTree],
    );
    const businessLineOptions = useMemo(
        () => getSelectableBusinessTreeCascaderOptions(businessTree),
        [businessTree],
    );
    // 初值落位前 Form.useWatch 还是空的，用复制/草稿里的主导业务线预解析归属空间，避免项目列表先按入口空间加载。
    const pendingLeadBusinessId = selectedLeadBusinessId
        || (!formSeeded ? formInitialValues.leadBusinessId : undefined);
    const selectedPrimaryBusinessLine = useMemo(
        () => resolveBusinessLineOptionSelection(businessLineOptions, pendingLeadBusinessId),
        [businessLineOptions, pendingLeadBusinessId],
    );
    const leadBusinessSpaceId = useMemo(
        () => resolveLeadBusinessSpaceId({
            optionSpaceId: selectedPrimaryBusinessLine?.spaceId,
            businessSpaceId: findBusinessSpaceIdInTree(
                businessTreeData?.list ?? [],
                pendingLeadBusinessId,
            ),
        }),
        [businessTreeData?.list, pendingLeadBusinessId, selectedPrimaryBusinessLine?.spaceId],
    );
    const targetSpaceId = resolveRequirementCreateSpaceId({
        leadBusinessSpaceId,
        fallbackSpaceId: currentSpaceId,
    }) ?? '';
    const { data: projectsData, isLoading: isProjectsLoading, isError: isProjectsError, refetch: refetchProjects } = useProjectsQuery(
        targetSpaceId || undefined,
        { enabled: Boolean(targetSpaceId) },
    );
    const selectableBusinessLineCount = useMemo(
        () => countSelectableBusinessTreeOptions(businessLineOptions),
        [businessLineOptions],
    );
    const isTemplateOptionsEmpty = !isTemplateOptionsLoading && !isTemplateOptionsError && templateOptions.length === 0;
    const isTemplateSelectionBlocked = isTemplateOptionsLoading || isTemplateOptionsError || isTemplateOptionsEmpty;
    const isBusinessLineEmpty = !isBusinessLinesLoading && !isBusinessLinesError && selectableBusinessLineCount === 0;
    const isBusinessLineSelectionBlocked = isSpacesLoading || isBusinessLinesLoading || isBusinessLinesError || isBusinessLineEmpty;
    const projectOptions = useMemo(
        () => (projectsData?.list ?? []).filter(canAssignRequirementToProject).map((project) => ({
            value: project.id,
            label: project.name,
        })),
        [projectsData?.list],
    );
    const selectedTemplate = useMemo(
        () => templateOptions.find((template) => template.id === selectedTemplateId),
        [selectedTemplateId, templateOptions],
    );
    const regional = isRegionalTemplateKey(selectedTemplate?.templateKey);
    useEffect(() => {
        if (!initialValues?.regionalInfo || !selectedTemplateId || selectedTemplate
            || selectedTemplateId !== initialValues.templateId) return;

        const publishedRegionalTemplate = templateOptions.find((template) => isRegionalTemplateKey(template.templateKey));
        if (publishedRegionalTemplate) form.setFieldValue('templateId', publishedRegionalTemplate.id);
    }, [form, initialValues, selectedTemplate, selectedTemplateId, templateOptions]);
    const requirementParticipantRoleDefaults = useMemo(
        () => getRequirementParticipantRoles(isRegularRequirementTemplate(selectedTemplate?.id, templateOptionsData?.regularTemplateId)),
        [selectedTemplate?.id, templateOptionsData?.regularTemplateId],
    );
    const spaceOptions = useMemo(
        () => spaces.map((s) => ({ value: s.id, label: s.name })),
        [spaces],
    );
    const isProjectSelectionBlocked = isSpacesLoading || !targetSpaceId || isProjectsLoading;
    const selectedPrimaryBusinessId = selectedPrimaryBusinessLine?.id;
    const selectedIterationMode = selectedPrimaryBusinessLine?.iterationType ?? undefined;
    const selectedIterationType = selectedIterationMode === 'week' || selectedIterationMode === 'biweek'
        ? selectedIterationMode as IterationType
        : undefined;
    const shouldSelectIteration = Boolean(selectedIterationType);
    const {
        data: iterationsData,
        isLoading: isIterationsLoading,
        isError: isIterationsError,
        refetch: refetchIterations,
    } = useIterationsQuery(
        shouldSelectIteration ? { iterationType: selectedIterationType } : undefined,
        { enabled: shouldSelectIteration },
    );
    const iterationOptions = useMemo(
        () => (iterationsData?.list ?? [])
            .slice()
            .sort((a, b) => String(a.startDate).localeCompare(String(b.startDate)))
            .map((iteration) => ({
                value: iteration.id ?? `${iteration.iterationType}-${iteration.year}-${iteration.sequence}`,
                label: formatIterationOptionLabel(iteration),
                startDate: iteration.startDate,
                endDate: iteration.endDate,
            })),
        [iterationsData?.list],
    );

    useEffect(() => {
        setParticipantRoles((roles) => syncParticipantRoleRequirements(roles, requirementParticipantRoleDefaults));
        if (!requirementParticipantRoleDefaults.some(role => role.role === 'PMO' && role.required)) {
            form.setFields([{ name: ['participants', 'PMO'], errors: [] }]);
        }
    }, [form, requirementParticipantRoleDefaults]);

    // 工作台入口：空间列表加载后自动选中第一个（仅首次，不覆盖用户手动选择）
    useEffect(() => {
        if (!showSpaceSelector || selectedFormSpaceId || spaces.length === 0) return;
        form.setFieldValue('spaceId', spaces[0].id);
    }, [form, showSpaceSelector, selectedFormSpaceId, spaces]);

    // 归属空间（主导业务线空间优先）变化时，清空不属于该空间的项目
    useEffect(() => {
        if (!formSeeded || isProjectsLoading) return;
        const selectedProjectId = form.getFieldValue('project');
        if (!selectedProjectId) return;
        const existsInTargetSpace = projectOptions.some((item) => item.value === selectedProjectId);
        if (!existsInTargetSpace) {
            form.setFieldValue('project', undefined);
        }
    }, [targetSpaceId, form, formSeeded, isProjectsLoading, projectOptions]);

    // 空间切换时，同步清空业务线（业务线为空间级数据，旧选项在新空间下无效）
    useEffect(() => {
        if (!formSeeded || !showSpaceSelector) return;
        if (!currentSpaceId || previousSpaceIdRef.current === currentSpaceId) return;
        previousSpaceIdRef.current = currentSpaceId;
        form.setFieldsValue({
            initiatingBusinessId: undefined,
            leadBusinessId: undefined,
            collaborationBusinessIds: undefined,
            iterationId: undefined,
        });
    }, [currentSpaceId, form, formSeeded, showSpaceSelector]);

    /**
     * 用户改了主导业务线，原来的迭代就不再适用。
     *
     * 初值落位之前**完全不参与** —— 早一步记下「业务线是空的」，
     * seed 把复制/草稿的业务线写进来时就会被判成「用户改了业务线」，
     * 把同一批带过来的迭代顺手清掉（复制需求「有时候迭代没带过来」就是这么来的）。
     * 基线也不读 useWatch：它比 seed 慢一拍，读到的还是空值。
     */
    useEffect(() => {
        if (isBusinessLinesLoading || !formSeeded) return;
        if (!primaryBusinessInitializedRef.current) {
            primaryBusinessInitializedRef.current = true;
            previousPrimaryBusinessIdRef.current = resolveBusinessLineSelection(
                businessLines,
                form.getFieldValue('leadBusinessId') as string | undefined,
            )?.id;
            return;
        }
        if (previousPrimaryBusinessIdRef.current === selectedPrimaryBusinessId) return;
        previousPrimaryBusinessIdRef.current = selectedPrimaryBusinessId;
        form.setFieldValue('iterationId', undefined);
    }, [businessLines, form, formSeeded, isBusinessLinesLoading, selectedPrimaryBusinessId]);

    useEffect(() => {
        if (!selectedIterationId || isIterationsLoading) return;
        // 迭代候选还没拉回来（业务线未解析出迭代类型、请求未完成）时，
        // iterationOptions 必然是空的，据此判定「该迭代不存在」会误清草稿恢复的值。
        if (!shouldSelectIteration || !iterationsData) return;
        const exists = iterationOptions.some((item) => item.value === selectedIterationId);
        if (!exists) {
            form.setFieldValue('iterationId', undefined);
        }
    }, [form, isIterationsLoading, iterationOptions, iterationsData, selectedIterationId, shouldSelectIteration]);

    const ssoUser = useCurrentUserStore((s) => s.user);
    const currentUser = useMemo(
        () => pagedUsersData?.list?.find((u) => u.id === ssoUser?.userId),
        [pagedUsersData, ssoUser],
    );
    const creatorId = currentUser?.id ?? ssoUser?.userId ?? '';
    const creatorName = currentUser?.username ?? ssoUser?.username ?? '';

    /**
     * 是否存在可恢复的草稿。草稿是用户上次表单的完整快照，
     * 有它就轮不到默认值那一档 —— 连「最近使用」的请求都不用发。
     */
    const hasRestorableDraft = useMemo(() => {
        if (!draftEnabled || !currentSpaceId) return false;
        const stored = readFormDraft<unknown>(draftStorageKey);
        return isRequirementCreateDraftSnapshot(stored)
            && isRequirementCreateDraftRestorable(stored.values, draftBaseline.values);
    }, [currentSpaceId, draftBaseline.values, draftEnabled, draftStorageKey]);

    // 复制需求自带整份预填，同样不需要默认值来源
    const needsDefaultValueSources = !initialValues && !hasRestorableDraft;

    const {
        data: recentLeadBusiness,
        isFetching: isRecentLeadBusinessFetching,
    } = useRecentRequirementSelectionQuery(currentSpaceId, { enabled: needsDefaultValueSources });

    /**
     * 复制需求提供的字段。只列 initialValues 真正给了的，没给的继续往草稿 / 默认值找 ——
     * 直接把整份 formInitialValues 当复制源的话，来源需求没有模板时会连默认模板都填不上。
     */
    const copySeedValues = useMemo(() => {
        if (!initialValues) return undefined;
        const picked: Record<string, unknown> = {};
        const put = (field: string, value: unknown) => {
            if (value !== undefined) picked[field] = value;
        };
        put('title', initialValues.title);
        put('description', initialValues.description);
        put('spaceId', initialValues.spaceId);
        put('priority', initialValues.priority);
        put('project', initialValues.projectId);
        put('templateId', initialValues.templateId);
        put('regionalInfo', initialValues.regionalInfo);
        put('infoReviewSites', initialValues.infoReviewSites);
        put('initiatingBusinessId', initialValues.initiatingBusinessId);
        put('leadBusinessId', initialValues.leadBusinessId);
        put('collaborationBusinessIds', initialValues.collaborationBusinessIds);
        put('iterationId', initialValues.iterationId);
        put('actualProposer', initialValues.actualProposer ?? undefined);
        put('participants', initialValues.participants);
        put('watcherIds', initialValues.watcherIds);
        put('date', initialExpectedGoLive?.isValid() ? initialExpectedGoLive : undefined);
        if (initialValues.relatedRequirements) {
            picked.relatedRequirementIds = initialValues.relatedRequirements.map((item) => item.id);
        }
        return picked;
    }, [initialExpectedGoLive, initialValues]);

    /**
     * 初值三来源里的「默认值」一档：静态默认 + 空间/模板首项 + 最近使用 + 当前用户。
     * 只有当复制和草稿都没提供某个字段时才用得上。
     */
    const seedDefaults = useMemo(() => {
        const recentProjectId = recentLeadBusiness?.projectId?.trim();
        const recentBusinessId = recentLeadBusiness?.leadBusinessId?.trim();
        const fallbackProjectId = initialProjectId
            || (recentProjectId && projectOptions.some((option) => option.value === recentProjectId)
                ? recentProjectId
                : undefined);
        const fallbackBusinessId = recentBusinessId
            && resolveBusinessLineSelection(businessLines, recentBusinessId)
            ? recentBusinessId
            : undefined;
        return {
            ...formInitialValues,
            spaceId: currentSpaceId || formInitialValues.spaceId,
            project: formInitialValues.project ?? fallbackProjectId,
            templateId: formInitialValues.templateId ?? (templateOptions.find(template => template.id === templateOptionsData?.regularTemplateId) ?? templateOptions.find(template => template.isDefault) ?? templateOptions[0])?.id,
            leadBusinessId: formInitialValues.leadBusinessId ?? fallbackBusinessId,
            participants: creatorId
                ? { ...formInitialValues.participants, PD: [creatorId] }
                : formInitialValues.participants,
        };
    }, [
        businessLines,
        creatorId,
        currentSpaceId,
        formInitialValues,
        initialProjectId,
        projectOptions,
        recentLeadBusiness?.leadBusinessId,
        recentLeadBusiness?.projectId,
        templateOptions,
        templateOptionsData?.regularTemplateId,
    ]);

    /**
     * 三个来源是否都定型了。定型前不写表单 —— 否则又回到「谁先到谁生效」。
     * 最近使用那条用 isFetching 判断而不是等成功：接口报错时它也会结束，
     * 只等成功会让表单永远填不上默认值。
     */
    const allInitialValueSourcesSettled = Boolean(currentSpaceId)
        && !isSpacesLoading
        && !isTemplateOptionsLoading
        && !isBusinessLinesLoading
        && !isProjectsLoading
        && (!needsDefaultValueSources || !isRecentLeadBusinessFetching);

    /**
     * 兜底：任何一个来源迟迟不返回，也不能一直让表单空着。
     * 超时后用当前已有的来源落初值，缺的那部分就当没提供。
     */
    const [seedDeadlineReached, setSeedDeadlineReached] = useState(false);
    useEffect(() => {
        if (allInitialValueSourcesSettled) return undefined;
        const timer = window.setTimeout(() => setSeedDeadlineReached(true), REQUIREMENT_CREATE_SEED_TIMEOUT_MS);
        return () => window.clearTimeout(timer);
    }, [allInitialValueSourcesSettled]);

    const initialValueSourcesReady = Boolean(currentSpaceId)
        && (allInitialValueSourcesSettled || seedDeadlineReached);

    /**
     * 一次性把表单初值定下来：复制 > 草稿 > 默认值。
     *
     * 三个来源的数据都是异步到的，以前各自用一个 effect 抢着写，谁先到谁生效，
     * 于是「最近使用的业务线」能顶掉复制值、默认 PD 能让草稿被当成「用户已在填」
     * 而整份不恢复。这里改成等来源齐了、解析一次、写一次。
     *
     * seeded 用 state 不用 ref：StrictMode 会挂载两次，中间那次卸载会清空表单，
     * 用 ref 记「已写过」会导致第二次挂载后表单空白。
     */
    useEffect(() => {
        if (formSeeded || !initialValueSourcesReady) return;

        const stored = draftEnabled ? readFormDraft<unknown>(draftStorageKey) : null;
        // 与 hasRestorableDraft 必须同一判据：只改一处会出现「不请求默认值又不用草稿」
        const draftSnapshot = isRequirementCreateDraftSnapshot(stored)
            && isRequirementCreateDraftRestorable(stored.values, draftBaseline.values)
            ? fromRequirementCreateDraftSnapshot(stored)
            : null;

        const { values } = resolveRequirementCreateInitialValues({
            copy: copySeedValues,
            draft: draftSnapshot?.values,
            defaults: seedDefaults,
        });

        if (draftSnapshot) {
            if (draftSnapshot.userOptions?.length) setDraftUserOptions(draftSnapshot.userOptions);
            if (draftSnapshot.relatedRequirementOptions?.length) {
                setDraftRelatedRequirementOptions(draftSnapshot.relatedRequirementOptions);
            }
            if (draftSnapshot.participantRoles?.length) setParticipantRoles(draftSnapshot.participantRoles);
        }
        form.setFieldsValue(values);
        setFormSeeded(true);

        if (draftSnapshot && draftRestoredKeyRef.current !== draftStorageKey) {
            draftRestoredKeyRef.current = draftStorageKey;
            showNotification({ type: 'information', message: '已恢复上次未提交的内容' });
        }
    }, [
        draftBaseline.values,
        draftEnabled,
        copySeedValues,
        draftStorageKey,
        form,
        formSeeded,
        initialValueSourcesReady,
        initialValues,
        seedDefaults,
    ]);


    useEffect(() => {
        if (attachments.length === 0) return;

        const frame = window.requestAnimationFrame(() => {
            const scrollContainer = formScrollRef.current;
            const attachmentSection = attachmentSectionRef.current;
            if (!scrollContainer || !attachmentSection) return;

            const containerRect = scrollContainer.getBoundingClientRect();
            const attachmentRect = attachmentSection.getBoundingClientRect();
            const visibleTop = containerRect.top;
            const visibleBottom = containerRect.bottom;
            if (attachmentRect.top < visibleTop) {
                scrollContainer.scrollTop -= visibleTop - attachmentRect.top;
            } else if (attachmentRect.bottom > visibleBottom) {
                scrollContainer.scrollTop += attachmentRect.bottom - visibleBottom;
            }
        });
        return () => window.cancelAnimationFrame(frame);
    }, [attachments.length]);


    useEffect(() => {
        if (creatorId && creatorName) {
            loadedUserLabelsRef.current.set(creatorId, creatorName);
            const creatorAvatarUrl = currentUser?.avatarUrl ?? ssoUser?.avatarUrl;
            if (creatorAvatarUrl) {
                loadedUserAvatarsRef.current.set(creatorId, creatorAvatarUrl);
            }
        }
    }, [creatorId, creatorName, currentUser?.avatarUrl, form, ssoUser?.avatarUrl]);

    const { orderOptions: orderUserPickerList } = useUserPickerOrder();
    const baseUserOptions = useMemo(() => {
        const list = hasParticipantKeyword ? participantSearchedUsersData?.list : pagedUsersData?.list;
        const fromApi =
            list?.map((u) => ({
                value: u.id,
                label: u.username || u.userKey || u.id,
                avatarUrl: u.avatarUrl || undefined,
            })) ?? [];
        const byValue = new Map<string, RequirementUserOption>(
            fromApi.map((option) => [option.value, option]),
        );

        initialUserOptions.forEach((option) => {
            if (!byValue.has(option.value)) byValue.set(option.value, option);
        });

        draftUserOptions.forEach((option) => {
            if (!byValue.has(option.value)) byValue.set(option.value, option);
        });

        // PD 默认值会在用户分页接口返回前写入表单。Gate UI MultiSelect 要求
        // 每个 value 在 data 中都能命中，否则渲染选中标签时会读取 undefined.label。
        // 因此先用当前登录用户补齐选项，接口返回后再自然替换为完整用户信息。
        if (creatorId && !byValue.has(creatorId)) {
            byValue.set(creatorId, {
                value: creatorId,
                label: creatorName || creatorId,
                avatarUrl: currentUser?.avatarUrl || ssoUser?.avatarUrl || undefined,
            });
        }

        // 统一选人规则：屏蔽接口巡检账号，并把最近选过的人补进候选
        const options = orderUserPickerList([...byValue.values()], { searching: hasParticipantKeyword });
        options.forEach(({ value, label, avatarUrl }) => {
            loadedUserLabelsRef.current.set(value, label);
            if (avatarUrl) loadedUserAvatarsRef.current.set(value, avatarUrl);
        });
        return options;
    }, [
        creatorId,
        creatorName,
        currentUser?.avatarUrl,
        draftUserOptions,
        hasParticipantKeyword,
        initialUserOptions,
        orderUserPickerList,
        pagedUsersData,
        participantSearchedUsersData,
        ssoUser?.avatarUrl,
    ]);

    const participantSelectLoading = hasParticipantKeyword ? isParticipantSearchFetching : isPagedUsersLoading;
    const memberOptions = useMemo<RequirementUserOption[]>(() => {
        const byValue = new Map(baseUserOptions.map((option) => [option.value, option]));
        const selectedIds = new Set<string>();
        if (participantsWatch && typeof participantsWatch === 'object') {
            Object.values(participantsWatch).forEach((userIds) => {
                if (!Array.isArray(userIds)) return;
                userIds.forEach((userId) => {
                    if (typeof userId === 'string' && userId) selectedIds.add(userId);
                });
            });
        }
        (watcherIdsWatch ?? []).forEach((userId) => {
            if (userId) selectedIds.add(userId);
        });
        for (const userId of selectedIds) {
            if (!userId || byValue.has(userId)) continue;
            byValue.set(userId, {
                value: userId,
                label: loadedUserLabelsRef.current.get(userId) ?? userId,
                avatarUrl: loadedUserAvatarsRef.current.get(userId),
            });
        }
        return [...byValue.values()];
    }, [baseUserOptions, participantsWatch, watcherIdsWatch]);
    // 写草稿时要连人名一起存，这里保留最新一份可查的展示信息
    memberOptionsRef.current = memberOptions;
    const selectedBusinessLineLabels = useMemo(
        () => resolveBusinessLineOptionLabels(businessLineOptions, [
            ...(selectedLeadBusinessId ? [selectedLeadBusinessId] : []),
            ...(selectedCollaborationBusinessIds ?? []),
        ]),
        [businessLineOptions, selectedLeadBusinessId, selectedCollaborationBusinessIds],
    );

    const buildRequirementDetailPath = (createdRequirement: Requirement) => {
        const detailSearchParams = new URLSearchParams(searchParams);
        detailSearchParams.delete('cardId');
        // 创建后跳转优先用服务端回写的归属空间（已按主导业务线落库）。
        const detailSpaceId = createdRequirement.spaceId ?? spaceId ?? detailSearchParams.get('spaceId') ?? currentSpaceId;
        if (detailSpaceId) {
            detailSearchParams.set('spaceId', detailSpaceId);
        }
        detailSearchParams.set('requirementId', createdRequirement.id);
        return `/project-space/requirements-v2?${detailSearchParams.toString()}`;
    };

    const rejectUnavailableTemplate = () => {
        form.setFields([{ name: 'templateId', value: undefined, errors: ['请选择需求类型'] }]);
        showNotification({ type: 'error', message: '原需求类型已不可用，请重新选择' });
    };

    const onFinish = async (values: any) => {
        if (submissionPhase.current === 'submitting') return;
        startSubmission();
        submissionPhase.current = 'submitting';
        try {
            if (isTemplateOptionsError) {
                showNotification({ type: 'error', message: '需求模板加载失败，请稍后重试' });
                return;
            }
            if (templateOptions.length === 0) {
                showNotification({ type: 'error', message: '暂无可用模板，无法创建需求' });
                return;
            }
            if (!templateOptions.some((template) => template.id === values.templateId)) {
                rejectUnavailableTemplate();
                return;
            }
            const isRegional = isRegionalTemplateKey(templateOptions.find(template => template.id === values.templateId)?.templateKey);
            if (isRegional && isRequirementDescriptionTemplate(values.description ?? '')) {
                form.setFields([{ name: 'description', errors: ['请填写需求描述'] }]);
                return;
            }
            if (isBusinessLinesError && (!isRegional || values.leadBusinessId)) {
                showNotification({ type: 'error', message: '业务线加载失败，请稍后重试' });
                return;
            }
            if (!isRegional && selectableBusinessLineCount === 0) {
                showNotification({ type: 'error', message: '暂无可用业务线，无法创建需求' });
                return;
            }
            if (!creatorId) {
                showNotification({ type: 'error', message: '无法获取当前登录用户，请刷新页面或重新登录后再试' });
                return;
            }
            if (!isRegional && !values.leadBusinessId) {
                showNotification({ type: 'error', message: '请选择主导业务线' });
                return;
            }
            const leadBusinessSelection = resolveBusinessLineOptionSelection(businessLineOptions, values.leadBusinessId);
            if (!leadBusinessSelection && values.leadBusinessId) {
                const message = feedbackId ? '请选择当前空间内的有效业务线' : '原选择的业务线已停用或不可用，请重新选择';
                form.setFields([{ name: 'leadBusinessId', value: undefined, errors: [message] }]);
                showNotification({ type: 'warning', message });
                return;
            }
            if (templateOptionsData?.regularTemplateId === undefined) {
                showNotification({ type: 'warning', message: '需求类型配置尚未加载，请稍后重试' });
                return;
            }
            const missingRequiredRole = findMissingRequiredRequirementParticipantRole(values.participants ?? {}, isRegularRequirementTemplate(selectedTemplate?.id, templateOptionsData?.regularTemplateId));
            if (!isRegional && missingRequiredRole) {
                const message = missingRequiredRole === 'PMO' ? '请选择PMO参与人' : `请选择 ${getRequirementParticipantRoleLabel(missingRequiredRole)} 参与人`;
                form.setFields([{ name: ['participants', missingRequiredRole], errors: [message] }]);
                showNotification({ type: 'warning', message });
                return;
            }
            // 归属空间跟随主导业务线所属空间（含二级业务线 tree.spaceId），回退当前入口空间。
            const requirementSpaceId = resolveRequirementCreateSpaceId({
                leadBusinessSpaceId: resolveLeadBusinessSpaceId({
                    optionSpaceId: leadBusinessSelection?.spaceId,
                    businessSpaceId: findBusinessSpaceIdInTree(
                        businessTree,
                        values.leadBusinessId,
                    ),
                }),
                fallbackSpaceId: currentSpaceId,
            });
            if (!isRegional && !values.project) {
                const message = '请选择所属项目';
                form.setFields([{ name: 'project', errors: [message] }]);
                showNotification({ type: 'warning', message });
                return;
            }
            // 项目列表已按主导业务线空间加载；若仍挂着入口空间的旧项目，提交前拦住。
            if (values.project && !projectOptions.some((item) => item.value === values.project)) {
                const message = '所属项目已不可关联或不属于主导业务线所在空间，请重新选择项目';
                form.setFields([{ name: 'project', value: undefined, errors: [message] }]);
                showNotification({ type: 'warning', message });
                return;
            }
            // 组装 members：按角色分组提交用户 ID（包括空角色）。
            const members: Array<{ roleKey?: string; memberType?: 'WATCHER'; users: string[] }> = participantRoles.map(({ role }) => ({
                roleKey: role,
                users: (values.participants && values.participants[role]) || [],
            }));

            const watcherIds = [...new Set((values.watcherIds as string[] | undefined)?.filter(Boolean) ?? [])];
            if (watcherIds.length > 0) members.push({ memberType: 'WATCHER', users: watcherIds });

            const businessIds = normalizeBusinessLineSelectionIds(
                businessLineOptions,
                values.collaborationBusinessIds as string[] | undefined,
            );
            if (businessIds.includes(values.leadBusinessId)) {
                const message = '协作业务线不能包含主导业务线，请移除后重试';
                form.setFields([{ name: 'collaborationBusinessIds', errors: [message] }]);
                showNotification({ type: 'warning', message });
                return;
            }
            const reqBody = {
                title: values.title,
                description: values.description,
                projectId: values.project || '',
                spaceId: requirementSpaceId,
                ...(isRegional ? { regionalInfo: values.regionalInfo ?? {}, infoReviewSites: values.infoReviewSites ?? [] } : {}),
                businessIds,
                businessId: values.initiatingBusinessId,
                leadBusinessId: values.leadBusinessId,
                iterationId: values.iterationId || undefined,
                templateId: values.templateId,
                priority: values.priority as Priority,
                creatorId,
                actualProposer: values.actualProposer?.trim() || null,
                expectedGoLive: values.date ? dayjs(values.date).format('YYYY-MM-DD') : null,
                requiresTranslation: values.requiresTranslation === 'true',
                members,
                relatedRequirementIds: (values.relatedRequirementIds as string[] | undefined)?.filter(Boolean) || undefined,
                ...(feedbackId ? { feedbackId } : {}),
                ...(competitorMonitorSource ? { competitorMonitorSource } : {}),
            };

            const createdRequirement = await createReq.mutateAsync(reqBody);
            const files = attachments.map((item) => item.file);
            let attachmentsUploaded = true;
            let uploadedAttachmentCount = 0;
            if (files.length > 0) {
                try {
                    for (const file of files) {
                        const uploaded = await uploadProjectMaterial(file, {
                            projectId: createdRequirement.projectId || values.project,
                            category: REQUIREMENT_ATTACHMENT_UPLOAD_CATEGORY,
                            entityType: REQUIREMENT_ATTACHMENT_ENTITY_TYPE,
                            entityId: createdRequirement.id,
                        });
                        await createAttachment({
                            entityType: REQUIREMENT_ATTACHMENT_ENTITY_TYPE,
                            entityId: createdRequirement.id,
                            fileUrl: uploaded.url,
                        });
                        uploadedAttachmentCount += 1;
                    }
                } catch (error: unknown) {
                    attachmentsUploaded = false;
                    notifyError(error, uploadedAttachmentCount > 0 ? `已上传 ${uploadedAttachmentCount} 个，后续附件上传失败` : '需求已创建，但附件上传失败');
                }
            }
            const attachmentMessage = files.length > 0 && attachmentsUploaded
                ? `，已上传 ${uploadedAttachmentCount} 个附件`
                : '';
            showNotification({
                type: 'success',
                message: `需求创建成功，已绑定业务线：${selectedBusinessLineLabels.join('、') || '未命名业务线'}${attachmentMessage}`,
            });
            cancelPendingDraftWrite();
            if (draftEnabled) clearFormDraft(draftStorageKey);
            if (onCreated) {
                form.resetFields();
                setAttachments([]);
                onCreated(createdRequirement);
            }
            if (navigateAfterCreated) {
                navigate(buildRequirementDetailPath(createdRequirement));
            }
        } catch (error: unknown) {
            const fields = feedbackId && error && typeof error === 'object' && 'fieldErrors' in error
                ? (error as { fieldErrors?: Record<string, string> }).fieldErrors : undefined;
            if (fields?.leadBusinessId || fields?.businessIds) {
                if (fields.leadBusinessId) form.setFields([{ name: 'leadBusinessId', errors: [fields.leadBusinessId] }]);
                if (fields.businessIds) form.setFields([{ name: 'collaborationBusinessIds', errors: [fields.businessIds] }]);
                notifyError(new Error(fields.leadBusinessId ?? fields.businessIds), '请选择当前空间内的有效业务线');
            } else if (getErrorMessage(error, '').trim() === 'requirement template not found') {
                rejectUnavailableTemplate();
            } else {
                notifyError(error, '需求创建失败，请重试');
            }
        } finally {
            finishSubmission();
        }
    };

    const handleRemoveParticipantRole = (role: string) => {
        const participantRole = participantRoles.find((item) => item.role === role);
        if (participantRole && !isRequirementParticipantRoleRemovable(participantRole)) return;
        setParticipantRoles((roles) => roles.filter((item) => item.role !== role));
        form.setFieldValue(['participants', role], undefined);
    };

    const closeForm = () => {
        if (submissionPhase.current !== 'idle') return;
        if (onCancel) {
            onCancel();
            return;
        }
        navigate(-1);
    };

    /** 右上角 × ：只是关掉，草稿留着，下次打开还能接着填。 */
    const handleCancel = closeForm;

    /**
     * 底部「取消」：明确放弃这次填写，草稿一并清掉。
     * 与右上角 × 的区别是有意为之 —— × 是「先收起来」，取消是「不要了」。
     */
    const handleDiscard = () => {
        cancelPendingDraftWrite();
        if (draftEnabled) clearFormDraft(draftStorageKey);
        closeForm();
    };

    const hasFormNotices = (
        (isTemplateOptionsError || isTemplateOptionsEmpty)
        || (!regional && (isBusinessLineEmpty || isBusinessLinesError))
    );


    const formFooter = (
        <footer className={REQUIREMENT_CREATE_FOOTER_CLASS_NAME}>
            <GateButton type="secondary" size="md" h={40} disabled={isSubmitting} onClick={handleDiscard}>
                取消
            </GateButton>
            <GateButton
                type="primary"
                size="md"
                h={40}
                htmlType="submit"
                loading={isSubmitting}
                disabled={isTemplateSelectionBlocked || (!regional && isBusinessLineSelectionBlocked)}
            >
                创建
            </GateButton>
        </footer>
    );

    // 左侧只放标题、描述、附件；内边距与 Figma 节点保持一致。
    const formBody = (
        <div className={REQUIREMENT_CREATE_BODY_CLASS_NAME}>
            <div className="requirement-create-columns flex h-full min-h-0 gap-0">
                <section className={`requirement-create-main ${REQUIREMENT_CREATE_LEFT_CLASS_NAME}`}>
                    <div ref={formScrollRef} className={`${REQUIREMENT_CREATE_LEFT_SCROLL_CLASS_NAME} flex flex-col gap-6 pr-6`}>
                        {hasFormNotices ? (
                            <div className="mb-6 space-y-3">
                                {isTemplateOptionsError ? (
                                    <GateAlert type="error" title="需求模板加载失败">
                                        {templateOptionsError instanceof Error ? templateOptionsError.message : '请稍后重试'}
                                    </GateAlert>
                                ) : null}
                                {isTemplateOptionsEmpty ? (
                                    <GateAlert type="warning" title="暂无可用模板">
                                        当前没有可选的已发布需求模板，暂时无法创建需求。
                                    </GateAlert>
                                ) : null}
                                {isBusinessLineEmpty ? (
                                    <GateAlert type="warning" title="暂无可用业务线">
                                        请先到业务线管理页创建至少一个业务线，再回来发起需求。
                                    </GateAlert>
                                ) : null}
                                {isBusinessLinesError ? (
                                    <GateAlert type="error" title="业务线加载失败">
                                        {businessLinesError instanceof Error ? businessLinesError.message : '请稍后重试'}
                                    </GateAlert>
                                ) : null}
                            </div>
                        ) : null}

                        <FeedbackFormItem
                            name="title"
                            label={<RequiredFieldLabel>需求名称</RequiredFieldLabel>}
                            data-tour="tour-requirement-title-field"
                            className="!mb-0"
                            rules={[{ required: true, message: '请输入需求名称' }, { max: 100, message: '需求名称需在 100 字符以内' }]}
                        >
                            <CountedInput maxLength={100} placeholder="请输入需求名称" />
                        </FeedbackFormItem>

                        <FeedbackFormItem
                            name="description"
                            label={<span><RequiredFieldLabel>需求描述</RequiredFieldLabel><span className="ml-2 text-[12px] font-normal text-[var(--color-text-text-tertiary,var(--app-text-muted))]">此处需讲清“为什么做”和“解决什么”，并给出初步构想；复杂的设计细节在后续“方案设计”部分</span></span>}
                            className="!mb-0"
                            validateTrigger="onSubmit"
                            rules={[{
                                required: true,
                                validator: async (_, value) => {
                                    if (hasRequirementDescriptionContent(value)) return;
                                    throw new Error('请输入需求描述');
                                },
                            }]}
                        >
                            <RichTextEditor projectId={selectedProjectId} minHeight={320} placeholder="请输入需求描述" />
                        </FeedbackFormItem>

                        <div ref={attachmentSectionRef} className="flex items-start gap-3">
                            <FileUpload
                                className="flex min-h-5 flex-col gap-2"
                                compact
                                value={attachments}
                                onChange={setAttachments}
                                accept={REQUIREMENT_ATTACHMENT_ACCEPT}
                                multiple
                                maxCount={REQUIREMENT_ATTACHMENT_MAX_COUNT}
                                disabled={isSubmitting}
                                validateFile={(file, currentFiles) => {
                                    if (!isAllowedRequirementAttachmentFile(file)) {
                                        return `「${file.name}」格式不支持，仅支持${REQUIREMENT_ATTACHMENT_SUPPORTED_DESCRIPTION}`;
                                    }
                                    if (file.size > REQUIREMENT_ATTACHMENT_MAX_SIZE_BYTES) {
                                        return `「${file.name}」超过 ${REQUIREMENT_ATTACHMENT_MAX_SIZE_MIB} MiB，请重新上传`;
                                    }
                                    if (currentFiles.length >= REQUIREMENT_ATTACHMENT_MAX_COUNT) {
                                        return `最多 ${REQUIREMENT_ATTACHMENT_MAX_COUNT} 份附件`;
                                    }
                                    return null;
                                }}
                                onValidationError={(_file, message) => {
                                    showNotification({
                                        type: message.includes('最多') ? 'warning' : 'error',
                                        message,
                                    });
                                }}
                                onFileAccepted={(file) => {
                                    showNotification({ type: 'success', message: `「${file.name}」本地上传成功` });
                                }}
                                renderTrigger={(props) => <RequirementAttachmentUploadButton {...props}
                                    atLimit={attachments.length >= REQUIREMENT_ATTACHMENT_MAX_COUNT} deferred />}
                            />
                        </div>
                    </div>
                </section>

                <Form.Item name="watcherIds" hidden>
                    <input type="hidden" />
                </Form.Item>
                <Form.Item name="date" hidden>
                    <input type="hidden" />
                </Form.Item>
                <Form.Item name="initiatingBusinessId" hidden>
                    <input type="hidden" />
                </Form.Item>
                <CreateRequirementSidebar
                    regional={regional}
                    onChooseTemplate={(nextId, apply) => {
                        if (nextId === selectedTemplateId) return;
                        const nextRegional = templateOptions.some(template => template.id === nextId && isRegionalTemplateKey(template.templateKey));
                        if (regional !== nextRegional) setPendingRegionalTemplateId(nextId);
                        else apply?.(nextId);
                    }}
                    showSpaceSelector={showSpaceSelector}
                    spaceOptions={spaceOptions}
                    isSpacesLoading={isSpacesLoading}
                    businessLines={businessLines}
                    businessLineOptions={businessLineOptions}
                    businessLoading={isSpacesLoading || isBusinessLinesLoading}
                    businessDisabled={isBusinessLineSelectionBlocked}
                    businessError={isBusinessLinesError}
                    onRetryBusiness={() => { void refetchBusinessLines(); }}
                    selectedIterationMode={selectedIterationMode}
                    shouldSelectIteration={shouldSelectIteration}
                    iterationOptions={iterationOptions}
                    isIterationsLoading={isIterationsLoading}
                    isIterationsError={isIterationsError}
                    onRetryIterations={() => { void refetchIterations(); }}
                    projectOptions={projectOptions}
                    isProjectsLoading={isProjectsLoading}
                    isProjectsError={isProjectsError}
                    onRetryProjects={() => { void refetchProjects(); }}
                    isProjectSelectionBlocked={isProjectSelectionBlocked || isProjectsError}
                    participantRoles={displayedParticipantRoles}
                    memberOptions={memberOptions}
                    participantSelectLoading={participantSelectLoading}
                    participantSelectError={hasParticipantKeyword ? isParticipantSearchError : isUsersError}
                    onRetryParticipants={() => { void (hasParticipantKeyword ? refetchParticipantSearch() : refetchUsers()); }}
                    addableRoleOptions={addableRoleOptions}
                    isRolesLoading={isRolesLoading}
                    isRolesError={isRolesError}
                    templateOptions={templateOptions.map((template) => ({ value: template.id, label: template.name }))}
                    isTemplatesLoading={isTemplateOptionsLoading}
                    isTemplatesError={isTemplateOptionsError}
                    onRetryTemplates={() => { void refetchTemplates(); }}
                    onParticipantSearch={setParticipantSearchInput}
                    onAddParticipantRole={(roleKey) => {
                        setParticipantRoles((previous) => [...previous, { role: roleKey, required: false }]);
                        form.setFieldValue(['participants', roleKey], []);
                    }}
                    onRemoveParticipantRole={handleRemoveParticipantRole}
                    relatedRequirementField={(
                        <Form.Item
                            name="relatedRequirementIds"
                            label="关联需求"
                            valuePropName="selectedIds"
                            trigger="onSelectedIdsChange"
                            className="!mb-0 w-full [&_.ant-form-item-row]:!w-full [&_.ant-form-item-control]:!w-full [&_.ant-form-item-control-input]:!w-full [&_.ant-form-item-control-input]:!min-h-[28px] [&_.ant-form-item-control-input-content]:!w-full [&_.ant-form-item-label]:!hidden"
                        >
                            <RelatedRequirementSelect
                                placeholder="搜索并选择关联需求"
                                options={relatedRequirementSearchOptions}
                                loading={(isRelatedRequirementSearchFetching && !isRelatedRequirementLoadingMore) || relatedRequirementSearch.trim() !== debouncedRelatedRequirementSearch.trim()}
                                error={isRelatedRequirementSearchError}
                                onRetry={() => { void refetchRelatedRequirements(); }}
                                loadingMore={isRelatedRequirementLoadingMore}
                                loadMoreError={isRelatedRequirementLoadMoreError}
                                hasMore={hasMoreRelatedRequirements}
                                onLoadMore={fetchMoreRelatedRequirements}
                                onSearch={setRelatedRequirementSearch}
                                onOpenChange={setRelatedRequirementDropdownOpened}
                            />
                        </Form.Item>
                    )}
                />
            </div>
            {formFooter}
            {pendingRegionalTemplateId && <RequirementConfirmDialogV5
                open
                zIndex={1500}
                width={560}
                onOpenChange={() => setPendingRegionalTemplateId(undefined)}
                title="确认切换需求类型？"
                confirmText="确认切换"
                description={regional ? (() => {
                    const filled = filledRegionalFields(form.getFieldValue('infoReviewSites'), form.getFieldValue('regionalInfo'));
                    return filled.length
                        ? `已填写的分站字段（${filled.join('、')}）将被清空，流程将切换为新类型的模板。`
                        : '将移除分站信息字段并切换到新类型的流程。';
                })() : <ul className="m-0 list-disc space-y-2 pl-5">
                    <li>新增所属站点和「分站信息」字段，均可稍后在详情中补充。</li>
                    <li>可跳过的节点由模板配置，可在详情「排期」中设置。</li>
                </ul>}
                onConfirm={() => {
                    form.setFieldsValue({
                        templateId: pendingRegionalTemplateId,
                        ...(regional ? { regionalInfo: undefined, infoReviewSites: undefined } : {}),
                    });
                    persistDraft(form.getFieldsValue(true));
                    setPendingRegionalTemplateId(undefined);
                }}
            />}
        </div>
    );

    const formHeader = (
        <header className={REQUIREMENT_CREATE_HEADER_CLASS_NAME}>
            <h2 id="requirement-create-title" className={REQUIREMENT_CREATE_TITLE_CLASS_NAME}>
                新建需求
            </h2>
            {embedded ? (
                <button
                    type="button"
                    aria-label="关闭新建需求"
                    disabled={isSubmitting}
                    onClick={handleCancel}
                    className="focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 ml-auto flex h-[28px] w-[28px] shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 text-[var(--color-icon-icon-secondary,#85888e)] transition-colors hover:text-[var(--color-text-text-primary,#070808)]"
                >
                    <IconX size={14} stroke={1.5} aria-hidden />
                </button>
            ) : (
                <DrawerClose ariaLabel="关闭新建需求" disabled={isSubmitting} onClick={handleCancel} />
            )}
        </header>
    );

    if (embedded) {
        return (
            <div className="requirement-create-content flex h-full min-h-0 flex-col overflow-hidden bg-[var(--color-bg-primary,var(--app-surface))]">
                <Form
                    form={form}
                    layout="vertical"
                    onFinish={onFinish}
                    onSubmitCapture={captureSubmission}
                    onFinishFailed={(errorInfo) => { finishSubmission(); scrollToFirstFormError(form, errorInfo); }}
                    onValuesChange={(_changed, allValues) => persistDraft(allValues)}
                    initialValues={formInitialValues}
                    requiredMark={false}
                    aria-labelledby={withHeader ? 'requirement-create-title' : undefined}
                    aria-label={withHeader ? undefined : '新建需求'}
                    className={MANAGEMENT_FORM_CLASS_NAME}
                >
                    {withHeader ? formHeader : null}
                    {formBody}
                </Form>
            </div>
        );
    }

    return (
        <div className="requirement-create-content mx-auto flex min-h-0 w-full max-w-[1248px] flex-1 overflow-hidden rounded-[12px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))]">
            <Form
                form={form}
                layout="vertical"
                onFinish={onFinish}
                onSubmitCapture={captureSubmission}
                onFinishFailed={(errorInfo) => { finishSubmission(); scrollToFirstFormError(form, errorInfo); }}
                onValuesChange={(_changed, allValues) => persistDraft(allValues)}
                initialValues={formInitialValues}
                requiredMark={false}
                aria-labelledby="requirement-create-title"
                className={MANAGEMENT_FORM_CLASS_NAME}
            >
                {formHeader}
                {formBody}
            </Form>
        </div>
    );
}
interface RelatedRequirementSelectProps {
    selectedIds?: string[];
    onSelectedIdsChange?: (value: string[]) => void;
    placeholder?: string;
    options: Array<{ value: string; label: string }>;
    loading?: boolean;
    loadingMore?: boolean;
    loadMoreError?: boolean;
    hasMore?: boolean;
    onLoadMore?: () => Promise<unknown>;
    onSearch: (value: string) => void;
    onOpenChange?: (opened: boolean) => void;
    error?: boolean;
    onRetry?: () => void;
}

export function RelatedRequirementSelect({ selectedIds = [], onSelectedIdsChange = () => undefined, placeholder = '搜索并选择关联需求', options, loading, loadingMore, loadMoreError, hasMore, onLoadMore, error, onRetry, onSearch, onOpenChange }: RelatedRequirementSelectProps) {
    const { opened: dropdownOpened, draft, updateDraft: setDraft, open: handleDropdownOpen, commit: handleDropdownClose } = usePropertySelectionDraft({
        value: selectedIds, onSave: onSelectedIdsChange, equal: propertySelectionEqual,
        onOpen: () => onOpenChange?.(true),
        onClose: () => { onOpenChange?.(false); onSearch(''); setSearching(false); },
    });
    const [searching, setSearching] = useState(false);
    const [optionCache, setOptionCache] = useState<Record<string, string>>({});
    useEffect(() => {
        if (!options.length) return;
        setOptionCache((previous) => {
            const next = { ...previous };
            let changed = false;
            for (const option of options) { if (next[option.value] !== option.label) { next[option.value] = option.label; changed = true; } }
            return changed ? next : previous;
        });
    }, [options]);
    const safeSelectedIds = dropdownOpened ? draft : Array.isArray(selectedIds) ? selectedIds : [];
    const selectedOptions = safeSelectedIds.map((id) => ({ value: id, label: optionCache[id] ?? options.find((option) => option.value === id)?.label ?? id }));
    const mergedOptions = mergeRelatedRequirementOptions(selectedOptions, options);
    return (
        <div onKeyDownCapture={(event) => {
            if (!dropdownOpened || event.key !== 'Escape' || event.nativeEvent.isComposing || event.keyCode === 229) return;
            event.preventDefault(); event.stopPropagation(); handleDropdownClose();
            event.currentTarget.querySelector<HTMLElement>('[role="combobox"]')?.focus();
        }}>
        <SearchMultiSelect
            className='w-full'
            classNames={{ dropdown: PROPERTY_SEARCH_CLASS, option: PROPERTY_OPTION_CLASS }}
            {...propertyMenuProps('requirement')}
            dropdownPosition="bottom-end"
            data={error ? [] : mergedOptions}
            value={safeSelectedIds}
            onChange={setDraft}
            placeholder={placeholder}
            defaultArrowType="line"
            noDefaultCheckIcon
            noDefaultIcon
            withSearchBox
            triggerSearchBoxFocus
            searchBoxLoading={loading}
            searchPlaceholder="搜索需求名称或编号"
            nothingFound={<PropertyMenuFeedback loading={loading} error={error} onRetry={onRetry} label={searching ? '无匹配结果' : '暂无可关联需求'} />}
            renderOption={({ option, checked }) => {
                const label = typeof option === 'string' ? option : option.label ?? option.value;
                return <span className="flex w-full min-w-0 items-center gap-2"><CascaderOptionLabel text={label} lines={2}>{label}</CascaderOptionLabel><GateCheckbox checked={Boolean(checked)} readOnly tabIndex={-1} size={16} className="pointer-events-none ml-auto shrink-0" /></span>;
            }}
            dropdownOpened={dropdownOpened}
            onDropdownOpen={handleDropdownOpen}
            onDropdownClose={() => void handleDropdownClose(undefined, false)}
            onSearchChange={value => { setSearching(Boolean(value.trim())); onSearch(value); }}
            filter={(search, option) => isRelatedRequirementSearchOptionVisible(search, option)}
            maxDropdownHeight={RELATED_REQUIREMENT_DROPDOWN_MAX_HEIGHT}
            optionsInnerContent={(
                <SelectInfiniteScroll enabled={dropdownOpened} hasMore={hasMore} loading={loading || loadingMore} onLoadMore={onLoadMore}>
                    {loadingMore ? (
                        <div role="status" aria-label="正在加载更多需求" className="flex justify-center px-3 py-2"><GateLoading size={16} /></div>
                    ) : loadMoreError ? (
                        <button type="button" aria-label="重试加载更多需求" className="w-full border-0 bg-transparent px-3 py-2 text-[12px] text-[var(--color-text-text-secondary)]" onClick={() => { void onLoadMore?.(); }}>加载失败，点击重试</button>
                    ) : null}
                </SelectInfiniteScroll>
            )}
            withinPortal
            zIndex={REQUIREMENT_DROPDOWN_Z_INDEX}
            targetComponent={({ onClick, dropdownOpened: opened }) => (
                <div role="combobox" aria-label="选择关联需求" aria-haspopup="listbox" onKeyDownCapture={(event) => {
                    if (event.target !== event.currentTarget || event.nativeEvent.isComposing) return;
                    if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); event.stopPropagation(); if (opened) handleDropdownClose(); else handleDropdownOpen(); }
                }} aria-expanded={Boolean(opened)} tabIndex={0} className="focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 flex min-h-[24px] w-full min-w-0 cursor-pointer flex-wrap items-center gap-1 overflow-hidden rounded-md property-value-surface property-value-interactive bg-transparent px-2 hover:bg-[var(--color-cmpt-button-soft,#f5f6f7)]" onClick={onClick}>
                    {selectedOptions.length === 0 ? <CreateRelatedRequirementEmptyHint /> : <CreateRelatedRequirementPillList items={selectedOptions} previewDisabled={dropdownOpened} onEdit={() => { if (!dropdownOpened) handleDropdownOpen(); }} onRemove={(value) => { const next = safeSelectedIds.filter(id => id !== value); if (dropdownOpened) setDraft(next); else onSelectedIdsChange(next); }} />}
                </div>
            )}
        />
        </div>
    );
}
function CreateRelatedRequirementEmptyHint() {
    return (
        <span className="flex min-w-0 items-center gap-1 text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-tertiary,#a0a3a7)]">
            <IconPlus size={14} stroke={1.5} aria-hidden />
            添加关联需求
        </span>
    );
}

function CreateRelatedRequirementPillList({ items, onRemove, onEdit, previewDisabled }: {
    items: Array<{ value: string; label: string }>;
    onRemove: (value: string) => void;
    onEdit: () => void;
    previewDisabled?: boolean;
}) {
    return <RequirementMultiValueCell compact preview rows={2} tone="neutral" label="关联需求" previewDisabled={previewDisabled} onValueClick={onEdit}
        values={items.map(item => ({ id: item.value, label: item.label }))}
        renderTag={(item, full) => <span key={item.id} className={`${RELATED_REQUIREMENT_PILL_CLASS} ${PROPERTY_TAG_CLASS} group/related-tag min-w-0 ${full ? 'requirement-multi-tag-full whitespace-normal break-words' : 'requirement-multi-tag !max-w-[176px]'}`}>
            <span className={full ? 'break-words' : 'min-w-0 truncate'}>{item.label}</span>
            {!full && <button type="button" aria-label={`移除 ${item.label}`} className="ml-1 inline-flex size-3 shrink-0 items-center justify-center rounded-sm border-0 bg-transparent p-0 text-[var(--color-text-text-secondary)] opacity-0 transition-opacity group-hover/related-tag:opacity-100 group-focus-within/related-tag:opacity-100 focus-visible:opacity-100" onMouseDown={event => { event.preventDefault(); event.stopPropagation(); }} onClick={event => { event.stopPropagation(); onRemove(item.id); }}><IconX size={12} stroke={1.5} aria-hidden /></button>}
        </span>} />;
}
