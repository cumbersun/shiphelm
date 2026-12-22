import { ConcentricRing as GateLoading } from '@/ui/ConcentricRing';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useDebounce } from 'ahooks';
import { useQueryClient } from '@tanstack/react-query';
import { Form } from 'antd';
import { Button as GateButton, Checkbox as GateCheckbox, Input as GateInput, showNotification } from '@gate/gate-ui';
import { useBugEnumsQuery, useCreateBugMutation } from '@/api/bugApi';
import {
    getSelectableBusinessTreeCascaderOptions,
    resolveBusinessLineOptionSelection,
    useBusinessTreeQuery,
} from '@/api/parentBusinessApi';
import { useRequirementQuery, useUsersQuery } from '@/api/requirementApi';
import { createAttachment } from '@/api/attachmentApi';
import { uploadProjectMaterial } from '@/api/projectMaterialsApi';
import {
    BUG_ATTACHMENT_ACCEPT,
    BUG_ATTACHMENT_FORMAT_HINT,
    BUG_ATTACHMENT_MAX_COUNT,
    validateBugAttachmentFile,
} from './bugAttachmentRules';
import { RichTextEditor } from '@/components/rich-text-editor';
import {
    MANAGEMENT_FORM_CLASS_NAME,
    MANAGEMENT_FORM_COUNTED_INPUT_STYLES,
    MANAGEMENT_FORM_GATE_CONTROL_CLASS_NAMES,
} from '@/components/advanced-entity/managementFormStyles';
import { DrawerClose, FileUpload, type FileUploadItem } from '@/ui';
import { useUserPickerOrder } from '@/ui/useUserPickerOrder';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { BugCreateSidebar, type BugCreateAssigneeOption } from './BugCreateSidebar';
import { extractRequirementDevOptions, pickUniqueDevAssignee, resolveAutoAssigneeOnClientTypeChange } from './bugAssigneeMatch';
import { toEnumOptions } from './bugSidebarShared';
import { toBugCreateDraftSnapshot, type BugCreateDraftOption, type BugCreateDraftSnapshot } from './bugCreateDraft';
import { buildFormDraftKey, clearFormDraft, hasDraftChanges, saveOrClearFormDraft } from '@/utils/formDraft';
import { readFormDraft } from '@/utils/formDraft';
import { isBugCreateDraftSnapshot, toBugDraftOptionRecord } from './bugCreateDraft';
import type { BugReproducible, BugSeverity, CreateBugInput } from '@/types/bug';
import type { RequirementMemberRole } from '@/types/requirementWorkflow';
import { createFeedbackBug, type FeedbackDetail } from '@/api/feedbackApi';
import { readFeedbackBugCreateAttempt, rememberFeedbackBugCreateAttempt, type FeedbackBugCreateAttempt } from '@/views/project-space/feedback/feedbackBugCreateAttempt';
import { feedbackWriteFailureStatus } from '@/views/project-space/feedback/feedbackWriteAttempt';
import './bugCreateDrawer.css';

const DESCRIPTION_TEMPLATE_HTML = [
    '<p>复现版本：</p>',
    '<p>前置条件：</p>',
    '<p>操作步骤：</p>',
    '<p>测试结果：</p>',
    '<p>预期结果：</p>',
].join('');

function isRichTextEmpty(html: string | undefined): boolean {
    if (!html) return true;
    const normalized = html.replace(/\s+/g, '').toLowerCase();
    return normalized === '' || normalized === '<p></p>' || normalized === '<p><br></p>';
}

export type CreateBugFormValues = {
    title: string;
    requirementId?: string;
    severity: BugSeverity;
    bugType: string;
    clientType: string[];
    primaryBusinessId: string;
    discoveryMethod: string;
    discoveryPhase: string;
    reproducible: BugReproducible;
    autoSource?: string;
    assigneeUserIds: string[];
    description: string;
};

const KEEP_FIELDS_ON_CONTINUE: (keyof CreateBugFormValues)[] = [
    'primaryBusinessId',
    'severity',
    'bugType',
    'clientType',
    'discoveryMethod',
    'discoveryPhase',
    'reproducible',
    'requirementId',
    'assigneeUserIds',
];

/** 表单草稿写入防抖，避免每敲一个字符都碰 localStorage */
const FORM_DRAFT_DEBOUNCE_MS = 400;

