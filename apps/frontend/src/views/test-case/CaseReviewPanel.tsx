import { useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useQueryClient } from '@tanstack/react-query';
import { useDebounce } from 'ahooks';
import { Form } from 'antd';
import { Button, Checkbox, Input, Modal, Select, Textarea, Tooltip, showNotification } from '@gate/gate-ui';
import { SectionLoading, Tag, UserSelect, type UserPickerOption } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { FeedbackFormItem, RequiredFieldLabel } from '@/ui/FormFieldFeedback';
import { scrollToFirstFormError } from '@/utils/formScroll';
import { useUsersQuery } from '@/api/requirementApi';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import {
    caseQueryKeys,
    closeCaseReview,
    commentCaseReview,
    createCaseReview,
    markCaseReview,
    markCaseReviewParticipantDone,
    useCaseReviewCommentsQuery,
    useCaseReviewQuery,
    useCaseSetReviewsQuery,
    withdrawCaseReview,
    type CaseGraphCase,
    type CaseReviewDetail,
    type CaseReviewHead,
    type CaseReviewMark,
    type CaseReviewPassRule,
} from '@/api/testCase';
import { ChevronRight } from 'lucide-react';
import { REVIEW_MARK_FILTERS, applyCloseDecisionPreset, buildCloseDecisionRows, buildCloseDecisions, dateInputValue, filterScopeItemsByMark, isDueDateBeforeToday, nextUnmarkedCaseId, reviewRequiresParticipants, type CaseCloseDecisionRow, type ReviewMarkFilter } from './caseReview';
import {
    getCaseErrorMessage,
    getLifecycleLabel,
    getParticipantProgressLabel,
    getReviewMarkLabel,
    getReviewMarkTag,
    getReviewRunStatusLabel,
} from './enums';
import { formatCaseDateTime } from './format';

/**
 * RightDrawer「评审」tab：无进行中评审 → 发起表单；进行中 → 统计 + 范围条目 +
 * 选中节点打标（PASS/NEED_FIX/QUESTION + blocking）/ 评论 + 收尾裁决弹窗 / 撤回 / 参与人完成。
 * 进行中评审经 GET /api/case-sets/:id/reviews 发现（OPEN 排最前）。
 */

interface CaseReviewPanelProps {
    setId: string;
    active: boolean;
    casesById: Map<string, CaseGraphCase>;
    /** 画布当前选中的用例（临时用例不能打标） */
    selectedCaseId?: string;
    selectedIsTemp?: boolean;
    /** 评审关闭/撤回后让页面刷新 graph（节点角标）并重建画布 */
    onReviewSettled: () => void;
    /** 点「评审范围」列表项时在画布上定位并选中该用例节点 */
    onLocateCase?: (caseId: string) => void;
}

/** 评审 tab 打开时的打标快捷键：1 通过 / 2 待修复 / 3 疑问 */
const REVIEW_MARK_SHORTCUTS: Record<string, CaseReviewMark> = { '1': 'PASS', '2': 'NEED_FIX', '3': 'QUESTION' };

export function isTextEntry(target: EventTarget | null): boolean {
    if (!(target instanceof HTMLElement)) return false;
    const tag = target.tagName;
    return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || target.isContentEditable;
}

function caseLabel(caseId: string, casesById: Map<string, CaseGraphCase>): string {
    const item = casesById.get(caseId);
    return item ? `#${item.display_no} ${item.data.title}` : caseId;
}

/** NEED_FIX 的问题类型选项（后端 issue_type 为自由文本，这里存稳定枚举码）。 */
const REVIEW_ISSUE_TYPES = ['UNCLEAR', 'MISSING_STEP', 'WRONG_EXPECTED', 'DUPLICATE', 'OTHER'] as const;

function StatCell({ label, value }: { label: string; value: number }) {
    return (
        <div className="flex min-w-0 flex-col items-center gap-0.5 rounded-[8px] bg-[var(--color-bg-secondary,rgba(0,0,0,0.04))] px-2 py-1.5">
            <span className="text-[15px] font-semibold tabular-nums text-[var(--color-text-text-primary,var(--app-text))]">{value}</span>
            <span className="text-[11px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{label}</span>
        </div>
    );
}

const REVIEW_USERS_PAGE_SIZE = 50;

