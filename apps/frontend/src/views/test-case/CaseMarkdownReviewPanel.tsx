import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useQueryClient } from '@tanstack/react-query';
import { Button, Modal, Textarea, showNotification } from '@gate/gate-ui';
import { SectionLoading, Tag } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import { getApiErrorCode } from '@/utils/request';
import {
    caseQueryKeys,
    reviewCaseMarkdown,
    useCaseMarkdownReviewsQuery,
    type CaseEffectiveReviewStatus,
    type CaseMarkdownReviewDecision,
} from '@/api/testCase';
import { NONE_FILTER_VALUE, type FilterOption } from './caseFilters';
import { isTextEntry } from './CaseReviewPanel';
import { CASE_STATUS_MENU } from './markdownFields';
import { getCaseErrorMessage, getReviewStatusLabel, getReviewStatusTag } from './enums';
import { formatCaseDateTime } from './format';

/**
 * md 集合抽屉的「评审」tab（2026-11-25 决议）：逐条评审照 qc-infra 右键「标用例状态」写进正文，这里按状态汇总条数
 * （点一下在脑图上筛出对应用例），选中的用例可直接在这里标状态（按钮或 1–5 快捷键，与右键菜单同一个动作），
 * 再给整份集合下结论「评审通过 / 需修改」。能看到集合的人都能点，结论对应当前已保存的版本，
 * 后端记下谁点的；内容改动后「已通过」自动退回「未评审」。
 * 2026-12-02 决议：「评审通过」时后端把还没标状态的用例写上「通过」并落成新版本，结论记在新版本上；
 * 标了不通过 / 存疑等其它状态的不动。点之前在确认框里说明会标多少条、哪些保持不变。
 */

/** 评审 tab 的当前用例：脑图上选中的用例（选中步骤等字段节点时归到所属用例） */
export interface CaseMarkdownReviewTarget {
    /** md 里写的用例编号；新建未保存的用例没有 */
    externalId?: string;
    title: string;
    /** 当前状态名（含未保存修改），没标为空串 */
    status: string;
}

interface CaseMarkdownReviewPanelProps {
    setId: string;
    active: boolean;
    /** 当前 md 版本：结论按这一版给（base_version） */
    markdownVersion: number;
    reviewStatus: CaseEffectiveReviewStatus;
    /** 筛选条的状态档（含「未标」），按当前图谱计数 */
    statusOptions: FilterOption[];
    selectedStatus: ReadonlySet<string>;
    onToggleStatus: (value: string) => void;
    /** 脑图上未保存的改动数：有改动时不能给结论 */
    unsavedCount: number;
    /** 没选中用例（或看 md 原文时）为 null */
    currentCase: CaseMarkdownReviewTarget | null;
    /** 给当前用例标状态（null = 删除状态）：与右键「🏷 标用例状态…」同一个动作，记入待保存修改 */
    onSetStatus: (name: string | null) => void;
}

/** 点「评审通过」时要提醒「保持原状态」的档：不通过、存疑（没标的会被标为通过，另行说明） */
const KEEP_STATUS_VALUES = ['不通过', '存疑'];

/** 评审 tab 打开时的标状态快捷键：1–5 依次对应 通过 / 不通过 / 存疑 / 挂起 / 作废 */
const STATUS_SHORTCUTS: Record<string, string> = Object.fromEntries(CASE_STATUS_MENU.map((def, index) => [String(index + 1), def.name]));

const MUTED_TEXT = 'text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]';

/** 状态档按钮（筛选与标状态共用）：按下态加深底色 */
function chipClass(pressed: boolean): string {
    return `cursor-pointer rounded-full border-0 px-2.5 py-0.5 text-[12px] disabled:cursor-not-allowed disabled:opacity-50 ${pressed
        ? 'bg-[var(--color-bg-tertiary,rgba(0,0,0,0.08))] font-medium text-[var(--color-text-text-primary,var(--app-text))]'
        : 'bg-[var(--color-bg-secondary,rgba(0,0,0,0.04))] text-[var(--color-text-text-secondary,var(--app-text-secondary))] hover:bg-[var(--color-bg-tertiary,rgba(0,0,0,0.08))]'}`;
}

