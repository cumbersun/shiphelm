import { useDetailArrival, sourcedUrl } from '@/lib/analytics/navigationUsage';
import { usePublishPageSnapshot } from '@/views/codrive-agent/context/pageSnapshot';
import { copyDetailNumber } from '../DetailNumberCopy';
import { CopyPromptButton } from './CopyPromptButton';
import { DetailHeaderActions } from '@/ui/DetailHeaderActions';
import '@/ui/ContentSkeletons.css';
import { DetailDrawerSkeleton } from '@/ui/DetailDrawerSkeleton';
import { ArrowLeft } from 'lucide-react';
import { useCallback, useEffect } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Alert as GateAlert, Button as GateButton, Skeleton, showNotification } from '@gate/gate-ui';
import { useLocation, useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { usePatchRequirementMutation, useRequirementQuery } from '@/api/requirementApi';
import { fetchWorkItem } from '@/api/workItemsApi';
import type { Requirement } from '@/types/requirementWorkflow';
import { copyText } from '@/utils/clipboard';
import { isRequirementTerminated } from '../requirementLifecycle';
import {
    ACCEPTANCE_DOCUMENT_VIEW_PARAM,
    attachRequirementReturnTo,
    buildRequirementDetailFullPagePath,
    buildRequirementWorkItemExecutionPath,
} from '../requirementDetailPreview';
import { useNarrowViewportSidebarCollapse } from '../useNarrowViewportSidebarCollapse';
import { WorkItemExecutionViewV5 } from './WorkItemExecutionViewV5';
import { isAcceptanceWorkItem, isQuickOptimizationDirectCompletionWorkItem } from '@/api/acceptanceReportApi';
import { AcceptanceReportView } from '../acceptance-report/AcceptanceReportView';

/**
 * 全屏任务执行页（独立路由）。
 * 路径：
 * - /project-space/requirements/:id/work-items/:workItemId
 * - /board/:id/work-items/:workItemId
 */
export function WorkItemExecutionPageV5() {
    const navigate = useNavigate();
    const location = useLocation();
    const { id: requirementId = '', workItemId = '' } = useParams();
    const [searchParams] = useSearchParams();
    const routeBase = location.pathname.startsWith('/board/') ? 'board' : 'project-space';

    const requirementQuery = useRequirementQuery(requirementId);
    const patchReq = usePatchRequirementMutation(requirementId);
    useNarrowViewportSidebarCollapse();
    const workItemQuery = useQuery({
        queryKey: ['work-item', workItemId],
        queryFn: () => fetchWorkItem(workItemId),
        enabled: Boolean(workItemId),
    });
    const item = workItemQuery.data;
    const wrongRequirement = Boolean(item?.requirementId && item.requirementId !== requirementId);
    useDetailArrival('task', workItemId, Boolean(requirementQuery.data && item?.id === workItemId && !wrongRequirement),
        requirementQuery.error ?? workItemQuery.error ?? (wrongRequirement || undefined));
    usePublishPageSnapshot({ workItem: item && item.id === workItemId && item.requirementId === requirementId
        ? { id: item.id, requirementId, title: item.title } : null });

    const detailPath = routeBase === 'board'
        ? `/board/${encodeURIComponent(requirementId)}${searchParams.toString() ? `?${searchParams.toString()}` : ''}`
        : attachRequirementReturnTo(
            buildRequirementDetailFullPagePath(requirementId, {
                searchParams: {
                    spaceId: searchParams.get('spaceId'),
                    cardId: searchParams.get('cardId'),
                },
            }),
            // 执行页是全屏详情子路由，不能作为返回来源；把进入执行页前记录的 returnTo 原样带回
            searchParams.get('returnTo') ?? '',
        );

    useEffect(() => {
        const item = workItemQuery.data;
        if (!item || !requirementId) return;
        if (item.requirementId && item.requirementId !== requirementId) {
            showNotification({ type: 'warning', message: '任务不属于当前需求，已返回需求详情' });
            navigate(detailPath, { replace: true });
        }
    }, [detailPath, navigate, requirementId, workItemQuery.data]);

    const handleBackToRequirement = () => {
        navigate(detailPath);
    };

    const handleOpenRelatedRequirement = useCallback((relatedRequirementId: string) => {
        const targetId = relatedRequirementId.trim();
        if (!targetId || targetId === requirementId) return;
        navigate(
            attachRequirementReturnTo(
                buildRequirementDetailFullPagePath(targetId, {
                    searchParams: { spaceId: searchParams.get('spaceId') },
                }),
                `${location.pathname}${location.search}`,
            ),
        );
    }, [location.pathname, location.search, navigate, requirementId, searchParams]);

    const handleCopyLink = () => {
        if (!requirementId || !workItemId) return;
        const path = buildRequirementWorkItemExecutionPath(requirementId, workItemId, {
            searchParams: {
                spaceId: searchParams.get('spaceId'),
                cardId: searchParams.get('cardId'),
                task_tab: searchParams.get('task_tab'),
            },
            routeBase,
        });
        const url = `${window.location.origin}${path}`;
        void copyText(sourcedUrl(url, 'share')).then((ok) => {
            showNotification(ok
                ? { type: 'success', message: '链接已复制' }
                : { type: 'error', message: '复制失败' });
        });
    };

    if (!requirementId || !workItemId) {
        return (
            <div className="flex flex-1 items-center justify-center p-8">
                <GateAlert type="error" title="缺少需求或任务参数">
                    请从需求详情的「去执行」重新进入
                </GateAlert>
            </div>
        );
    }

    if (requirementQuery.isLoading) {
        return (
            <div className="task-detail-view flex min-h-0 min-w-0 flex-1 flex-col">
                <div data-detail-header="" className="task-detail-header flex h-[48px] shrink-0 items-center gap-3 px-8">
                    <button type="button" aria-label="返回需求详情" className="task-detail-icon-button" onClick={handleBackToRequirement}><ArrowLeft size={16} aria-hidden /></button>
                    <span className="text-[14px]">任务详情</span>
                    <div className="content-skeleton min-w-0 flex-1" aria-hidden="true"><Skeleton w="min(180px, 100%)" h={16} /></div>
                </div>
                <div className="h-px shrink-0 bg-[var(--color-line-divider-strong)]" aria-hidden />
                <div role="status" aria-label="正在加载任务详情" aria-busy="true" className="task-detail-loading content-skeleton flex min-h-0 min-w-0 flex-1">
                    <div aria-hidden="true" className="flex min-h-0 min-w-0 flex-1"><DetailDrawerSkeleton withHeader={false} /></div>
                </div>
            </div>
        );
    }

    if (requirementQuery.isError || !requirementQuery.data) {
        return (
            <div className="flex flex-1 flex-col items-center justify-center gap-3 p-8">
                <GateAlert
                    type="error"
                    title="需求加载失败"
                    rightSection={(
                        <GateButton type="secondary" size="xs" onClick={() => void requirementQuery.refetch()}>
                            重试
                        </GateButton>
                    )}
                >
                    {requirementQuery.error instanceof Error ? requirementQuery.error.message : '请稍后重试'}
                </GateAlert>
                <GateButton type="secondary" size="xs" onClick={handleBackToRequirement}>
                    返回需求详情
                </GateButton>
            </div>
        );
    }

    const requirementNo = requirementQuery.data.requirementNo;
    const headerExtra = (
        <>
            <DetailHeaderActions
                numberCopy={requirementNo ? { label: '复制需求编号', onClick: () => copyDetailNumber(requirementNo) } : undefined}
                copy={{ onClick: handleCopyLink }}
                close={{ label: '返回需求详情', onClick: handleBackToRequirement }}
            />
        </>
    );

    if (isAcceptanceWorkItem(workItemQuery.data, requirementQuery.data)
            && (!isQuickOptimizationDirectCompletionWorkItem(workItemQuery.data, requirementQuery.data) || (workItemQuery.data?.status === 'completed' && workItemQuery.data?.nodeTitle !== '测试验证') || searchParams.get(ACCEPTANCE_DOCUMENT_VIEW_PARAM) === '1')) {
        return (
            <AcceptanceReportView
                requirement={requirementQuery.data}
                workItem={workItemQuery.data}
                documentView={searchParams.get(ACCEPTANCE_DOCUMENT_VIEW_PARAM) === '1'}
                loading={workItemQuery.isLoading}
                error={workItemQuery.isError}
                onRetry={() => void workItemQuery.refetch()}
                onBack={handleBackToRequirement}
                onCopyLink={handleCopyLink}
            />
        );
    }

    return (
        <WorkItemExecutionViewV5
            requirement={requirementQuery.data}
            workItem={workItemQuery.data}
            workItemLoading={workItemQuery.isLoading}
            workItemError={workItemQuery.isError}
            onRetry={() => void workItemQuery.refetch()}
            embeddedPreview={false}
            headerExtra={headerExtra}
            headerPrompt={workItemQuery.data ? <CopyPromptButton requirementId={requirementQuery.data.id} requirement={requirementQuery.data} workItem={workItemQuery.data} /> : null}
            onBackToRequirement={handleBackToRequirement}
            onOpenRelatedRequirement={handleOpenRelatedRequirement}
            onPatchRequirement={(patch) => {
                const req = requirementQuery.data;
                if (!req || isRequirementTerminated(req)) return;
                patchReq.mutate(patch as Partial<Requirement>);
            }}
        />
    );
}

export default WorkItemExecutionPageV5;