function CreateReviewForm({ setId, casesById, onCreated }: { setId: string; casesById: Map<string, CaseGraphCase>; onCreated: () => void }) {
    const { t } = useTranslation();
    const [includeDraft, setIncludeDraft] = useState(false);
    const [includeDeprecated, setIncludeDeprecated] = useState(false);
    const [passRule, setPassRule] = useState<CaseReviewPassRule>('OWNER_DECIDE');
    const [ownerIds, setOwnerIds] = useState<string[]>([]);
    const [ownerSearch, setOwnerSearch] = useState('');
    const [description, setDescription] = useState('');
    const [submitting, setSubmitting] = useState(false);
    // 截止日期与参与人有校验：交给表单，错误显示在字段下方并标红（与需求新建同口径）
    const [form] = Form.useForm<{ dueDate: string; participantIds: string[] }>();
    const participantIds = Form.useWatch('participantIds', form) ?? [];

    // 负责人选择：与新建用例集同一套 UserSelect（按关键字搜索活跃用户）
    const debouncedOwnerKeyword = useDebounce(ownerSearch.trim(), { wait: 300 });
    const { data: usersData, isFetching: isUsersFetching } = useUsersQuery(
        { status: 'ACTIVE', keyword: debouncedOwnerKeyword || undefined, page: 1, pageSize: REVIEW_USERS_PAGE_SIZE },
    );
    // 负责人 / 参与人共用同一份搜索结果；已选 id 不在当前结果里时补一行，切换关键字后已选项不丢标签
    const buildUserOptions = (selectedIds: string[]): UserPickerOption[] => {
        const map = new Map<string, UserPickerOption>();
        for (const user of usersData?.list ?? []) {
            map.set(user.id, {
                value: user.id,
                label: user.username?.trim() || user.userKey?.trim() || user.id,
                avatarUrl: user.avatarUrl || undefined,
            });
        }
        for (const id of selectedIds) {
            if (!map.has(id)) map.set(id, { value: id, label: id });
        }
        return Array.from(map.values());
    };
    const ownerOptions = useMemo(() => buildUserOptions(ownerIds), [ownerIds, usersData?.list]);
    const participantOptions = useMemo(() => buildUserOptions(participantIds), [participantIds, usersData?.list]);

    // 范围用例数（TC_M07_004）：生效用例 + 勾选包含的草稿/废弃
    const lifecycleCounts = useMemo(() => {
        const counts = { active: 0, draft: 0, deprecated: 0 };
        for (const caseItem of casesById.values()) {
            if (caseItem.lifecycle === 'ACTIVE') counts.active += 1;
            else if (caseItem.lifecycle === 'DRAFT') counts.draft += 1;
            else if (caseItem.lifecycle === 'DEPRECATED') counts.deprecated += 1;
        }
        return counts;
    }, [casesById]);
    const scopeCount = lifecycleCounts.active
        + (includeDraft ? lifecycleCounts.draft : 0)
        + (includeDeprecated ? lifecycleCounts.deprecated : 0);

    const handleFinish = async ({ dueDate, participantIds: selectedParticipantIds }: { dueDate: string; participantIds: string[] }) => {
        setSubmitting(true);
        try {
            await createCaseReview({
                set_id: setId,
                include_draft: includeDraft,
                include_deprecated: includeDeprecated,
                owner_id: ownerIds[0] || undefined,
                due_at: dueDate ? new Date(`${dueDate}T23:59:59`).toISOString() : undefined,
                pass_rule: passRule,
                description: description.trim() || undefined,
                participants: (selectedParticipantIds ?? []).map((userId) => (passRule === 'REQUIRED_ALL'
                    ? { user_id: userId, required: true }
                    : { user_id: userId })),
            });
            showNotification({ type: 'success', message: t('caseManagement.review.startSuccess') });
            onCreated();
        } catch (error) {
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
        } finally {
            setSubmitting(false);
        }
    };

    return (
        <Form
            form={form}
            name="caseReviewCreate"
            component={false}
            layout="vertical"
            requiredMark={false}
            initialValues={{ dueDate: '', participantIds: [] }}
            onFinish={(values) => void handleFinish(values)}
            onFinishFailed={(errorInfo) => scrollToFirstFormError(form, errorInfo)}
        >
        <div className="flex flex-col gap-4 px-5 py-4">
            <div className="text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">
                {t('caseManagement.review.startTitle')}
            </div>
            <div className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                {includeDraft || includeDeprecated
                    ? t('caseManagement.review.scopeCountIncluded', { count: scopeCount })
                    : t('caseManagement.review.scopeCount', { count: scopeCount })}
            </div>
            <div className="flex flex-col gap-2">
                <Checkbox
                    checked={includeDraft}
                    onChange={(event) => setIncludeDraft(event.currentTarget.checked)}
                    label={t('caseManagement.review.includeDraft')}
                />
                <Checkbox
                    checked={includeDeprecated}
                    onChange={(event) => setIncludeDeprecated(event.currentTarget.checked)}
                    label={t('caseManagement.review.includeDeprecated')}
                />
            </div>
            <div className="flex flex-col gap-1">
                <div className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{t('caseManagement.review.ownerFieldLabel')}</div>
                <UserSelect
                    options={ownerOptions}
                    selectedIds={ownerIds}
                    onSelectedIdsChange={(value) => setOwnerIds(value.slice(-1))}
                    onSearch={setOwnerSearch}
                    placeholder={t('caseManagement.review.ownerFieldPlaceholder')}
                    loading={isUsersFetching}
                    withinPortal
                    zIndex={300}
                />
            </div>
            <div className="flex flex-col gap-1">
                <div className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{t('caseManagement.review.dueAtLabel')}</div>
                {/* 日期控件的 min 只约束选择器，手输仍可能是过去的日期，这里再拦一次（服务端同样 400） */}
                <FeedbackFormItem
                    name="dueDate"
                    rules={[{
                        validator: async (_, value?: string) => {
                            if (isDueDateBeforeToday(value ?? '')) throw new Error(t('caseManagement.review.dueAtPast'));
                        },
                    }]}
                    className="!mb-0"
                >
                    <Input
                        size="xs"
                        htmlType="date"
                        min={dateInputValue(new Date())}
                        className="w-full"
                    />
                </FeedbackFormItem>
            </div>
            <div className="flex flex-col gap-1">
                <div className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{t('caseManagement.review.descriptionLabel')}</div>
                <Textarea
                    value={description}
                    autosize
                    minRows={2}
                    maxRows={4}
                    onChange={(event) => setDescription(event.currentTarget.value)}
                    placeholder={t('caseManagement.review.descriptionPlaceholder')}
                    className="w-full"
                />
            </div>
            <div className="flex flex-col gap-1">
                <div className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{t('caseManagement.review.passRuleLabel')}</div>
                <Select
                    size="xs"
                    data={[
                        { value: 'OWNER_DECIDE', label: t('caseManagement.review.passRuleOwnerDecide') },
                        { value: 'REQUIRED_ALL', label: t('caseManagement.review.passRuleRequiredAll') },
                    ]}
                    value={passRule}
                    onChange={(value: string | null) => {
                        setPassRule(value === 'REQUIRED_ALL' ? 'REQUIRED_ALL' : 'OWNER_DECIDE');
                        // 换回「负责人决定」后参与人不再必填，清掉已显示的报错
                        form.setFields([{ name: 'participantIds', errors: [] }]);
                    }}
                    allowDeselect={false}
                    className="w-full"
                />
            </div>
            <div className="flex flex-col gap-1">
                <div className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                    {passRule === 'REQUIRED_ALL'
                        ? <RequiredFieldLabel>{t('caseManagement.review.participantsLabel')}</RequiredFieldLabel>
                        : t('caseManagement.review.participantsLabel')}
                </div>
                {/* 必审规则（REQUIRED_ALL）下参与人必填并拦截发起（TC_M07_002）；默认 OWNER_DECIDE 参与人可选（技术方案 §5.4） */}
                <FeedbackFormItem
                    name="participantIds"
                    valuePropName="selectedIds"
                    trigger="onSelectedIdsChange"
                    rules={reviewRequiresParticipants(passRule)
                        ? [{ required: true, type: 'array', min: 1, message: t('caseManagement.review.participantsRequired') }]
                        : []}
                    className="!mb-0"
                >
                    <UserSelect
                        options={participantOptions}
                        onSearch={setOwnerSearch}
                        placeholder={t('caseManagement.review.participantsPlaceholder')}
                        loading={isUsersFetching}
                        withinPortal
                        zIndex={300}
                    />
                </FeedbackFormItem>
            </div>
            <div>
                <Button type="primary" size="xs" h={30} px={14} radius={99} loading={submitting} onClick={() => form.submit()}>
                    {t('caseManagement.review.start')}
                </Button>
            </div>
        </div>
        </Form>
    );
}

