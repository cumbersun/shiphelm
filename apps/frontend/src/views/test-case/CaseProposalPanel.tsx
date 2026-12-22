import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useQueryClient } from '@tanstack/react-query';
import { ChevronLeft, ChevronRight } from 'lucide-react';
import { Button, Checkbox, showNotification } from '@gate/gate-ui';
import { SectionLoading, Tag } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import {
    acceptCaseProposal,
    caseQueryKeys,
    rejectCaseProposal,
    revertCaseProposalItem,
    useCaseProposalQuery,
    useCaseSetProposalsQuery,
    type CaseCommitConflictItem,
    type CaseGraphCase,
    type CaseProposalItem,
} from '@/api/testCase';
import {
    getCaseErrorMessage,
    getCommitConflictKindLabel,
    getDraftOpLabel,
    getProposalItemStateLabel,
    getProposalItemStateTag,
    getProposalStatusLabel,
    getProposalStatusTag,
} from './enums';
import { formatCaseDateTime } from './format';

/**
 * RightDrawer「提案」tab：列表（状态徽标 + pending 数）→ 明细（逐条 op/标题/状态，
 * 勾选或整体接受/拒绝；CONFLICT 条目展示 merge 冲突；MERGED 条目提供撤销）。
 */

interface CaseProposalPanelProps {
    setId: string;
    active: boolean;
    casesById: Map<string, CaseGraphCase>;
    /** 接受/拒绝/撤销改变工作副本后，由页面刷新 graph 并重建画布 */
    onDecided: () => void;
}

function itemTitle(item: CaseProposalItem, casesById: Map<string, CaseGraphCase>): string {
    const contentTitle = item.content && typeof item.content === 'object' ? (item.content as { title?: string }).title : undefined;
    if (contentTitle) return contentTitle;
    if (item.case_id) {
        const caseItem = casesById.get(item.case_id);
        if (caseItem) return `#${caseItem.display_no} ${caseItem.data.title}`;
        return item.case_id;
    }
    return item.external_id ?? `#${item.idx}`;
}

