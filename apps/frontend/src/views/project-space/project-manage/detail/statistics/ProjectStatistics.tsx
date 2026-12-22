import { StatisticsIconButton } from './StatisticsIconButton';
import { useEffect, useLayoutEffect, useRef, useState, type MutableRefObject, type ReactNode } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Button, Input } from '@gate/gate-ui';
import { ProjectStatisticsSkeleton } from '@/ui/ContentSkeletons';
import { StatisticsPageTabs } from './StatisticsPageTabs';
import { ChartLibrary } from './ChartLibrary';
import '@/ui/detailSectionActionButton.css';
import { request, type ApiRequestError } from '@/utils/request';
import { createRuntimeUuid } from '@/utils/runtimeUuid';
import { RightDrawer } from '@/ui/RightDrawer';
import { DeleteConfirm } from '@/ui/DeleteConfirm';
import { DangerConfirmDialog } from '@/ui/DangerConfirmDialog';
import '@/ui/DetailHeaderActions/style.css';
import { PopupMenu } from '@/ui/PopupMenu';
import { IconChartBar, IconDots, IconLayoutGrid, IconDeviceFloppy, IconRotate, IconPlus, IconTrash, IconX } from '@/ui/icons';
import { useUnsavedChangesGuard } from '@/hooks/useUnsavedChangesGuard';
import { ChartDetailOpenContext } from './useChartFocus';
import { appendCards, autoLayout } from './boardLayout';
import { BoardGrid } from './BoardGrid';
import { MetricPerson } from './MetricPerson';
import { MetricDetailList } from './MetricDetailList';
import type { Detail } from './ChartCard';
import { createCard, overview, type Board, type Period } from './demoCharts';
import { SnapshotContext } from './MetricCard';
import type { Snapshot } from './metricData';
import './statistics.css';

type Config = { boards: Record<string, Board>; canEdit: boolean; order?: string[] };
export type StatisticsLeaveGuard = MutableRefObject<((proceed: () => void) => void) | null>;

// Statistics overlays sit above the project drawer (1000) and below business field pickers (1100+).
function Panel({ title, close, children }: { title: string; close: () => void; children: ReactNode }) {
    return (
        <RightDrawer
            className="detail-surface-theme"
            open
            onOpenChange={(open) => {
                if (!open) close();
            }}
            width="min(480px, calc(100vw - 20px))"
            minWidth="0px"
            zIndex={1020}
        >
            <section className="stat-panel" aria-label={title}>
                <header>
                    <h2>{title}</h2>
                    <Button
                        type="secondary"
                        size="xs"
                        className="detail-section-action-button"
                        aria-label="关闭面板"
                        onClick={close}
                    >
                        <IconX size={14} aria-hidden />
                    </Button>
                </header>
                {children}
            </section>
        </RightDrawer>
    );
}

