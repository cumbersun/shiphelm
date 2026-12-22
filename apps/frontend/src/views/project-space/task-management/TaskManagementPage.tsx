import { AcceptanceTestBenchEntry } from './AcceptanceTestBenchEntry';
import styles from '../RequirementManagementPage.module.css';
import tableHeaderStyles from '@/components/advanced-entity/ManagementTableHeader.module.css';
import { ManagementListCardSkeleton } from '@/ui/ManagementSkeleton';
import { EmptyState } from '@/ui/EmptyState';
import { useEffect, useRef, useState, type MouseEvent as ReactMouseEvent } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useSearchParams } from 'react-router-dom';
import { Alert as GateAlert, Button as GateButton } from '@gate/gate-ui';
import { AdvancedEntityListPage } from '@/components/advanced-entity/AdvancedEntityListPage';
import { CreateButton, PageHeader } from '@/ui';
import { useAgentOverlayStore } from '@/views/codrive-agent/store/agentOverlayStore';
import { isBlankAreaClick } from '@/utils/blankAreaClick';
import { getTaskGateway, taskMockEnabled, useTaskContext } from './taskManagementRuntime';
import { createTaskManagementConfig } from './taskManagementConfig';
import { loadTaskQueryConfig, type TaskQueryRow } from './taskQueryConfig';
import { mergeTaskDrawerParams, TASK_ID_PARAM } from './taskDetailPreview';
import { TaskDrawer } from './TaskDrawer';

export function TaskManagementPage() {
    const [params, setParams] = useSearchParams();
    const context = useTaskContext(params.get('spaceId'));
    const previousSpace = useRef(context.spaceId);
    const [creating, setCreating] = useState(false);
    const [refreshKey, setRefreshKey] = useState(0);
    const [taskIds, setTaskIds] = useState<string[]>([]);
    const taskId = params.get(TASK_ID_PARAM);
    const collapseToDrawerIfHalfOpen = useAgentOverlayStore((state) => state.collapseToDrawerIfHalfOpen);
    const setDetailOpen = useAgentOverlayStore((state) => state.setDetailOpen);
    const metadata = useQuery({
        queryKey: ['independent-tasks', context.spaceId, context.userId, 'query-metadata', taskMockEnabled],
        queryFn: async () => {
            if (taskMockEnabled) {
                const gateway = await getTaskGateway();
                const options = await gateway.options(context);
                return { config: createTaskManagementConfig(gateway, context, options), canCreate: options.canCreate };
            }
            return { config: await loadTaskQueryConfig(context), canCreate: true };
        },
        enabled: Boolean(context.spaceId && context.userId),
    });
    const config = metadata.data?.config;

    useEffect(() => {
        const handler = () => setRefreshKey((key) => key + 1);
        window.addEventListener('aicp:list-refresh', handler);
        return () => window.removeEventListener('aicp:list-refresh', handler);
    }, []);

    useEffect(() => {
        if (previousSpace.current === context.spaceId) return;
        previousSpace.current = context.spaceId;
        setCreating(false);
        setParams((previous) => {
            const next = mergeTaskDrawerParams(previous, null);
            next.delete('viewId');
            return next;
        }, { replace: true });
    }, [context.spaceId, setParams]);

    useEffect(() => {
        setDetailOpen(Boolean(taskId) || creating);
        return () => setDetailOpen(false);
    }, [creating, setDetailOpen, taskId]);

    const openTask = (id?: string | null) => setParams((previous) => mergeTaskDrawerParams(previous, id), { replace: true });

    const handlePageClick = (event: ReactMouseEvent<HTMLDivElement>) => {
        if (!taskId || creating) return;
        if (!isBlankAreaClick(event)) return;
        openTask(null);
    };

    const renderBody = () => {
        if (!context.spaceId) return <EmptyState label="请先选择空间" />;
        if (metadata.isError) {
            return (
                <GateAlert
                    type="error"
                    title="任务查询配置加载失败"
                    rightSection={(
                        <GateButton type="secondary" size="xs" onClick={() => void metadata.refetch()}>
                            重试
                        </GateButton>
                    )}
                >
                    {metadata.error instanceof Error ? metadata.error.message : '请稍后重试'}
                </GateAlert>
            );
        }
        if (!config) return <ManagementListCardSkeleton />;
        return (
            <AdvancedEntityListPage<TaskQueryRow>
                key={context.spaceId}
                config={config}
                className="!border-0"
                columnConfigIconOnly
                activeRowId={taskId}
                spaceId={context.spaceId}
                currentUserId={context.userId}
                currentUserName={context.userName}
                refreshKey={refreshKey}
                primaryAction={metadata.data?.canCreate ? (
                    <CreateButton
                        className="self-center shrink-0"
                        iconSize={14}
                        size="xs"
                        h={32}
                        px={12}
                        radius={99}
                        onClick={() => {
                            collapseToDrawerIfHalfOpen();
                            setCreating(true);
                        }}
                    >
                        新建任务
                    </CreateButton>
                ) : undefined}
                onRowClick={(row, rows = []) => {
                    collapseToDrawerIfHalfOpen();
                    setTaskIds(rows.map((item) => item.id));
                    openTask(row.id);
                }}
            />
        );
    };

    return (
        <div className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${styles.page}`} onClick={handlePageClick}>
            <div className={styles.surface}>
                <PageHeader title="任务管理" showIcon={false} variant="management" className={styles.header} actions={<AcceptanceTestBenchEntry key={context.userId} userId={context.userId} enabled={!taskMockEnabled} />} />
                {taskMockEnabled && (
                    <div className="px-8 py-2 text-xs text-[var(--color-text-text-secondary)]" role="status">
                        开发演示模式：数据仅存于当前页面会话，刷新后清空；未连接真实任务接口。
                    </div>
                )}
                <div className={`flex min-h-0 min-w-0 flex-1 ${styles.body} ${tableHeaderStyles.container}`}>
                    {renderBody()}
                </div>
            </div>
            {creating && (
                <TaskDrawer
                    context={context}
                    creating
                    onClose={() => {
                        setCreating(false);
                        setRefreshKey((key) => key + 1);
                    }}
                />
            )}
            {taskId && !creating && context.spaceId && (
                <TaskDrawer
                    key={context.spaceId}
                    context={context}
                    taskId={taskId}
                    taskIds={taskIds}
                    onTaskChange={openTask}
                    onClose={() => openTask(null)}
                />
            )}
        </div>
    );
}
