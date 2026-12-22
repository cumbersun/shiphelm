import { useEffect, useState } from 'react';
import { useInfiniteQuery, useMutation } from '@tanstack/react-query';
import { Button } from '@gate/gate-ui';
import { getRecoverableAcceptanceRuns, resumeAcceptanceRun, type RecoverableAcceptanceRun } from '@/api/productAcceptanceReviewApi';
import { Dialog } from '@/ui/Dialog';
import { EmptyState } from '@/ui/EmptyState';
import { SectionLoading } from '@/ui/SectionLoading';

const stateLabels: Record<RecoverableAcceptanceRun['state'], string> = {
    snapshotting: '已冻结，待抽选',
    sampled: '已抽选，待建单',
    generating: '建单未结束',
    completed_with_errors: '部分建单失败',
};
const statusOf = (error: unknown) => (error as {status?: number; response?: {status?: number}} | undefined)?.status
    ?? (error as {response?: {status?: number}} | undefined)?.response?.status;
const formatTime = (date: string) => new Date(date).toLocaleString('zh-CN', {timeZone: 'Asia/Shanghai', hour12: false});

export function AcceptanceRunRecoveryEntry({userId, onForbidden}: {userId: string; onForbidden: () => void}) {
    const [open, setOpen] = useState(false);
    const [selected, setSelected] = useState<RecoverableAcceptanceRun>();
    const runs = useInfiniteQuery({
        queryKey: ['acceptance-run-recovery', userId],
        queryFn: ({pageParam, signal}) => getRecoverableAcceptanceRuns(pageParam, signal),
        initialPageParam: undefined as string | undefined,
        getNextPageParam: page => page.nextCursor,
        enabled: open,
        retry: false,
        gcTime: 0,
    });
    const recovery = useMutation({
        mutationFn: resumeAcceptanceRun,
        onSuccess: () => {
            void runs.refetch();
            window.dispatchEvent(new Event('aicp:list-refresh'));
        },
    });
    const forbidden = statusOf(runs.error) === 403 || statusOf(recovery.error) === 403;
    useEffect(() => {
        if (!forbidden || !open) return;
        setOpen(false);
        setSelected(undefined);
        onForbidden();
    }, [forbidden, open, onForbidden]);
    const changeOpen = (next: boolean) => {
        if (recovery.isPending) return;
        recovery.reset();
        setSelected(undefined);
        setOpen(next);
        if (next) void runs.refetch();
    };
    const rows = runs.data?.pages.flatMap(page => page.items) ?? [];
    const error = statusOf(recovery.error) === 409
        ? '批次正在处理中，请等待后刷新。'
        : '恢复请求未成功完成，请刷新状态后按原批次重试。';
    return <>
        <Button size="xs" onClick={() => changeOpen(true)}>正式批次恢复</Button>
        <Dialog open={open && !forbidden} onOpenChange={changeOpen}>
            <Dialog.Content title="正式验收批次恢复" type="md" closeOnEscape={!recovery.isPending} closeOnClickOutside={!recovery.isPending}>
                <div className="flex flex-col gap-3">
                    <p>恢复会继续处理原批次，并保留已创建的任务。时间均为上海时间。</p>
                    {selected && <div role="group" aria-label="确认恢复">
                        <p>确认继续处理 {formatTime(selected.scheduledAt)} 的正式批次？</p>
                        <div className="flex gap-2">
                            <Button size="xs" type="secondary" onClick={() => setSelected(undefined)}>取消</Button>
                            <Button size="xs" onClick={() => { recovery.mutate(selected.id); setSelected(undefined); }}>确认恢复</Button>
                        </div>
                    </div>}
                    {recovery.isPending && <div role="status">正在恢复原批次，请等待。</div>}
                    {recovery.isError && !forbidden && <div role="alert">{error}</div>}
                    {recovery.data && <div role="status">本次新建 {recovery.data.created} 个任务，失败 {recovery.data.failed} 个。{recovery.data.failed > 0 && '修复失败原因后可再次恢复原批次。'}</div>}
                    {runs.isPending ? <SectionLoading /> : runs.isError ? <div role="alert">批次加载失败。</div> : rows.length === 0 ? <EmptyState label="暂无待恢复批次" /> :
                        <ul className="m-0 flex max-h-80 list-none flex-col gap-2 overflow-auto p-0">
                            {rows.map(run => <li key={run.id} className="flex items-center justify-between gap-3">
                                <div>
                                    <time dateTime={run.scheduledAt}>{formatTime(run.scheduledAt)}</time>
                                    <div>{stateLabels[run.state]} · {run.id}</div>
                                    {run.leaseUntil && Date.parse(run.leaseUntil) > Date.now() && <div>当前处理租约至 {formatTime(run.leaseUntil)}</div>}
                                </div>
                                <Button size="xs" type="secondary" disabled={recovery.isPending || Boolean(selected)} onClick={() => { recovery.reset(); setSelected(run); }}>恢复批次</Button>
                            </li>)}
                        </ul>}
                    <div className="flex justify-end gap-2">
                        <Button size="xs" type="text" disabled={runs.isFetching} onClick={() => void runs.refetch()}>刷新</Button>
                        {runs.hasNextPage && <Button size="xs" type="text" disabled={runs.isFetching} onClick={() => void runs.fetchNextPage()}>加载更多</Button>}
                    </div>
                </div>
            </Dialog.Content>
        </Dialog>
    </>;
}
