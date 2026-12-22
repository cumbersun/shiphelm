import { useState } from 'react';
import { useInfiniteQuery } from '@tanstack/react-query';
import { Alert, Button } from '@gate/gate-ui';
import { fetchFeedbackHistory, type FeedbackDetail } from '@/api/feedbackApi';
import { FeedbackModulesPanel, type FeedbackFieldOptions } from './FeedbackModulesPanel';
import { EmptyState } from '@/ui/EmptyState';
import { SectionLoading } from '@/ui';

export function FeedbackHistoryPanel({ detail, currentUserId, options }: { detail: FeedbackDetail; currentUserId: string; options: FeedbackFieldOptions }) {
    const [open, setOpen] = useState(false);
    const history = useInfiniteQuery({
        queryKey: ['feedback-history', currentUserId, detail.id, detail.version], enabled: open,
        initialPageParam: '', queryFn: ({ pageParam, signal }) => fetchFeedbackHistory(detail.id, { cursor: pageParam || undefined, pageSize: 20 }, signal),
        getNextPageParam: (page) => page.nextCursor || undefined, retry: false,
    });
    const items = history.data?.pages.flatMap((page) => page.items) ?? [];
    // Per-stage validity keeps earlier conclusions available in the current form.
    // The history list has one current version, independent of loaded pages.
    let currentSubmissionId = '';
    let currentSubmittedVersion = 0;
    for (const result of Object.values(detail.nodeResultValidity)) {
        if (result?.valid && result.submittedVersion > currentSubmittedVersion) {
            currentSubmissionId = result.submissionId;
            currentSubmittedVersion = result.submittedVersion;
        }
    }
    return <section aria-label="阶段历史版本">
        <Button type="text" size="sm" onClick={() => setOpen(!open)} aria-expanded={open}>{open ? '收起阶段历史' : '查看阶段历史'}</Button>
        {open ? history.isPending ? <SectionLoading /> : history.isError ? <Alert type="error" title="历史版本加载失败"><Button type="text" onClick={() => void history.refetch()}>重试</Button></Alert> : <div className="flex flex-col gap-3">
            {!items.length ? <EmptyState variant="compact" /> : items.map((entry) => {
                const snapshot = entry.snapshot;
                const submitter = [...(snapshot.participants ?? []), ...(snapshot.handlers ?? [])].find((person) => person.userId === entry.submittedBy);
                const historical = { ...detail, stage: 'closed', currentStep: 'closed', isSuspended: false, nodeData: {}, allowedActions: [], fieldRules: {},
                    participants: snapshot.participants ?? [], links: snapshot.links ?? [],
                    nodeResultValidity: { [entry.moduleKey]: { valid: entry.valid } },
                    nodeResults: { [entry.moduleKey]: { submissionId: entry.id, submittedBy: entry.submittedBy, submittedAt: entry.submittedAt, data: snapshot.data, attachmentIds: snapshot.attachmentIds } },
                } as FeedbackDetail;
                return <details key={entry.id} className="rounded border border-solid border-[var(--color-line-border-subtle)] p-3">
                    <summary className="cursor-pointer">版本 {entry.displayVersion ?? entry.submittedVersion} · {new Date(entry.submittedAt).toLocaleString()} · {entry.valid && entry.id === currentSubmissionId ? '当前有效' : '历史记录'}</summary>
                    <div className="mt-3 flex flex-col gap-3">
                        <div>当时处理人：{submitter?.name || entry.submittedBy || '旧版本未记录'}</div>
                        <FeedbackModulesPanel detail={historical} options={options} disabled onChange={() => undefined} />
                        {snapshot.links?.length ? <div aria-label="历史关联快照">{snapshot.links.map((link) => <div key={link.id}>{link.number} {link.title || '当时无权读取的关联项'} · {link.status || '未记录状态'}</div>)}</div> : null}
                    </div>
                </details>;
            })}
            {history.hasNextPage ? <Button type="secondary" size="sm" disabled={history.isFetchingNextPage} onClick={() => void history.fetchNextPage()}>加载更多历史</Button> : null}
        </div> : null}
    </section>;
}