export default function ProjectStatistics({
    project,
    leaveGuard,
}: {
    project: string;
    leaveGuard: StatisticsLeaveGuard;
}) {
    const client = useQueryClient();
    const endpoint = '/api/projects/' + encodeURIComponent(project) + '/statistics/boards';
    const key = ['project-statistics-boards', project];
    const config = useQuery({
        queryKey: key,
        queryFn: async ({ signal }) => (await request.get<Config>(endpoint, { signal, skipErrorToast: true })).data,
        retry: false,
    });
    const snapshot = useQuery({
        queryKey: ['project-statistics-metrics', project],
        queryFn: async ({ signal }) => (await request.get<Snapshot>('/api/projects/' + encodeURIComponent(project) + '/statistics/metrics', { signal, skipErrorToast: true })).data,
        retry: false,
    });
    const boards: Record<string, Board> = config.data?.boards ?? {};
    const customOrder = config.data?.order ?? Object.keys(boards).filter((id) => id !== 'demo' && id !== 'overview');
    const [pendingOrder, setPendingOrder] = useState<string[] | null>(null);
    const [selected, setSelected] = useState('overview');
    const [draft, setDraft] = useState<Board | null>(null);
    const period: Period = 14;
    const [library, setLibrary] = useState(false);
    const [detail, setDetail] = useState<Detail | null>(null);
    const [saving, setSaving] = useState(false);
    const [error, setError] = useState('');
    const [discard, setDiscard] = useState<(() => void) | null>(null);
    const [deleteTarget, setDeleteTarget] = useState<{ board: Board; left: string[] } | null>(null);
    const [deleting, setDeleting] = useState(false);
    const [deleteError, setDeleteError] = useState('');
    const [notice, setNotice] = useState('');
    const focusAfterDelete = useRef<string | null>(null);
    const tabBar = useRef<HTMLDivElement>(null);
    const initialBoard = useRef<Board | null>(null);
    const dirty = !!draft && JSON.stringify(draft) !== JSON.stringify(initialBoard.current);
    const nav = useUnsavedChangesGuard(dirty);
    const origin = useRef(selected);
    const canvas = useRef<HTMLFieldSetElement>(null);
    const chartViewport = useRef<HTMLDivElement>(null);
    const tabList = [boards.overview ?? overview, ...(pendingOrder ?? customOrder).filter((id) => boards[id]).map((id) => boards[id])];
    if (draft && !tabList.some((b) => b.id === draft.id)) tabList.push({ ...draft, name: '新专题页' });
    const board = draft ?? tabList.find((b) => b.id === selected) ?? overview;
    const canEdit = config.data?.canEdit === true;
    useLayoutEffect(() => {
        if (!deleteTarget && focusAfterDelete.current === board.id) {
            focusAfterDelete.current = null;
            tabBar.current?.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]')?.focus();
        }
    }, [board.id, deleteTarget]);
    function abandon() {
        setDraft(null);
        setError('');
        setSelected(origin.current);
    }
    function leave(action: () => void) {
        if (saving || deleting) return;
        if (dirty) setDiscard(() => action);
        else {
            if (draft) abandon();
            action();
        }
    }
    useEffect(() => {
        leaveGuard.current = leave;
        return () => {
            leaveGuard.current = null;
        };
    });
    function select(id: string) {
        setNotice('');
        setSelected(id);
        if (chartViewport.current) chartViewport.current.scrollTop = 0;
    }
    function edit(b: Board) {
        origin.current = selected;
        initialBoard.current = tabList.find((page) => page.id === b.id) ?? null;
        setDraft({ ...b, cards: b.cards.map((c) => ({ ...c })) });
        setError('');
        select(b.id);
    }
    async function save() {
        if (!draft || saving) return;
        if (!draft.name.trim()) {
            setError('请输入专题页名称');
            return;
        }
        setSaving(true);
        setError('');
        try {
            const { data } = await request.put<Board>(endpoint, draft, { skipErrorToast: true });
            client.setQueryData<Config>(
                key,
                (current) => current && {
                    ...current,
                    boards: { ...current.boards, [data.id]: data },
                    order: current.order && !current.boards[data.id] && data.id !== 'demo' && data.id !== 'overview'
                        ? [...current.order, data.id] : current.order,
                },
            );
            setDraft(null);
            select(data.id);
        } catch (e) {
            const message = e instanceof Error ? e.message : '保存失败，请重试';
            setError(
                (e as ApiRequestError)?.status === 409
                    ? message + '。草稿已保留，点击「取消」可返回最新布局。'
                    : message,
            );
            void config.refetch();
        } finally {
            setSaving(false);
        }
    }
    async function reorder(order: string[]) {
        if (!canEdit || draft || pendingOrder || deleteTarget) return;
        setNotice('');
        setPendingOrder(order);
        try {
            await client.cancelQueries({ queryKey: key, exact: true });
            const { data } = await request.patch<Config>(endpoint, { previousOrder: customOrder, order }, { skipErrorToast: true });
            client.setQueryData(key, data);
        } catch (e) {
            await config.refetch();
            setNotice((e as ApiRequestError)?.status === 409
                ? '专题页列表已更新，请按最新顺序重试。' : '未能确认排序结果，请重试。');
        } finally {
            setPendingOrder(null);
        }
    }
    async function removeBoard() {
        if (!deleteTarget || deleting) return;
        const { board: target, left } = deleteTarget;
        setDeleting(true);
        setDeleteError('');
        try {
            await client.cancelQueries({ queryKey: key, exact: true });
            const { data } = await request.delete<Config>(endpoint + '/' + encodeURIComponent(target.id), {
                params: { revision: target.revision },
                skipErrorToast: true,
            });
            client.setQueryData(key, data);
            const next = left.find((id) => id === 'demo' || id === 'overview' || data.boards[id]) ?? 'overview';
            focusAfterDelete.current = next;
            setDeleteTarget(null);
            select(next);
        } catch (e) {
            if ((e as ApiRequestError)?.status === 409) {
                const result = await config.refetch();
                if (result.isSuccess) {
                    setDeleteTarget(null);
                    setNotice('专题页已更新，请查看最新内容后再删除。');
                    return;
                }
            }
            setDeleteError(e instanceof Error ? e.message : '删除失败，请重试。');
        } finally {
            setDeleting(false);
        }
    }
    if (config.isPending || snapshot.isPending) return <ProjectStatisticsSkeleton />;
    if (!snapshot.data) return <div role="alert">项目指标加载失败 <Button size="xs" onClick={() => void snapshot.refetch()}>重新加载</Button></div>;
    return (
        <SnapshotContext.Provider value={snapshot.data}>
        <ChartDetailOpenContext.Provider value={!!detail}>
        <div className="project-statistics">
            <div className="stat-controls">
                <div ref={tabBar} className="stat-nav">
                    <StatisticsPageTabs
                        pages={tabList}
                        selected={board.id}
                        sortable={canEdit && !draft && !pendingOrder && !deleteTarget}
                        onSelect={(id) => leave(() => select(id))}
                        onReorder={reorder}
                    />
                    {canEdit && !draft && (
                        <StatisticsIconButton
                            disabled={!!pendingOrder}
                            tooltip="新建专题页"
                            aria-label="新建专题页"
                            onClick={() => edit({ id: createRuntimeUuid(), name: '新专题页', revision: 0, cards: [] })}
                        >
                            <IconPlus size={14} aria-hidden />
                        </StatisticsIconButton>
                    )}
                </div>
                {!draft && <div className="stat-toolbar project-statistics-inset">
                    <span className="stat-sample">截至 {snapshot.data.today}</span>
                    <div className="stat-actions">
                        {canEdit ? <PopupMenu>
                            <PopupMenu.Trigger>
                                <StatisticsIconButton
                                    className="detail-section-action-button"
                                    disabled={!!pendingOrder}
                                    tooltip="更多操作"
                                    aria-label={board.name + '更多操作'}
                                >
                                    <IconDots size={14} stroke={2} aria-hidden />
                                </StatisticsIconButton>
                            </PopupMenu.Trigger>
                            <PopupMenu.Content
                                size="sm"
                                align="end"
                                classNames={{ content: 'detail-header-menu', item: 'detail-header-menu-item' }}
                                menu={[
                                    {
                                        key: 'edit',
                                        label: '编辑布局',
                                        icon: <IconLayoutGrid size={16} aria-hidden />,
                                        onClick: () => edit(board),
                                    },
                                    ...(board.id !== 'overview' ? [{
                                        key: 'delete',
                                        dividerBefore: true,
                                        label: <span className="text-[var(--color-text-text-error)]">删除专题页</span>,
                                        icon: <IconTrash size={16} className="text-[var(--color-text-text-error)]" aria-hidden />,
                                        onClick: () => {
                                            setDeleteError('');
                                            setNotice('');
                                            setDeleteTarget({
                                                board,
                                                left: tabList.slice(0, tabList.indexOf(board)).map((b) => b.id).reverse(),
                                            });
                                        },
                                    }] : []),
                                ]}
                            />
                        </PopupMenu> : <Button type="text" size="xs" onClick={() => setLibrary(true)}>图表库</Button>}
                    </div>
                </div>}
                {draft && (
                    <fieldset aria-label="布局编辑操作" className="stat-edit-toolbar project-statistics-inset" disabled={saving}>
                        {draft.id !== 'overview' && <div className="stat-name">
                            <label htmlFor="statistics-board-name">专题页名称</label>
                            <Input
                                size="xs"
                                id="statistics-board-name"
                                value={draft.name}
                                maxLength={48}
                                onChange={(e) => setDraft({ ...draft, name: e.target.value })}
                            />
                        </div>}
                        <div className="stat-actions">
                            <Button type="secondary" size="xs" leftSection={<IconChartBar size={13} aria-hidden />}
                                onClick={() => setLibrary(true)}>
                                图表库
                            </Button>
                            {draft.id === 'overview' && (
                                <Button type="secondary" size="xs" leftSection={<IconRotate size={13} aria-hidden />}
                                    onClick={() => setDraft({ ...draft, cards: overview.cards })}>
                                    恢复默认布局
                                </Button>
                            )}
                            <Button
                                type="secondary"
                                size="xs"
                                leftSection={<IconLayoutGrid size={13} aria-hidden />}
                                disabled={!draft.cards.length}
                                title="按当前顺序，根据图表内容调整大小和位置"
                                onClick={() =>
                                    setDraft({
                                        ...draft,
                                        cards: autoLayout(draft.cards, period, canvas.current?.clientWidth ?? 0),
                                    })
                                }
                            >
                                自动布局
                            </Button>
                            <Button type="secondary" size="xs" leftSection={<IconX size={13} aria-hidden />} onClick={abandon}>
                                取消
                            </Button>
                            <Button size="xs" leftSection={<IconDeviceFloppy size={13} aria-hidden />} onClick={() => void save()}>
                                {saving ? '保存中' : '保存布局'}
                            </Button>
                        </div>
                        {error && (
                            <p role="alert" className="stat-edit-error">
                                {error}
                            </p>
                        )}
                    </fieldset>
                )}
            </div>
            {notice && <p role="alert" className="stat-edit-error project-statistics-inset">{notice}</p>}
            {config.isError && (
                <div role="alert" className="project-statistics-inset">
                    专题页加载失败{' '}
                    <Button type="text" size="xs" onClick={() => void config.refetch()}>
                        重新加载
                    </Button>
                </div>
            )}
            <div ref={chartViewport} className="stat-chart-viewport project-statistics-inset" role="region" aria-label="看板图表" tabIndex={0}>
                <fieldset ref={canvas} disabled={saving} className="stat-canvas">
                    <BoardGrid
                        key={board.id + String(!!draft)}
                        board={board}
                        editing={!!draft}
                        period={period}
                        change={(cards) => {
                            if (draft) setDraft({ ...draft, cards });
                        }}
                        detail={setDetail}
                    />
                </fieldset>
            </div>
            {library && (
                <Panel title="图表库" close={() => setLibrary(false)}>
                    <ChartLibrary
                        boards={tabList.map(tab => tab.id === board.id ? board : tab)}
                        addedKinds={new Set(board.cards.map((card) => card.kind))}
                        remaining={draft ? 40 - draft.cards.length : null}
                        period={period}
                        onDetail={setDetail}
                        onAdd={(kinds, modes) => {
                            if (!draft || saving || draft.cards.length + kinds.length > 40) return;
                            const added = kinds.map((kind) => ({ ...createCard(kind, 0), view: modes[kind] }));
                            setDraft({ ...draft, cards: appendCards(draft.cards, added) });
                            setLibrary(false);
                        }}
                    />
                </Panel>
            )}
            {detail && (
                <RightDrawer
                    className="detail-surface-theme"
                    open
                    onOpenChange={(open) => {
                        if (!open) setDetail(null);
                    }}
                    width="min(940px, 76vw)"
                    resize={{ storageKey: 'project-statistics-records', minWidth: 440, label: '调整统计明细宽度' }}
                    minWidth="0px"
                    zIndex={1030}
                >
                    <section className="stat-panel metric-detail-panel">
                        <header>
                            <h2>{detail.member ? <span className="inline-flex flex-wrap items-center gap-2">
                                {detail.chartTitle} · <MetricPerson person={detail.member} />{detail.seriesLabel && ' · ' + detail.seriesLabel}
                            </span> : detail.title}</h2>
                            <Button
                                type="secondary"
                                size="xs"
                                className="detail-section-action-button"
                                aria-label="关闭明细"
                                onClick={() => setDetail(null)}
                            >
                                <IconX size={14} aria-hidden />
                            </Button>
                        </header>
                        <p>{detail.sample ? '示例记录' : '项目记录'} · 共 {detail.rows.length} 条</p>
                        <MetricDetailList rows={detail.rows} space={snapshot.data?.space} />
                    </section>
                </RightDrawer>
            )}
            {deleteTarget && (
                <DeleteConfirm open onOpenChange={(open) => { if (!open && !deleting) setDeleteTarget(null); }}>
                    <DeleteConfirm.Content
                        title={`删除专题页「${deleteTarget.board.name}」？`}
                        description={`项目成员将无法再查看此页。${deleteTarget.board.cards.length ? `页内 ${deleteTarget.board.cards.length} 张图表的配置和布局将一并删除。` : ''}项目需求数据会保留。删除后无法恢复。`}
                        confirmText={deleting ? '删除中…' : '删除专题页'}
                        loading={deleting}
                        focusCancel
                        zIndex={1560}
                        onConfirm={() => void removeBoard()}
                    >
                        {deleteError && <p className="stat-edit-error" role="alert">{deleteError}</p>}
                    </DeleteConfirm.Content>
                </DeleteConfirm>
            )}
            <DangerConfirmDialog
                open={!!discard || nav.open}
                title="放弃未保存的布局？"
                description="离开后，本次编辑不会保存。"
                confirmText="放弃修改"
                cancelText="继续编辑"
                zIndex={1560}
                onOpenChange={(open) => {
                    if (!open) {
                        setDiscard(null);
                        nav.cancel();
                    }
                }}
                onConfirm={() => {
                    const proceed = discard;
                    abandon();
                    setDiscard(null);
                    nav.allowNextNavigation();
                    if (proceed) proceed();
                    else nav.discard();
                }}
            />
        </div>
        </ChartDetailOpenContext.Provider>
        </SnapshotContext.Provider>
    );
}