export function CaseProposalPanel({ setId, active, casesById, onDecided }: CaseProposalPanelProps) {
    const { t } = useTranslation();
    const queryClient = useQueryClient();
    const [openProposalId, setOpenProposalId] = useState('');
    const [selectedIdxs, setSelectedIdxs] = useState<Set<number>>(new Set());
    const [pendingAction, setPendingAction] = useState<'accept' | 'reject' | 'revert' | null>(null);
    const [lastConflicts, setLastConflicts] = useState<CaseCommitConflictItem[]>([]);

    const proposalsQuery = useCaseSetProposalsQuery(setId, active);
    const detailQuery = useCaseProposalQuery(openProposalId || undefined, active);
    const detail = detailQuery.data;

    const conflictsByCaseId = useMemo(() => {
        const map = new Map<string, CaseCommitConflictItem[]>();
        for (const conflict of lastConflicts) {
            const list = map.get(conflict.case_id) ?? [];
            list.push(conflict);
            map.set(conflict.case_id, list);
        }
        return map;
    }, [lastConflicts]);

    if (!active) return null;

    const refresh = (changedWorkingCopy: boolean) => {
        void queryClient.invalidateQueries({ queryKey: caseQueryKeys.proposals(setId) });
        if (openProposalId) void queryClient.invalidateQueries({ queryKey: caseQueryKeys.proposal(openProposalId) });
        if (changedWorkingCopy) onDecided();
    };

    const decide = async (kind: 'accept' | 'reject', idxs?: number[]) => {
        if (!openProposalId) return;
        setPendingAction(kind);
        try {
            const action = kind === 'accept' ? acceptCaseProposal : rejectCaseProposal;
            const result = await action(openProposalId, idxs?.length ? { item_idxs: idxs } : {});
            setSelectedIdxs(new Set());
            setLastConflicts(result.conflicts ?? []);
            if (result.conflicts?.length) {
                showNotification({ type: 'warning', message: t('caseManagement.proposal.decideConflicts', { count: result.conflicts.length }) });
            } else {
                showNotification({
                    type: 'success',
                    message: kind === 'accept' ? t('caseManagement.proposal.acceptSuccess') : t('caseManagement.proposal.rejectSuccess'),
                });
            }
            refresh(kind === 'accept');
        } catch (error) {
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
        } finally {
            setPendingAction(null);
        }
    };

    const revert = async (idx: number) => {
        if (!openProposalId) return;
        setPendingAction('revert');
        try {
            const result = await revertCaseProposalItem(openProposalId, idx);
            setLastConflicts(result.conflicts ?? []);
            if (result.conflicts?.length) {
                showNotification({ type: 'warning', message: t('caseManagement.proposal.decideConflicts', { count: result.conflicts.length }) });
            } else {
                showNotification({ type: 'success', message: t('caseManagement.proposal.revertSuccess') });
            }
            refresh(true);
        } catch (error) {
            showNotification({ type: 'error', message: getCaseErrorMessage(error) });
        } finally {
            setPendingAction(null);
        }
    };

    // ===== 列表视图 =====
    if (!openProposalId) {
        if (proposalsQuery.isLoading) return <SectionLoading height={160} />;
        const proposals = proposalsQuery.data ?? [];
        return (
            <div className="flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto px-5 py-4">
                <div className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                    {t('caseManagement.proposal.listTitle')}
                </div>
                {proposals.length === 0 ? (
                    <EmptyState label={t('caseManagement.proposal.empty')} />
                ) : proposals.map((head) => {
                    const statusStyle = getProposalStatusTag(head.status);
                    return (
                        <button
                            key={head.id}
                            type="button"
                            className="flex cursor-pointer items-center gap-2 rounded-[8px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-transparent px-3 py-2 text-left hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.04))]"
                            onClick={() => {
                                setOpenProposalId(head.id);
                                setSelectedIdxs(new Set());
                                setLastConflicts([]);
                            }}
                        >
                            <Tag variant={statusStyle.variant} tone={statusStyle.tone}>{getProposalStatusLabel(head.status)}</Tag>
                            <span className="min-w-0 flex-1 truncate text-[13px] text-[var(--color-text-text-primary,var(--app-text))]" title={head.request_id}>
                                {t('caseManagement.proposal.requestId', { id: head.request_id })}
                            </span>
                            {head.pending_count > 0 ? (
                                <span className="text-[12px] text-[var(--color-function-warning,#f79009)]">
                                    {t('caseManagement.proposal.pendingCount', { count: head.pending_count })}
                                </span>
                            ) : (
                                <span className="text-[12px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                    {t('caseManagement.proposal.itemCount', { count: head.item_count })}
                                </span>
                            )}
                            <span className="text-[12px] tabular-nums text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                                {formatCaseDateTime(head.created_at)}
                            </span>
                            <ChevronRight size={14} className="shrink-0 text-[var(--color-text-text-tertiary,var(--app-text-muted))]" aria-hidden />
                        </button>
                    );
                })}
            </div>
        );
    }

    // ===== 明细视图 =====
    if (!detail) return <SectionLoading height={160} />;
    const head = detail.head;
    const statusStyle = getProposalStatusTag(head.status);
    const pendingItems = detail.items.filter((item) => item.item_state === 'PENDING');
    const decidable = head.status === 'PENDING' || head.status === 'PARTIAL';
    const selectedList = [...selectedIdxs];

    return (
        <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-5 py-4">
            <div className="flex items-center gap-2">
                <button
                    type="button"
                    aria-label={t('caseManagement.proposal.back')}
                    className="flex size-[24px] shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 text-[var(--color-text-text-secondary,var(--app-text-muted))] hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.05))]"
                    onClick={() => setOpenProposalId('')}
                >
                    <ChevronLeft size={14} aria-hidden />
                </button>
                <Tag variant={statusStyle.variant} tone={statusStyle.tone}>{getProposalStatusLabel(head.status)}</Tag>
                <span className="min-w-0 flex-1 truncate text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">
                    {t('caseManagement.proposal.requestId', { id: head.request_id })}
                </span>
                <span className="text-[12px] tabular-nums text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                    {formatCaseDateTime(head.created_at)}
                </span>
            </div>

            <div className="flex flex-col gap-1 rounded-[8px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] p-1">
                {detail.items.length === 0 ? (
                    <EmptyState variant="compact" />
                ) : detail.items.map((item) => {
                    const stateStyle = getProposalItemStateTag(item.item_state);
                    const conflicts = item.case_id ? conflictsByCaseId.get(item.case_id) : undefined;
                    return (
                        <div key={item.idx} className="flex flex-col gap-1 rounded-[6px] px-2 py-1.5 hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.03))]">
                            <div className="flex items-center gap-2">
                                {decidable && item.item_state === 'PENDING' ? (
                                    <Checkbox
                                        checked={selectedIdxs.has(item.idx)}
                                        onChange={(event) => {
                                            setSelectedIdxs((prev) => {
                                                const next = new Set(prev);
                                                if (event.currentTarget.checked) next.add(item.idx);
                                                else next.delete(item.idx);
                                                return next;
                                            });
                                        }}
                                        aria-label={`#${item.idx}`}
                                    />
                                ) : null}
                                <Tag variant="category" tone="indigo">{getDraftOpLabel(item.op)}</Tag>
                                <span className="min-w-0 flex-1 truncate text-[13px] text-[var(--color-text-text-primary,var(--app-text))]" title={itemTitle(item, casesById)}>
                                    {itemTitle(item, casesById)}
                                </span>
                                <Tag variant={stateStyle.variant} tone={stateStyle.tone}>{getProposalItemStateLabel(item.item_state)}</Tag>
                                {item.item_state === 'MERGED' ? (
                                    <Button
                                        type="secondary"
                                        size="xs"
                                        h={24}
                                        px={10}
                                        radius={99}
                                        disabled={pendingAction !== null}
                                        onClick={() => void revert(item.idx)}
                                    >
                                        {t('caseManagement.proposal.revert')}
                                    </Button>
                                ) : null}
                            </div>
                            {item.item_state === 'CONFLICT' && conflicts?.length ? (
                                <div className="ml-6 flex flex-col gap-0.5 text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                                    {conflicts.map((conflict, index) => (
                                        <div key={index}>
                                            {getCommitConflictKindLabel(conflict.kind)}
                                            {conflict.merge?.conflicts?.length
                                                ? `：${conflict.merge.conflicts.map((entry) => `${entry.element}/${entry.key}`).join('、')}`
                                                : ''}
                                        </div>
                                    ))}
                                </div>
                            ) : null}
                        </div>
                    );
                })}
            </div>

            {decidable ? (
                <div className="flex flex-wrap items-center gap-2">
                    <Button type="primary" size="xs" h={28} px={12} radius={99} loading={pendingAction === 'accept'} disabled={pendingAction !== null || pendingItems.length === 0} onClick={() => void decide('accept')}>
                        {t('caseManagement.proposal.acceptAll')}
                    </Button>
                    <Button type="secondary" size="xs" h={28} px={12} radius={99} disabled={pendingAction !== null || selectedList.length === 0} onClick={() => void decide('accept', selectedList)}>
                        {t('caseManagement.proposal.acceptSelected')}
                    </Button>
                    <Button type="secondary" size="xs" h={28} px={12} radius={99} loading={pendingAction === 'reject'} disabled={pendingAction !== null || pendingItems.length === 0} onClick={() => void decide('reject')}>
                        {t('caseManagement.proposal.rejectAll')}
                    </Button>
                    <Button type="secondary" size="xs" h={28} px={12} radius={99} disabled={pendingAction !== null || selectedList.length === 0} onClick={() => void decide('reject', selectedList)}>
                        {t('caseManagement.proposal.rejectSelected')}
                    </Button>
                </div>
            ) : null}
        </div>
    );
}