const BUG_TITLE_MAX_LENGTH = 120;

// 与 CreateRequirementPage 的头/体/尾布局保持一致（左主内容 + 右属性侧栏）。
const BUG_CREATE_HEADER_CLASS_NAME = 'flex h-[58px] w-full shrink-0 items-center gap-4 border-0 border-b border-solid border-[var(--color-line-border-subtle,#f2f3f4)] bg-[var(--color-layer-1,var(--app-surface))] px-8';
const BUG_CREATE_TITLE_CLASS_NAME = 'm-0 min-w-0 flex-1 text-[16px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]';
const BUG_CREATE_FOOTER_CLASS_NAME = 'flex w-full shrink-0 items-center justify-end gap-3 bg-[var(--color-layer-1,var(--app-surface))] pt-4 pr-6 pb-8';
const BUG_CREATE_BODY_CLASS_NAME = 'min-h-0 flex-1 overflow-hidden bg-[var(--color-bg-primary,var(--app-surface))] px-6';
const BUG_CREATE_LEFT_CLASS_NAME = 'flex h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden pt-6';
const BUG_CREATE_LEFT_SCROLL_CLASS_NAME = 'min-h-0 flex-1 overflow-y-auto overflow-x-hidden';



type BugAssigneeOption = BugCreateAssigneeOption;

export interface FixedBugRequirement {
    id: string;
    title: string;
    requirementNo?: string;
    leadBusinessId?: string;
    members?: RequirementMemberRole[];
}

export interface BugCreateModalProps {
    open: boolean;
    embedded?: boolean;
    onSubmittingChange?: (submitting: boolean) => void;
    spaceId?: string | null;
    fixedRequirement?: FixedBugRequirement;
    feedbackContext?: { id: string; version: number; onLinked: (detail: FeedbackDetail) => void; onReviewVersion?: () => Promise<void> };
    onClose: () => void;
    onCreated?: (bugId: string) => void;
}