function CloseReviewDialog({
    detail,
    casesById,
    open,
    onClose,
    onClosed,
}: {
    detail: CaseReviewDetail;
    casesById: Map<string, CaseGraphCase>;
    open: boolean;
    onClose: () => void;
    onClosed: () => void;
}) {
    const { t } = useTranslation();
    const [rows, setRows] = useState<CaseCloseDecisionRow[]>([]);
    const [summary, setSummary] = useState('');
    const [submitting, setSubmitting] = useState(false);

    const detailRef = useRef(detail);
    detailRef.current = detail;
    const casesRef = useRef(casesById);
    casesRef.current = casesById;
    useEffect(() => {
        // 打开时按当前标记快照初始化默认裁决
        if (open) {
            setRows(buildCloseDecisionRows(detailRef.current.scope_items, casesRef.current));
            setSummary('');
        }
    }, [open]);

    const included = rows.filter((row) => !row.excluded);
    const excluded = rows.filter((row) => row.excluded);

    const handleSubmit = async () => {
        setSubmitting(true);
        try {
            const result = await closeCaseReview(detail.head.id, { decisions: buildCloseDecisions(rows), summary: summary.trim() || undefined });
            showNotification({
                type: 'success',
                message: t('caseManagement.review.closeResult', {
                    approved: result.approved_cases?.length ?? 0,
                    kept: result.kept_cases?.length ?? 0,
                    excluded: result.excluded_cases?.length ?? 0,
                }),
            });
            onClose();
            onClosed();
        } catch (error) {
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
        } finally {
            setSubmitting(false);
        }
    };

    return (
        <Modal
            opened={open}
            title={t('caseManagement.review.closeTitle')}
            onClose={onClose}
            closeOnClickOutside={!submitting}
            closeOnEscape={!submitting}
            type="md"
        >
            <div className="flex max-h-[60vh] flex-col gap-3 overflow-y-auto px-1 py-2">
                <div className="text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                    {t('caseManagement.review.closeDescription')}
                </div>
                {/* 快捷裁决：一键设好全部下拉，再逐条微调 */}
                <div className="flex flex-wrap items-center gap-2">
                    <Button type="secondary" size="xs" h={26} px={12} radius={99} disabled={submitting} onClick={() => setRows((prev) => applyCloseDecisionPreset(prev, 'PASS_UNMARKED'))}>
                        {t('caseManagement.review.closePassUnmarked')}
                    </Button>
                    <Button type="secondary" size="xs" h={26} px={12} radius={99} disabled={submitting} onClick={() => setRows((prev) => applyCloseDecisionPreset(prev, 'PASS_ALL'))}>
                        {t('caseManagement.review.closePassAll')}
                    </Button>
                    <Button type="secondary" size="xs" h={26} px={12} radius={99} disabled={submitting} onClick={() => setRows((prev) => applyCloseDecisionPreset(prev, 'KEEP_ALL'))}>
                        {t('caseManagement.review.closeKeepAll')}
                    </Button>
                </div>
                {included.map((row) => (
                    <div key={row.caseId} className="flex items-center gap-2">
                        <span className="min-w-0 flex-1 truncate text-[13px]" title={caseLabel(row.caseId, casesById)}>
                            {caseLabel(row.caseId, casesById)}
                        </span>
                        {!row.hashMatches ? (
                            <Tag variant="status" tone="warning">{t('caseManagement.review.changedBadge')}</Tag>
                        ) : null}
                        <Tag variant={getReviewMarkTag(row.markState).variant} tone={getReviewMarkTag(row.markState).tone}>
                            {getReviewMarkLabel(row.markState)}
                        </Tag>
                        <Select
                            size="xs"
                            data={[
                                { value: 'PASS', label: t('caseManagement.review.decisionPass') },
                                { value: 'KEEP', label: t('caseManagement.review.decisionKeep') },
                            ]}
                            value={row.decision}
                            onChange={(value: string | null) => {
                                setRows((prev) => prev.map((item) => (item.caseId === row.caseId
                                    ? { ...item, decision: value === 'PASS' ? 'PASS' : 'KEEP' }
                                    : item)));
                            }}
                            allowDeselect={false}
                            className="w-[96px] shrink-0"
                        />
                    </div>
                ))}
                {excluded.length > 0 ? (
                    <div className="flex flex-col gap-1 rounded-[8px] bg-[var(--color-bg-secondary,rgba(0,0,0,0.04))] p-2">
                        <div className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                            {t('caseManagement.review.excludedSection')}
                        </div>
                        {excluded.map((row) => {
                            const caseItem = casesById.get(row.caseId);
                            return (
                                <div key={row.caseId} className="flex items-center gap-2 text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                                    <span className="min-w-0 flex-1 truncate">{caseLabel(row.caseId, casesById)}</span>
                                    <span>{caseItem ? getLifecycleLabel(caseItem.lifecycle) : t('caseManagement.enums.lifecycle.DEPRECATED')}</span>
                                </div>
                            );
                        })}
                    </div>
                ) : null}
                <Textarea
                    value={summary}
                    autosize
                    minRows={2}
                    maxRows={4}
                    onChange={(event) => setSummary(event.currentTarget.value)}
                    placeholder={t('caseManagement.review.summaryPlaceholder')}
                    className="w-full"
                />
            </div>
            <Modal.Footer>
                <div className="flex w-full justify-end gap-2">
                    <Button type="secondary" h={32} px={16} radius={99} disabled={submitting} onClick={onClose}>
                        {t('caseManagement.common.cancel')}
                    </Button>
                    <Button type="primary" h={32} px={16} radius={99} loading={submitting} onClick={() => void handleSubmit()}>
                        {t('caseManagement.review.closeSubmit')}
                    </Button>
                </div>
            </Modal.Footer>
        </Modal>
    );
}