export function CaseMarkdownReviewPanel({
    setId,
    active,
    markdownVersion,
    reviewStatus,
    statusOptions,
    selectedStatus,
    onToggleStatus,
    unsavedCount,
    currentCase,
    onSetStatus,
}: CaseMarkdownReviewPanelProps) {
    const { t } = useTranslation();
    const queryClient = useQueryClient();
    const reviewsQuery = useCaseMarkdownReviewsQuery(setId, active);
    const [note, setNote] = useState('');
    const [submitting, setSubmitting] = useState<CaseMarkdownReviewDecision | null>(null);
    const [confirmOpen, setConfirmOpen] = useState(false);
    const statusTag = getReviewStatusTag(reviewStatus);
    const unmarkedCount = statusOptions.find((option) => option.value === NONE_FILTER_VALUE)?.count ?? 0;
    const kept = statusOptions.filter((option) => KEEP_STATUS_VALUES.includes(option.value) && option.count > 0);
    const blocked = unsavedCount > 0;
    const reviews = reviewsQuery.data ?? [];

    // 快捷键 1–5 标状态（照普通集合评审 tab 的 1/2/3）：评审 tab 打开时生效，输入框里（含脑图行内编辑）和带修饰键时不触发
    const setStatusRef = useRef<(name: string) => void>(() => undefined);
    setStatusRef.current = (name) => {
        if (!currentCase) {
            showNotification({ type: 'warning', message: t('caseManagement.markdownReview.pickCase') });
            return;
        }
        onSetStatus(name);
    };
    useEffect(() => {
        if (!active) return undefined;
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.metaKey || event.ctrlKey || event.altKey || isTextEntry(event.target)) return;
            const name = STATUS_SHORTCUTS[event.key];
            if (!name) return;
            event.preventDefault();
            setStatusRef.current(name);
        };
        window.addEventListener('keydown', onKeyDown);
        return () => window.removeEventListener('keydown', onKeyDown);
    }, [active]);

    const submit = async (decision: CaseMarkdownReviewDecision) => {
        setSubmitting(decision);
        try {
            const result = await reviewCaseMarkdown(setId, { base_version: markdownVersion, decision, note: note.trim() || undefined });
            showNotification({
                type: 'success',
                message: t(result.marked_count > 0 ? 'caseManagement.markdownReview.successMarked' : 'caseManagement.markdownReview.success', {
                    decision: t(`caseManagement.markdownReview.decision.${decision}`),
                    version: result.review.markdown_version,
                    count: result.marked_count,
                }),
            });
            setNote('');
            setConfirmOpen(false);
            void queryClient.invalidateQueries({ queryKey: ['case-set-graph', setId] });
            void queryClient.invalidateQueries({ queryKey: caseQueryKeys.versions(setId) });
            void queryClient.invalidateQueries({ queryKey: ['case-sets'] });
        } catch (error) {
            const message = getApiErrorCode(error) === 'CASE_MARKDOWN_VERSION_CONFLICT'
                ? t('caseManagement.markdownReview.conflict')
                : getCaseErrorMessage(error);
            showNotification({ type: 'error', message });
        } finally {
            setSubmitting(null);
        }
    };

    const handleApprove = () => {
        if (unmarkedCount > 0 || kept.length > 0) {
            setConfirmOpen(true);
            return;
        }
        void submit('APPROVED');
    };

    return (
        <div className="flex min-h-0 flex-1 flex-col gap-5 overflow-y-auto px-5 py-4">
            <div className="flex flex-col gap-2">
                <div className={MUTED_TEXT}>{t('caseManagement.markdownReview.statusTitle')}</div>
                {statusOptions.length === 0 ? (
                    <EmptyState variant="compact" label={t('caseManagement.markdownReview.noCases')} />
                ) : (
                    <div className="flex flex-wrap gap-1.5" role="group" aria-label={t('caseManagement.markdownReview.statusTitle')}>
                        {statusOptions.map((option) => {
                            const pressed = selectedStatus.has(option.value);
                            return (
                                <button
                                    key={option.value}
                                    type="button"
                                    aria-pressed={pressed}
                                    className={chipClass(pressed)}
                                    onClick={() => onToggleStatus(option.value)}
                                >
                                    {option.label} <span className="tabular-nums">{option.count}</span>
                                </button>
                            );
                        })}
                    </div>
                )}
                <div className={MUTED_TEXT}>{t('caseManagement.markdownReview.statusHint')}</div>
            </div>

            <div className="flex flex-col gap-2 rounded-[8px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] p-3">
                <div className={`${MUTED_TEXT} break-words`}>
                    {t('caseManagement.markdownReview.currentTitle')}：
                    {currentCase
                        ? <span className="text-[var(--color-text-text-primary,var(--app-text))]">{[currentCase.externalId, currentCase.title].filter(Boolean).join(' ')}</span>
                        : t('caseManagement.markdownReview.pickCase')}
                </div>
                <div className="flex flex-wrap gap-1.5" role="group" aria-label={t('caseManagement.markdownReview.currentTitle')}>
                    {CASE_STATUS_MENU.map((def) => {
                        const pressed = currentCase?.status === def.name;
                        return (
                            <button key={def.name} type="button" aria-pressed={pressed} disabled={!currentCase} className={chipClass(pressed)} onClick={() => onSetStatus(def.name)}>
                                {def.icon} {def.name}
                            </button>
                        );
                    })}
                    <button type="button" disabled={!currentCase?.status} className={chipClass(false)} onClick={() => onSetStatus(null)}>
                        🗑️ {t('caseManagement.markdown.statusClear')}
                    </button>
                </div>
                <div className={MUTED_TEXT}>{t('caseManagement.markdownReview.markHint')}</div>
            </div>

            <div className="flex flex-col gap-2">
                <div className="flex items-center gap-2">
                    <span className={MUTED_TEXT}>{t('caseManagement.markdownReview.conclusionTitle')}</span>
                    <Tag variant={statusTag.variant} tone={statusTag.tone}>{getReviewStatusLabel(reviewStatus)}</Tag>
                </div>
                <Textarea
                    value={note}
                    autosize
                    minRows={2}
                    maxRows={4}
                    maxLength={500}
                    onChange={(event) => setNote(event.currentTarget.value)}
                    placeholder={t('caseManagement.markdownReview.notePlaceholder')}
                    className="w-full"
                />
                <div className="flex items-center gap-2">
                    <Button type="primary" size="xs" h={28} px={12} radius={99} disabled={blocked || submitting !== null} loading={submitting === 'APPROVED'} onClick={handleApprove}>
                        {t('caseManagement.markdownReview.approve')}
                    </Button>
                    <Button type="secondary" size="xs" h={28} px={12} radius={99} disabled={blocked || submitting !== null} loading={submitting === 'NEED_FIX'} onClick={() => void submit('NEED_FIX')}>
                        {t('caseManagement.markdownReview.needFix')}
                    </Button>
                </div>
                {blocked ? (
                    <div className="text-[12px] text-[var(--color-function-warning,#f79009)]">{t('caseManagement.markdownReview.unsavedBlocked')}</div>
                ) : null}
                <div className={MUTED_TEXT}>{t('caseManagement.markdownReview.resetHint')}</div>
            </div>

            <div className="flex flex-col gap-2">
                <div className={MUTED_TEXT}>{t('caseManagement.markdownReview.historyTitle')}</div>
                {reviewsQuery.isLoading ? (
                    <SectionLoading height={64} />
                ) : reviews.length === 0 ? (
                    <EmptyState variant="compact" label={t('caseManagement.markdownReview.historyEmpty')} />
                ) : (
                    <ul className="m-0 flex list-none flex-col gap-1.5 p-0">
                        {reviews.map((item) => {
                            const tag = getReviewStatusTag(item.decision);
                            return (
                                <li key={item.id} className="flex flex-col gap-1 rounded-[8px] bg-[var(--color-bg-secondary,rgba(0,0,0,0.04))] px-3 py-2">
                                    <div className="flex flex-wrap items-center gap-2">
                                        <Tag variant={tag.variant} tone={tag.tone}>{t(`caseManagement.markdownReview.decision.${item.decision}`)}</Tag>
                                        <span className="text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                                            {t('caseManagement.markdownReview.historyMeta', {
                                                name: item.created_by_name || item.created_by,
                                                version: item.markdown_version,
                                                time: formatCaseDateTime(item.created_at),
                                            })}
                                        </span>
                                    </div>
                                    {item.note ? (
                                        <div className="whitespace-pre-wrap break-words text-[12px] text-[var(--color-text-text-primary,var(--app-text))]">{item.note}</div>
                                    ) : null}
                                </li>
                            );
                        })}
                    </ul>
                )}
            </div>

            <Modal
                opened={confirmOpen}
                title={t('caseManagement.markdownReview.confirmTitle')}
                onClose={() => setConfirmOpen(false)}
                closeOnClickOutside={submitting === null}
                closeOnEscape={submitting === null}
                type="sm"
            >
                <div className="flex flex-col gap-1 px-1 py-2 text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                    {unmarkedCount > 0 ? <div>{t('caseManagement.markdownReview.confirmMark', { count: unmarkedCount })}</div> : null}
                    {kept.length > 0 ? (
                        <div>
                            {t('caseManagement.markdownReview.confirmKeep', {
                                summary: kept.map((option) => t('caseManagement.markdownReview.confirmItem', { label: option.label, count: option.count })).join('、'),
                            })}
                        </div>
                    ) : null}
                    <div>{t('caseManagement.markdownReview.confirmAsk')}</div>
                </div>
                <Modal.Footer>
                    <div className="flex w-full justify-end gap-2">
                        <Button type="secondary" h={32} px={16} radius={99} disabled={submitting !== null} onClick={() => setConfirmOpen(false)}>
                            {t('caseManagement.common.cancel')}
                        </Button>
                        <Button type="primary" h={32} px={16} radius={99} loading={submitting === 'APPROVED'} onClick={() => void submit('APPROVED')}>
                            {t('caseManagement.markdownReview.confirmSubmit')}
                        </Button>
                    </div>
                </Modal.Footer>
            </Modal>
        </div>
    );
}