export function BugCreateModal({ open, embedded = false, onSubmittingChange, spaceId, fixedRequirement, feedbackContext, onClose, onCreated }: BugCreateModalProps) {
    const [continueCreate, setContinueCreate] = useState(false);
    const [submitting, setSubmitting] = useState(false);
    useEffect(() => { onSubmittingChange?.(submitting); return () => onSubmittingChange?.(false); }, [onSubmittingChange, submitting]);
    const submittingRef = useRef(false);
    const initializedOpenRef = useRef(false);
    // 「已恢复」提示每次打开只弹一次，别被 StrictMode 的二次挂载弹成两条
    const draftNotifiedKeyRef = useRef<string | null>(null);
    const [form] = Form.useForm<CreateBugFormValues>();
    const watchedTitle = Form.useWatch('title', form) ?? '';
    const selectedAssigneeUserIds = Form.useWatch('assigneeUserIds', form) ?? [];
    const selectedRequirementId = Form.useWatch('requirementId', { form, preserve: true });
    const selectedRequirementIdOverride = Form.useWatch('requirementId', form);
    const selectedPrimaryBusinessId = Form.useWatch('primaryBusinessId', form);
    const createBugMutation = useCreateBugMutation();
    const currentUser = useCurrentUserStore((state) => state.user);
    const [feedbackAttempt, setFeedbackAttempt] = useState<FeedbackBugCreateAttempt | null>(() => feedbackContext ? readFeedbackBugCreateAttempt(currentUser?.userId ?? '', feedbackContext.id) : null);
    const [feedbackConflict, setFeedbackConflict] = useState(false);
    const queryClient = useQueryClient();
    const [attachments, setAttachments] = useState<FileUploadItem[]>([]);
    // 需求详情里新建的 BUG 预置了所属需求，草稿不能和 BUG 管理页的全局新建混在一起
    const draftStorageKey = useMemo(
        () => buildFormDraftKey('bug-create', feedbackContext ? [spaceId, fixedRequirement?.id, feedbackContext.id, currentUser?.userId] : [spaceId, fixedRequirement?.id]),
        [fixedRequirement?.id, spaceId, feedbackContext?.id, currentUser?.userId],
    );

    // 关联需求的 DEV 成员：需求详情入口直接带 members，列表入口选中需求后按 ID 拉取
    const { data: linkedRequirement } = useRequirementQuery(
        fixedRequirement ? undefined : (selectedRequirementId ? String(selectedRequirementId) : undefined),
    );
    const requirementDevOptions = useMemo<BugAssigneeOption[]>(
        () => extractRequirementDevOptions(fixedRequirement?.members ?? linkedRequirement?.members),
        [fixedRequirement?.members, linkedRequirement?.members],
    );
    const initialFormValues = useMemo<Partial<CreateBugFormValues>>(() => ({
        severity: feedbackContext ? undefined : 'major',
        clientType: [],
        discoveryMethod: feedbackContext ? undefined : 'qc_test',
        discoveryPhase: feedbackContext ? undefined : 'test',
        reproducible: feedbackContext ? undefined : 'consistent',
        assigneeUserIds: [],
        description: DESCRIPTION_TEMPLATE_HTML,
        requirementId: fixedRequirement?.id,
        primaryBusinessId: fixedRequirement?.leadBusinessId,
    }), [fixedRequirement?.id, fixedRequirement?.leadBusinessId, Boolean(feedbackContext)]);

    const { data: enumsData, isPending: enumsPending } = useBugEnumsQuery();
    const clientTypeOptions = useMemo(() => toEnumOptions(enumsData?.clientType), [enumsData?.clientType]);
    const { data: businessTreeData } = useBusinessTreeQuery(spaceId);
    const businessOptions = useMemo(
        () => getSelectableBusinessTreeCascaderOptions((businessTreeData?.list ?? []).filter((space) => !feedbackContext || space.id === spaceId)),
        [businessTreeData?.list, Boolean(feedbackContext), spaceId],
    );
    useEffect(() => {
        if (!businessTreeData || !selectedPrimaryBusinessId) return;
        if (resolveBusinessLineOptionSelection(businessOptions, selectedPrimaryBusinessId)) return;
        const message = '原选择的业务线已停用或不可用，请重新选择';
        form.setFields([{ name: 'primaryBusinessId', value: undefined, errors: [message] }]);
        showNotification({ type: 'warning', message });
    }, [businessOptions, businessTreeData, form, selectedPrimaryBusinessId]);

    const [assigneeSearchInput, setAssigneeSearchInput] = useState('');
    const debouncedAssigneeKeyword = useDebounce(assigneeSearchInput, { wait: 300 });
    const assigneeKeyword = debouncedAssigneeKeyword.trim();
    const hasAssigneeKeyword = assigneeKeyword.length > 0;
    const { data: pagedUsersData, isLoading: isPagedUsersLoading } = useUsersQuery(
        { status: 'ACTIVE', page: 1, pageSize: 20 },
        { enabled: open },
    );
    const { data: searchedUsersData, isFetching: isSearchUsersFetching } = useUsersQuery(
        { status: 'ACTIVE', keyword: assigneeKeyword },
        { enabled: open && hasAssigneeKeyword },
    );
    const { orderOptions: orderAssigneeOptions } = useUserPickerOrder();
    const userOptions = useMemo<BugAssigneeOption[]>(() => {
        const list = hasAssigneeKeyword ? searchedUsersData?.list : pagedUsersData?.list;
        // 统一选人规则：屏蔽接口巡检账号，并把最近选过的人补进候选
        return orderAssigneeOptions((list ?? []).map((u) => ({
            value: u.id,
            label: `${u.username}${u.userKey ? ` (${u.userKey})` : ''}`,
            avatarUrl: u.avatarUrl,
        })), { searching: hasAssigneeKeyword });
    }, [hasAssigneeKeyword, orderAssigneeOptions, pagedUsersData?.list, searchedUsersData?.list]);
    const assigneeLookupRef = useRef<BugCreateDraftOption[]>([]);
    const requirementLookupRef = useRef<BugCreateDraftOption[]>([]);
    const [requirementOptionCache, setRequirementOptionCache] = useState<Record<string, string>>({});
    const requirementSelection = useMemo(() => {
        const id = selectedRequirementIdOverride ?? fixedRequirement?.id ?? (selectedRequirementId ? String(selectedRequirementId) : undefined);
        if (!id) return [];
        const label = fixedRequirement
            ? `${fixedRequirement.requirementNo ? `${fixedRequirement.requirementNo} ` : ''}${fixedRequirement.title}`
            : requirementOptionCache[id] ?? id;
        return [{ id, title: label }];
    }, [fixedRequirement, requirementOptionCache, selectedRequirementId, selectedRequirementIdOverride]);
    requirementLookupRef.current = requirementSelection.map((item) => ({ value: item.id, label: item.title ?? item.id }));
    const [assigneeOptionCache, setAssigneeOptionCache] = useState<Record<string, BugAssigneeOption>>({});
    useEffect(() => {
        if (!userOptions.length) return;
        setAssigneeOptionCache((prev) => {
            let changed = false;
            const next = { ...prev };
            for (const option of userOptions) {
                if (next[option.value]?.label !== option.label || next[option.value]?.avatarUrl !== option.avatarUrl) {
                    next[option.value] = option;
                    changed = true;
                }
            }
            return changed ? next : prev;
        });
    }, [userOptions]);
    // 关联需求的 DEV 排在最前（有搜索词时以搜索结果为准），其后是全员列表与缓存
    const mergedUserOptions = useMemo(() => {
        const merged: BugAssigneeOption[] = hasAssigneeKeyword ? [] : [...requirementDevOptions];
        const seen = new Set(merged.map((option) => option.value));
        for (const option of [...userOptions, ...requirementDevOptions]) {
            if (!seen.has(option.value)) {
                merged.push(option);
                seen.add(option.value);
            }
        }
        // 有搜索词时只展示搜索结果与已选人员；缓存仅用于无搜索词时补全展示信息
        if (!hasAssigneeKeyword) {
            for (const [value, option] of Object.entries(assigneeOptionCache)) {
                if (!seen.has(value)) {
                    merged.push(option);
                    seen.add(value);
                }
            }
        }
        for (const value of selectedAssigneeUserIds) {
            if (!seen.has(value)) {
                merged.push(assigneeOptionCache[value] ?? { value, label: value });
                seen.add(value);
            }
        }
        return merged;
    }, [assigneeOptionCache, hasAssigneeKeyword, requirementDevOptions, selectedAssigneeUserIds, userOptions]);
    assigneeLookupRef.current = mergedUserOptions;
    const userSelectLoading = hasAssigneeKeyword ? isSearchUsersFetching : isPagedUsersLoading;


    useEffect(() => {
        if (!open) {
            initializedOpenRef.current = false;
            draftNotifiedKeyRef.current = null;
            return;
        }
        // 枚举没回来之前表单主体还是个 Loading，Form.Item 一个都没挂载；
        // 这时候写值会被 preserve={false} 丢掉，必须等字段真正渲染出来再写。
        if (enumsPending) return;
        if (!initializedOpenRef.current) {
            initializedOpenRef.current = true;
            form.setFieldsValue(initialFormValues);
        }
        if (feedbackAttempt) {
            form.setFieldsValue(feedbackAttempt.input.bug as CreateBugFormValues);
            return;
        }
        const current = form.getFieldsValue();
        if (hasDraftChanges(current, initialFormValues)) return;
        const stored = readFormDraft<unknown>(draftStorageKey);
        if (!isBugCreateDraftSnapshot(stored)) return;
        if (!hasDraftChanges(stored.values, initialFormValues)) return;
        const restoredAssignees = toBugDraftOptionRecord(stored.assigneeOptions);
        if (Object.keys(restoredAssignees).length) setAssigneeOptionCache((prev) => ({ ...restoredAssignees, ...prev }));
        const restoredRequirements = stored.requirementOptions ?? [];
        if (restoredRequirements.length) setRequirementOptionCache((prev) => ({ ...Object.fromEntries(restoredRequirements.map((option) => [option.value, option.label])), ...prev }));
        form.setFieldsValue(stored.values as CreateBugFormValues);
        if (draftNotifiedKeyRef.current !== draftStorageKey) {
            draftNotifiedKeyRef.current = draftStorageKey;
            showNotification({ type: 'information', message: '已恢复上次未提交的内容' });
        }
    }, [draftStorageKey, enumsPending, form, initialFormValues, open, feedbackAttempt]);

    const draftTimerRef = useRef<ReturnType<typeof setTimeout>>();
    const pendingDraftRef = useRef<BugCreateDraftSnapshot | null>(null);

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
            hasDraftChanges(pending.values, initialFormValues) ? pending : null,
        );
    }, [clearDraftTimer, draftStorageKey, initialFormValues]);

    /** 丢弃还没落盘的输入。只有提交成功后才该这么做。 */
    const cancelPendingDraftWrite = useCallback(() => {
        clearDraftTimer();
        pendingDraftRef.current = null;
    }, [clearDraftTimer]);

    /**
     * 附件是 File 对象，进不了 localStorage，只保存表单字段。
     * 存的是 onValuesChange 给的这份快照而不是 form.getFieldsValue()：
     * 关闭抽屉会 resetFields，延迟到那之后再去读表单只会读到一张空表。
     */
    const persistDraft = useCallback((_changed: unknown, allValues: CreateBugFormValues) => {
        pendingDraftRef.current = toBugCreateDraftSnapshot(allValues, {
            assigneeOptions: assigneeLookupRef.current,
            requirementOptions: requirementLookupRef.current,
        });
        clearDraftTimer();
        draftTimerRef.current = setTimeout(flushDraft, FORM_DRAFT_DEBOUNCE_MS);
    }, [clearDraftTimer, flushDraft]);

    // 卸载（关掉抽屉）时补一次写入，否则「输入完立刻关」这一下永远存不进去
    useEffect(() => flushDraft, [flushDraft]);

    /**
     * 所属端 × 经办人：从关联需求 DEV 里按名字端标识匹配，只有恰好匹配到 1 人时才自动填为经办人；
     * 匹配到 0 人或多人时不自动填——若当前经办人是上一次自动带出的，就清空，用户手动选的保留。
     * 关联需求成员晚于所属端到达（列表入口选需求）时，仅在经办人为空时补填。
     */
    const autoAssigneeIdRef = useRef<string | null>(null);
    const handleValuesChange = useCallback((changed: Partial<CreateBugFormValues>, allValues: CreateBugFormValues) => {
        if ('assigneeUserIds' in changed) autoAssigneeIdRef.current = null;
        if ('clientType' in changed) {
            const { next, autoAssigneeId } = resolveAutoAssigneeOnClientTypeChange({
                devs: requirementDevOptions,
                clientTypes: changed.clientType,
                clientTypeOptions,
                currentAssigneeIds: allValues.assigneeUserIds,
                autoAssigneeId: autoAssigneeIdRef.current,
            });
            autoAssigneeIdRef.current = autoAssigneeId;
            if (next) {
                form.setFieldValue('assigneeUserIds', next);
                allValues = { ...allValues, assigneeUserIds: next };
            }
        }
        persistDraft(changed, allValues);
    }, [clientTypeOptions, form, persistDraft, requirementDevOptions]);
    useEffect(() => {
        if (!open || requirementDevOptions.length === 0) return;
        if ((form.getFieldValue('assigneeUserIds') as string[] | undefined)?.length) return;
        const matched = pickUniqueDevAssignee(requirementDevOptions, form.getFieldValue('clientType'), clientTypeOptions);
        if (matched) {
            autoAssigneeIdRef.current = matched;
            form.setFieldValue('assigneeUserIds', [matched]);
        }
    }, [clientTypeOptions, form, open, requirementDevOptions]);

    useEffect(() => {
        if (open || submittingRef.current) return;
        autoAssigneeIdRef.current = null;
        form.resetFields();
        setAttachments([]);
    }, [form, open]);

    const resetForNextCreate = () => {
        const snapshot = form.getFieldsValue();
        const next: Partial<CreateBugFormValues> = { description: DESCRIPTION_TEMPLATE_HTML };
        for (const key of KEEP_FIELDS_ON_CONTINUE) {
            if (feedbackContext && ['severity', 'discoveryMethod', 'discoveryPhase', 'reproducible'].includes(key)) continue;
            const value = snapshot[key];
            if (value !== undefined) {
                (next as Record<string, unknown>)[key] = value as unknown;
            }
        }
        if (fixedRequirement) next.requirementId = fixedRequirement.id;
        form.resetFields();
        form.setFieldsValue(next as CreateBugFormValues);
    };

    /** 右上角 × ：只是关掉，草稿留着，下次打开还能接着填。 */
    const handleClose = () => {
        if (submitting) return;
        form.resetFields();
        setAttachments([]);
        onClose();
    };

    /**
     * 底部「取消」：明确放弃这次填写，草稿一并清掉。
     * 与右上角 × 的区别是有意为之 —— × 是「先收起来」，取消是「不要了」。
     */
    const handleDiscard = () => {
        if (submitting) return;
        clearFormDraft(draftStorageKey);
        handleClose();
    };

    const handleSubmit = async () => {
        if (submittingRef.current || feedbackConflict) return;
        submittingRef.current = true;
        setSubmitting(true);

        let values: CreateBugFormValues;
        try {
            values = feedbackAttempt ? feedbackAttempt.input.bug as CreateBugFormValues : await form.validateFields();
        } catch (error) {
            const firstErrorName = (error as { errorFields?: Array<{ name?: (string | number)[] }> })
                .errorFields?.[0]?.name;
            if (firstErrorName) {
                requestAnimationFrame(() => {
                    form.scrollToField(firstErrorName, { block: 'center', behavior: 'smooth' });
                });
            }
            submittingRef.current = false;
            setSubmitting(false);
            return;
        }
        if (!feedbackAttempt && values.primaryBusinessId && !resolveBusinessLineOptionSelection(businessOptions, values.primaryBusinessId)) {
            const message = '原选择的业务线已停用或不可用，请重新选择';
            form.setFields([{ name: 'primaryBusinessId', value: undefined, errors: [message] }]);
            showNotification({ type: 'warning', message });
            submittingRef.current = false;
            setSubmitting(false);
            return;
        }
        const payload: CreateBugInput = {
            title: values.title.trim(),
            description: values.description,
            severity: values.severity,
            bugType: values.bugType,
            clientType: values.clientType,
            discoveryMethod: values.discoveryMethod,
            discoveryPhase: values.discoveryPhase,
            primaryBusinessId: values.primaryBusinessId,
            // 业务线可以留空（F11），留空时这条 Bug 只能靠空间归属被列表查到，
            // 所以必须把当前空间带给后端——不带的话后端推不出归属会直接拒绝创建。
            spaceId: spaceId ?? undefined,
            requirementId: fixedRequirement?.id || form.getFieldValue('requirementId') || undefined,
            assigneeUserIds: values.assigneeUserIds,
            reproducible: values.reproducible,
            autoSource: values.autoSource || undefined,
        };
        try {
            let createdBug;
            if (feedbackContext) {
                const attempt = feedbackAttempt ?? { key: crypto.randomUUID(), input: { bug: payload, expectedVersion: feedbackContext.version } };
                setFeedbackAttempt(attempt);
                rememberFeedbackBugCreateAttempt(currentUser?.userId ?? '', feedbackContext.id, attempt);
                const result = await createFeedbackBug(feedbackContext.id, attempt.input, attempt.key);
                rememberFeedbackBugCreateAttempt(currentUser?.userId ?? '', feedbackContext.id, null);
                setFeedbackAttempt(null);
                feedbackContext.onLinked(result.detail);
                createdBug = result.bug;
            } else createdBug = await createBugMutation.mutateAsync(payload);
            const files = attachments.map((item) => item.file);
            let attachmentsUploaded = true;
            let uploadedCount = 0;
            if (files.length > 0) {
                try {
                    for (const file of files) {
                        const uploaded = await uploadProjectMaterial(file, {
                            projectId: createdBug.projectId,
                            category: 'bug-attachment',
                            entityType: 'bug',
                            entityId: createdBug.id,
                        });
                        await createAttachment({
                            entityType: 'bug',
                            entityId: createdBug.id,
                            fileUrl: uploaded.url,
                            fileName: file.name,
                        });
                        uploadedCount += 1;
                    }
                } catch (err) {
                    attachmentsUploaded = false;
                    showNotification({
                        type: 'warning',
                        message: err instanceof Error
                            ? `BUG 已创建，但附件上传失败：${err.message}`
                            : 'BUG 已创建，但附件上传失败',
                    });
                }
            }
            if (files.length > 0 && attachmentsUploaded) {
                showNotification({ type: 'success', message: `BUG 已创建，已上传 ${uploadedCount} 个附件` });
            } else if (files.length === 0) {
                showNotification({ type: 'success', message: 'BUG 已创建' });
            }
            cancelPendingDraftWrite();
            clearFormDraft(draftStorageKey);
            await queryClient.invalidateQueries({ queryKey: ['bugs'] });
            await queryClient.invalidateQueries({ queryKey: ['bugs-tab-counts'] });
            await queryClient.invalidateQueries({ queryKey: ['bug-summary'] });
            onCreated?.(createdBug.id);
            if (continueCreate) {
                resetForNextCreate();
                setAttachments([]);
            } else {
                form.resetFields();
                setAttachments([]);
                onClose();
            }
        } catch (err) {
            const status = feedbackWriteFailureStatus(err);
            const fields = feedbackContext && err && typeof err === 'object' && 'fieldErrors' in err
                ? (err as { fieldErrors?: Record<string, string> }).fieldErrors : undefined;
            if (fields?.primaryBusinessId) form.setFields([{ name: 'primaryBusinessId', errors: [fields.primaryBusinessId] }]);
            if (feedbackContext && status && status >= 400 && status < 500) {
                rememberFeedbackBugCreateAttempt(currentUser?.userId ?? '', feedbackContext.id, null);
                setFeedbackAttempt(null);
                if (status === 409) setFeedbackConflict(true);
            }
            showNotification({ type: 'error', message: fields?.primaryBusinessId ?? (err instanceof Error ? err.message : '创建失败') });
        } finally {
            submittingRef.current = false;
            setSubmitting(false);
        }
    };

    const formHeader = (
        <header className={BUG_CREATE_HEADER_CLASS_NAME}>
            <h2 id="bug-create-title" className={BUG_CREATE_TITLE_CLASS_NAME}>
                新建BUG
            </h2>
            <DrawerClose
                ariaLabel="关闭新建 BUG"
                onClick={handleClose}
                className="ml-auto flex h-9 w-9 shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 text-[var(--color-icon-icon-secondary,#85888e)] transition-colors hover:text-[var(--color-text-text-primary,#070808)]"
            />
        </header>
    );

    const formFooter = (
        <footer className={BUG_CREATE_FOOTER_CLASS_NAME}>
            <GateButton type="secondary" size="md" h={40} disabled={submitting} onClick={handleDiscard}>
                取消
            </GateButton>
            <GateButton type="primary" size="md" h={40} loading={submitting} disabled={feedbackConflict} onClick={handleSubmit}>
                {feedbackAttempt ? '重试创建' : '创建'}
            </GateButton>
        </footer>
    );

    // 左侧只放标题、描述、附件、连续创建；属性全部收进右侧栏，布局对齐新建需求。
    const formBody = (
        <div className={BUG_CREATE_BODY_CLASS_NAME}>
            <div className="flex h-full min-h-0 gap-0">
                <section className={BUG_CREATE_LEFT_CLASS_NAME}>
                    <div ref={(node) => { if (node) node.inert = Boolean(feedbackContext && (feedbackAttempt || submitting || feedbackConflict)); }} className={`${BUG_CREATE_LEFT_SCROLL_CLASS_NAME} flex flex-col gap-6 pr-6`}>
                        <Form.Item label="标题" name="title" className="!mb-0" rules={[{ required: true, message: '请输入 BUG 标题' }]}>
                            <GateInput
                                placeholder="一句话描述这个BUG"
                                maxLength={BUG_TITLE_MAX_LENGTH}
                                className="w-full"
                                classNames={MANAGEMENT_FORM_GATE_CONTROL_CLASS_NAMES}
                                styles={MANAGEMENT_FORM_COUNTED_INPUT_STYLES}
                                rightSection={(
                                    <span className="pointer-events-none whitespace-nowrap text-[12px] leading-none text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                        {watchedTitle.length} / {BUG_TITLE_MAX_LENGTH}
                                    </span>
                                )}
                            />
                        </Form.Item>

                        <Form.Item
                            className="!mb-0"
                            label="描述"
                            name="description"
                            validateTrigger="onBlur"
                            rules={[
                                {
                                    required: true,
                                    validator: async (_rule, value: string) => {
                                        if (isRichTextEmpty(value)) {
                                            throw new Error('请输入 BUG 描述');
                                        }
                                    },
                                },
                            ]}
                        >
                            <RichTextEditor
                                placeholder="复现版本、前置条件、操作步骤、测试结果、预期结果"
                                minHeight={274}
                            />
                        </Form.Item>

                        <div className="flex flex-col gap-2">
                            <FileUpload
                                className="flex min-h-5 flex-col gap-2"
                                compact
                                value={attachments}
                                onChange={setAttachments}
                                accept={BUG_ATTACHMENT_ACCEPT}
                                multiple
                                maxCount={BUG_ATTACHMENT_MAX_COUNT}
                                disabled={submitting}
                                validateFile={(file, currentFiles) => {
                                    const error = validateBugAttachmentFile(file);
                                    if (error) return error;
                                    if (currentFiles.length >= BUG_ATTACHMENT_MAX_COUNT) {
                                        return `最多 ${BUG_ATTACHMENT_MAX_COUNT} 份附件`;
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
                                tooltip={`上传附件（${BUG_ATTACHMENT_FORMAT_HINT}）`}
                            />
                        </div>

                        <div className="flex w-full items-center gap-2">
                            <GateCheckbox
                                checked={continueCreate}
                                label={<span className="text-[14px] font-normal text-[var(--color-text-text-primary,var(--app-text))]">连续创建</span>}
                                onChange={(event) => setContinueCreate(event.currentTarget.checked)}
                            />
                            <span className="min-w-0 flex-1 truncate text-[12px] text-[var(--color-text-text-secondary,var(--app-text-muted))]">
                                {feedbackContext ? '创建后关联当前反馈单' : fixedRequirement ? '已固定关联当前需求' : '未选择关联需求，创建后不会关联'}
                            </span>
                        </div>
                    </div>
                    {formFooter}
                </section>

                <div className="contents" ref={(node) => { if (node) node.inert = Boolean(feedbackContext && (feedbackAttempt || submitting || feedbackConflict)); }}><BugCreateSidebar
                    requiredMarks={Boolean(feedbackContext)}
                    enums={enumsData}
                    businessOptions={businessOptions}
                    requirementFixed={Boolean(fixedRequirement)}
                    requirementSpaceId={feedbackContext ? spaceId ?? undefined : undefined}
                    requirementSelection={requirementSelection}
                    onRequirementChange={(ids) => {
                        const id = ids[0];
                        form.setFieldsValue({ requirementId: id });
                    }}
                    onRequirementItemsChange={(items) => {
                        const item = items[0];
                        if (item) setRequirementOptionCache((prev) => ({ ...prev, [item.id]: item.title ?? item.id }));
                    }}
                    assigneeOptions={mergedUserOptions}
                    assigneeLoading={userSelectLoading}
                    onAssigneeSearch={setAssigneeSearchInput}
                    creator={currentUser ? { name: currentUser.username, avatarUrl: currentUser.avatarUrl } : null}
                /></div>
            </div>
        </div>
    );

    return (
        <div className="flex h-full min-h-0 flex-col overflow-hidden bg-[var(--color-bg-primary,var(--app-surface))]">
            <Form<CreateBugFormValues>
                form={form}
                layout="vertical"
                requiredMark
                initialValues={initialFormValues}
                preserve={false}
                onValuesChange={handleValuesChange}
                aria-labelledby="bug-create-title"
                className={`bug-create-form ${MANAGEMENT_FORM_CLASS_NAME}`}
            >
                {embedded ? <h2 id="bug-create-title" className="sr-only">新建BUG</h2> : formHeader}
                {feedbackAttempt ? <div role="status" className="px-6 py-2 text-sm text-[var(--color-text-text-secondary)]"><p>上次创建结果尚未确认</p><p>当前表单已保留，点击“重试创建”确认原操作结果。</p></div> : null}
                {feedbackConflict ? <div role="alert" className="px-6 py-2 text-sm"><p>反馈版本已更新，当前 BUG 内容已保留。</p><GateButton type="secondary" size="sm" disabled={!feedbackContext?.onReviewVersion || submitting} onClick={async () => {
                    if (!feedbackContext?.onReviewVersion) return;
                    setSubmitting(true);
                    try { await feedbackContext.onReviewVersion(); setFeedbackConflict(false); }
                    catch (failure) { showNotification({ type: 'error', message: failure instanceof Error ? failure.message : '反馈刷新失败' }); }
                    finally { setSubmitting(false); }
                }}>核对最新反馈版本</GateButton></div> : null}
                {enumsPending ? (
                    <div className="flex min-h-[320px] flex-1 items-center justify-center">
                        <GateLoading size={24} />
                    </div>
                ) : formBody}
            </Form>
        </div>
    );
}