/** 历史评审条目：点击展开，按需拉 detail 展示说明 / 结论统计 / 参与人（TC_M07_018）。 */
function HistoryReviewItem({ head }: { head: CaseReviewHead }) {
    const { t } = useTranslation();
    const [expanded, setExpanded] = useState(false);
    const detailQuery = useCaseReviewQuery(head.id, expanded);
    const detail = detailQuery.data;
    return (
        <div className="flex flex-col gap-1">
            <button
                type="button"
                aria-expanded={expanded}
                className="flex cursor-pointer items-center gap-2 rounded-[6px] border-0 bg-transparent px-1 py-1 text-left text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))] hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.04))]"
                onClick={() => setExpanded((value) => !value)}
            >
                <ChevronRight size={12} aria-hidden className={`shrink-0 transition-transform ${expanded ? 'rotate-90' : ''}`} />
                <Tag variant="status" tone={head.status === 'CLOSED' ? 'success' : 'muted'}>
                    {getReviewRunStatusLabel(head.status)}
                </Tag>
                <span className="tabular-nums">{formatCaseDateTime(head.created_at)}</span>
                <span className="min-w-0 flex-1 truncate">{t('caseManagement.review.statScope')} {head.scope_count}</span>
            </button>
            {expanded ? (
                <div className="ml-5 flex flex-col gap-1.5 rounded-[8px] bg-[var(--color-bg-secondary,rgba(0,0,0,0.03))] px-3 py-2 text-[12px]">
                    {head.description ? (
                        <div className="flex flex-col gap-0.5">
                            <span className="text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{t('caseManagement.review.historyDescriptionLabel')}</span>
                            <span className="whitespace-pre-wrap break-words text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{head.description}</span>
                        </div>
                    ) : null}
                    <div className="text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                        {t('caseManagement.review.historyConclusion', {
                            pass: head.pass_count,
                            needFix: head.need_fix_count,
                            question: head.question_count,
                            invalidated: head.invalidated_count,
                        })}
                    </div>
                    <div className="flex flex-col gap-0.5">
                        <span className="text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{t('caseManagement.review.historyParticipantsLabel')}</span>
                        {detailQuery.isLoading ? (
                            <SectionLoading height={48} />
                        ) : (detail?.participants.length ?? 0) === 0 ? (
                            <span className="text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{t('caseManagement.common.none')}</span>
                        ) : (
                            <div className="flex flex-wrap gap-1.5">
                                {(detail?.participants ?? []).map((participant) => (
                                    <span key={participant.user_id} className="inline-flex items-center gap-1 rounded-full bg-[var(--color-bg-tertiary,rgba(0,0,0,0.06))] px-2 py-0.5">
                                        <span>{participant.user_id}</span>
                                        <span className="text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{getParticipantProgressLabel(participant.progress)}</span>
                                    </span>
                                ))}
                            </div>
                        )}
                    </div>
                </div>
            ) : null}
        </div>
    );
}

export function CaseReviewPanel({ setId, active, casesById, selectedCaseId, selectedIsTemp, onReviewSettled, onLocateCase }: CaseReviewPanelProps) {
    const { t } = useTranslation();
    const queryClient = useQueryClient();
    const currentUserId = useCurrentUserStore((state) => state.user?.userId ?? '');

    const reviewsQuery = useCaseSetReviewsQuery(setId, active);
    const openReview = useMemo(
        () => (reviewsQuery.data ?? []).find((head) => head.status === 'OPEN'),
        [reviewsQuery.data],
    );
    const detailQuery = useCaseReviewQuery(openReview?.id, active);
    const detail = detailQuery.data;

    const [markTargetFromList, setMarkTargetFromList] = useState('');
    const [markFilter, setMarkFilter] = useState<ReviewMarkFilter>('ALL');
    const visibleScopeItems = useMemo(() => filterScopeItemsByMark(detail?.scope_items ?? [], markFilter), [detail, markFilter]);
    const markCounts = useMemo(() => {
        const counts: Record<ReviewMarkFilter, number> = { ALL: detail?.scope_items.length ?? 0, NEED_FIX: 0, QUESTION: 0, NONE: 0 };
        for (const item of detail?.scope_items ?? []) {
            if (item.mark_state === 'NEED_FIX' || item.mark_state === 'QUESTION' || item.mark_state === 'NONE') counts[item.mark_state] += 1;
        }
        return counts;
    }, [detail]);
    const [blocking, setBlocking] = useState(false);
    const [issueType, setIssueType] = useState('');
    const [comment, setComment] = useState('');
    const [marking, setMarking] = useState<CaseReviewMark | null>(null);
    const [commenting, setCommenting] = useState(false);
    const [closeOpen, setCloseOpen] = useState(false);
    const [withdrawing, setWithdrawing] = useState(false);
    const [markingDone, setMarkingDone] = useState(false);

    const refreshReviews = () => {
        void queryClient.invalidateQueries({ queryKey: caseQueryKeys.reviews(setId) });
        if (openReview) void queryClient.invalidateQueries({ queryKey: caseQueryKeys.review(openReview.id) });
    };

    const scopeCaseIds = useMemo(() => new Set((detail?.scope_items ?? []).map((item) => item.case_id)), [detail]);
    const markTarget = useMemo(() => {
        if (selectedCaseId && !selectedIsTemp && scopeCaseIds.has(selectedCaseId)) return selectedCaseId;
        if (markTargetFromList && scopeCaseIds.has(markTargetFromList)) return markTargetFromList;
        return '';
    }, [markTargetFromList, scopeCaseIds, selectedCaseId, selectedIsTemp]);

    // 评论列表（TC_M07_010）：选中用例时按 case_id 过滤，否则取全评审评论
    const commentsQuery = useCaseReviewCommentsQuery(openReview?.id, markTarget || undefined, active && Boolean(openReview));
    const comments = commentsQuery.data ?? [];

    // 快捷键 1 / 2 / 3 打标：评审 tab 打开时生效，输入框里和带修饰键时不触发，正在打标时不重复提交。
    // hooks 必须声明在下面的提前 return 之前（否则 hooks 数量随分支变化）；handleMark 定义在 return 之后，靠 ref 延迟绑定。
    const handleMarkRef = useRef<(mark: CaseReviewMark) => Promise<void>>(async () => undefined);
    const markingRef = useRef(marking);
    markingRef.current = marking;
    useEffect(() => {
        if (!active) return undefined;
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.metaKey || event.ctrlKey || event.altKey || isTextEntry(event.target)) return;
            const mark = REVIEW_MARK_SHORTCUTS[event.key];
            if (!mark || markingRef.current !== null) return;
            event.preventDefault();
            void handleMarkRef.current(mark);
        };
        window.addEventListener('keydown', onKeyDown);
        return () => window.removeEventListener('keydown', onKeyDown);
    }, [active]);

    if (!active) return null;
    if (reviewsQuery.isLoading) return <SectionLoading height={160} />;

    if (!openReview) {
        return (
            <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
                {/* 发起成功后同时刷新评审列表（切到进行中视图）与 graph（节点角标显示 IN_REVIEW，TC_M05_002/M07_001） */}
                <CreateReviewForm
                    setId={setId}
                    casesById={casesById}
                    onCreated={() => {
                        refreshReviews();
                        onReviewSettled();
                    }}
                />
                {(reviewsQuery.data ?? []).length > 0 ? (
                    <div className="flex flex-col gap-1 border-0 border-t border-solid border-[var(--color-line-divider-strong,var(--app-border))] px-5 py-3">
                        <div className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                            {t('caseManagement.review.historyTitle')}
                        </div>
                        {(reviewsQuery.data ?? []).map((head) => (
                            <HistoryReviewItem key={head.id} head={head} />
                        ))}
                    </div>
                ) : null}
            </div>
        );
    }

    if (!detail) return <SectionLoading height={160} />;

    const head = detail.head;
    const selfParticipant = detail.participants.find((participant) => participant.user_id === currentUserId);
    const isOwner = head.owner_id === currentUserId || head.created_by === currentUserId;

    const handleMark = async (mark: CaseReviewMark) => {
        if (!markTarget) {
            showNotification({ type: 'warning', message: t('caseManagement.review.markTargetEmpty') });
            return;
        }
        setMarking(mark);
        try {
            await markCaseReview(head.id, {
                case_id: markTarget,
                mark,
                issue_type: mark === 'NEED_FIX' ? issueType || undefined : undefined,
                blocking: mark === 'NEED_FIX' ? blocking : undefined,
            });
            showNotification({ type: 'success', message: t('caseManagement.review.markSuccess') });
            // 只刷评审详情：页面按本轮标记就地改节点角标、推导页头状态，不刷图谱（刷了会重建画布、分组折回去）
            refreshReviews();
            // 打完自动跳到下一条未标记的用例（按列表顺序回绕），列表与画布同步定位；全标完就停在原地
            const next = nextUnmarkedCaseId(visibleScopeItems, markTarget);
            if (next) {
                setMarkTargetFromList(next);
                onLocateCase?.(next);
            }
        } catch (error) {
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
        } finally {
            setMarking(null);
        }
    };

    handleMarkRef.current = handleMark;

    const handleComment = async () => {
        const content = comment.trim();
        if (!markTarget || !content) {
            showNotification({ type: 'warning', message: t('caseManagement.review.markTargetEmpty') });
            return;
        }
        setCommenting(true);
        try {
            await commentCaseReview(head.id, { case_id: markTarget, content });
            setComment('');
            // 重新拉取评论列表（覆盖该评审的所有 case_id 过滤变体）
            void queryClient.invalidateQueries({ queryKey: ['case-review-comments', head.id] });
            showNotification({ type: 'success', message: t('caseManagement.review.commentSuccess') });
        } catch (error) {
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
        } finally {
            setCommenting(false);
        }
    };

    const handleWithdraw = async () => {
        setWithdrawing(true);
        try {
            await withdrawCaseReview(head.id);
            showNotification({ type: 'success', message: t('caseManagement.review.withdrawSuccess') });
            refreshReviews();
            onReviewSettled();
        } catch (error) {
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
        } finally {
            setWithdrawing(false);
        }
    };

    const handleDone = async () => {
        setMarkingDone(true);
        try {
            await markCaseReviewParticipantDone(head.id, currentUserId);
            showNotification({ type: 'success', message: t('caseManagement.review.doneSuccess') });
            refreshReviews();
        } catch (error) {
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
        } finally {
            setMarkingDone(false);
        }
    };

    return (
        <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-5 py-4">
            <div className="flex flex-wrap items-center gap-2">
                <Tag variant="status" tone="warning">{getReviewRunStatusLabel(head.status)}</Tag>
                <span className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                    {t('caseManagement.review.ownerLabel')}：{head.owner_id}
                </span>
                {/* 通过规则（TC_M07_006） */}
                <span className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                    {t('caseManagement.review.passRuleLabel')}：
                    {head.pass_rule === 'REQUIRED_ALL' ? t('caseManagement.review.passRuleRequiredAll') : t('caseManagement.review.passRuleOwnerDecide')}
                </span>
                {head.due_at ? (
                    <span className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                        {t('caseManagement.review.dueLabel', { time: formatCaseDateTime(head.due_at) })}
                    </span>
                ) : null}
            </div>
            {/* 评审说明（TC_M07_001） */}
            {head.description ? (
                <div className="whitespace-pre-wrap break-words rounded-[8px] bg-[var(--color-bg-secondary,rgba(0,0,0,0.04))] px-3 py-2 text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                    {head.description}
                </div>
            ) : null}
            <div className="grid grid-cols-5 gap-2">
                <StatCell label={t('caseManagement.review.statScope')} value={head.scope_count} />
                <StatCell label={t('caseManagement.review.statPass')} value={head.pass_count} />
                <StatCell label={t('caseManagement.review.statNeedFix')} value={head.need_fix_count} />
                <StatCell label={t('caseManagement.review.statQuestion')} value={head.question_count} />
                <StatCell label={t('caseManagement.review.statInvalidated')} value={head.invalidated_count} />
            </div>

            <div className="flex flex-col gap-1">
                <div className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                    {t('caseManagement.review.participantsLabel')}
                </div>
                <div className="flex flex-wrap gap-1.5">
                    {detail.participants.length === 0 ? (
                        <span className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{t('caseManagement.common.none')}</span>
                    ) : detail.participants.map((participant) => (
                        <span key={participant.user_id} className="inline-flex items-center gap-1 rounded-full bg-[var(--color-bg-secondary,rgba(0,0,0,0.04))] px-2 py-0.5 text-[12px]">
                            <span>{participant.user_id}</span>
                            {participant.required ? (
                                <span className="text-[var(--color-function-warning,#f79009)]">{t('caseManagement.review.participantRequired')}</span>
                            ) : null}
                            <span className="text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{getParticipantProgressLabel(participant.progress)}</span>
                        </span>
                    ))}
                </div>
            </div>

            <div className="flex min-h-0 flex-col gap-1">
                <div className="flex items-center justify-between gap-2">
                    <div className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                        {t('caseManagement.review.scopeListTitle')}
                    </div>
                    {/* 按标记筛选：找「待修复 / 疑问 / 未标记」的用例；点列表项同时在画布定位节点 */}
                    <div className="flex items-center gap-1" role="group" aria-label={t('caseManagement.review.markFilterLabel')}>
                        {REVIEW_MARK_FILTERS.map((key) => (
                            <button
                                key={key}
                                type="button"
                                aria-pressed={markFilter === key}
                                className={`cursor-pointer rounded-full border-0 px-2 py-0.5 text-[12px] ${markFilter === key
                                    ? 'bg-[var(--color-bg-tertiary,rgba(0,0,0,0.08))] text-[var(--color-text-text-primary,var(--app-text))]'
                                    : 'bg-transparent text-[var(--color-text-text-secondary,var(--app-text-secondary))] hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.04))]'}`}
                                onClick={() => setMarkFilter(key)}
                            >
                                {key === 'ALL' ? t('caseManagement.review.markFilterAll') : getReviewMarkLabel(key)} {markCounts[key]}
                            </button>
                        ))}
                    </div>
                </div>
                <div className="flex max-h-[280px] flex-col gap-0.5 overflow-y-auto rounded-[8px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] p-1">
                    {visibleScopeItems.length === 0 ? (
                        <EmptyState variant="compact" label={detail.scope_items.length === 0 ? undefined : t('caseManagement.review.markFilterEmpty')} />
                    ) : visibleScopeItems.map((item) => {
                        const markStyle = getReviewMarkTag(item.mark_state);
                        const isTarget = markTarget === item.case_id;
                        return (
                            <button
                                key={item.case_id}
                                type="button"
                                className={`flex cursor-pointer items-center gap-2 rounded-[6px] border-0 bg-transparent px-2 py-1.5 text-left hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.04))] ${isTarget ? 'bg-[var(--color-bg-secondary,rgba(0,0,0,0.06))]' : ''}`}
                                onClick={() => {
                                    setMarkTargetFromList(item.case_id);
                                    onLocateCase?.(item.case_id);
                                }}
                            >
                                <span className="min-w-0 flex-1 truncate text-[13px] text-[var(--color-text-text-primary,var(--app-text))]" title={caseLabel(item.case_id, casesById)}>
                                    {caseLabel(item.case_id, casesById)}
                                </span>
                                {!item.current_hash_matches ? (
                                    <Tag variant="status" tone="warning">{t('caseManagement.review.changedBadge')}</Tag>
                                ) : null}
                                {item.deprecated_flag ? (
                                    <Tag variant="status" tone="muted">{t('caseManagement.enums.lifecycle.DEPRECATED')}</Tag>
                                ) : null}
                                {item.blocking ? (
                                    <Tag variant="priority" tone="p0">{t('caseManagement.review.blocking')}</Tag>
                                ) : null}
                                {/* 悬停说明该标记在脑图节点上对应的角标颜色 */}
                                <Tooltip label={t(`caseManagement.review.markHint.${item.mark_state}`)}>
                                    <span className="inline-flex">
                                        <Tag variant={markStyle.variant} tone={markStyle.tone}>{getReviewMarkLabel(item.mark_state)}</Tag>
                                    </span>
                                </Tooltip>
                            </button>
                        );
                    })}
                </div>
            </div>

            <div className="flex flex-col gap-2 rounded-[8px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] p-3">
                <div className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                    {t('caseManagement.review.markTargetLabel')}：
                    {markTarget
                        ? <span className="text-[var(--color-text-text-primary,var(--app-text))]">{caseLabel(markTarget, casesById)}</span>
                        : selectedIsTemp
                            ? t('caseManagement.review.markTempUnsupported')
                            : t('caseManagement.review.markTargetEmpty')}
                </div>
                <div className="flex flex-wrap items-center gap-2">
                    <Button type="secondary" size="xs" h={26} px={12} radius={99} loading={marking === 'PASS'} disabled={!markTarget || marking !== null} onClick={() => void handleMark('PASS')}>
                        {getReviewMarkLabel('PASS')}
                    </Button>
                    <Button type="secondary" size="xs" h={26} px={12} radius={99} loading={marking === 'NEED_FIX'} disabled={!markTarget || marking !== null} onClick={() => void handleMark('NEED_FIX')}>
                        {getReviewMarkLabel('NEED_FIX')}
                    </Button>
                    <Button type="secondary" size="xs" h={26} px={12} radius={99} loading={marking === 'QUESTION'} disabled={!markTarget || marking !== null} onClick={() => void handleMark('QUESTION')}>
                        {getReviewMarkLabel('QUESTION')}
                    </Button>
                    <span className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{t('caseManagement.review.markShortcutHint')}</span>
                </div>
                {/* 待修复附加项（TC_M07_009）：问题类型 + 正常尺寸的阻断开关 */}
                <div className="flex flex-wrap items-center gap-3">
                    <Select
                        size="xs"
                        data={REVIEW_ISSUE_TYPES.map((value) => ({ value, label: t(`caseManagement.review.issueTypes.${value}`) }))}
                        value={issueType || null}
                        onChange={(value: string | null) => setIssueType(value ?? '')}
                        placeholder={t('caseManagement.review.issueTypePlaceholder')}
                        className="w-[180px]"
                        clearable
                    />
                    {/* 不要传字符串 size：Gate Checkbox 把 size 原样写入 --gui-checkbox-size，
                        "sm"/"xs" 不是合法 CSS 长度 → 方框坍缩成 2px（TC_M07_009）。省略即用 16px 基准。 */}
                    <Checkbox
                        checked={blocking}
                        onChange={(event) => setBlocking(event.currentTarget.checked)}
                        label={t('caseManagement.review.blocking')}
                    />
                </div>
                <div className="flex items-end gap-2">
                    <Textarea
                        value={comment}
                        autosize
                        minRows={1}
                        maxRows={4}
                        onChange={(event) => setComment(event.currentTarget.value)}
                        placeholder={t('caseManagement.review.commentPlaceholder')}
                        className="min-w-0 flex-1"
                    />
                    <Button type="secondary" size="xs" h={28} px={12} radius={99} loading={commenting} disabled={!markTarget || !comment.trim()} onClick={() => void handleComment()}>
                        {t('caseManagement.review.commentSubmit')}
                    </Button>
                </div>
                {comments.length > 0 ? (
                    <div className="flex flex-col gap-1.5 border-0 border-t border-solid border-[var(--color-line-divider-strong,var(--app-border))] pt-2">
                        <div className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                            {t('caseManagement.review.commentsTitle')}
                        </div>
                        {comments.map((item) => (
                            <div key={item.id} className="flex flex-col gap-0.5 text-[12px]">
                                <div className="flex items-center gap-2 text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                    <span className="truncate">{item.created_by_name || item.created_by || t('caseManagement.common.none')}</span>
                                    {/* 选中用例已按 case_id 过滤；未过滤时标注所属用例 */}
                                    {!markTarget ? (
                                        <span className="min-w-0 flex-1 truncate" title={caseLabel(item.case_id, casesById)}>· {caseLabel(item.case_id, casesById)}</span>
                                    ) : null}
                                    <span className="ml-auto shrink-0 tabular-nums">{formatCaseDateTime(item.created_at)}</span>
                                </div>
                                <span className="whitespace-pre-wrap break-words text-[var(--color-text-text-primary,var(--app-text))]">{item.content}</span>
                            </div>
                        ))}
                    </div>
                ) : null}
            </div>

            <div className="flex flex-wrap items-center gap-2">
                {selfParticipant && selfParticipant.progress !== 'DONE' && selfParticipant.progress !== 'WAIVED' ? (
                    <Button type="secondary" size="xs" h={28} px={14} radius={99} loading={markingDone} onClick={() => void handleDone()}>
                        {t('caseManagement.review.meDone')}
                    </Button>
                ) : null}
                <div className="ml-auto flex items-center gap-2">
                    {isOwner ? (
                        <Button type="secondary" size="xs" h={28} px={14} radius={99} loading={withdrawing} onClick={() => void handleWithdraw()}>
                            {t('caseManagement.review.withdraw')}
                        </Button>
                    ) : null}
                    <Button type="primary" size="xs" h={28} px={14} radius={99} onClick={() => setCloseOpen(true)}>
                        {t('caseManagement.review.close')}
                    </Button>
                </div>
            </div>

            <CloseReviewDialog
                detail={detail}
                casesById={casesById}
                open={closeOpen}
                onClose={() => setCloseOpen(false)}
                onClosed={() => {
                    refreshReviews();
                    onReviewSettled();
                }}
            />
        </div>
    );
}
