import { useEffect, useState } from 'react';
import { useDebounce } from 'ahooks';
import { useNavigate } from 'react-router-dom';

import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { PageHeader } from '@/ui/PageHeader';
import styles from '@/views/project-space/ProjectSpaceManagementRenewal.module.css';

import { DEFAULT_WORKFLOW_LIST_QUERY } from './workflowListQuery';
import { WorkflowCreateDialog } from './WorkflowCreateDialog';
import { WorkflowHubList } from './WorkflowHubList';
import { useSetWorkflowFavoriteMutation, useWorkflowsQuery, useWorkflowListQuery } from './workflowApi';

export function WorkflowHubPage() {
    const navigate = useNavigate();
    const userId = useCurrentUserStore((state) => state.user?.userId) ?? 'anonymous';
    const [query, setQuery] = useState(DEFAULT_WORKFLOW_LIST_QUERY);
    const debouncedSearch = useDebounce(query.search, { wait: 300 });
    const searchPending = Boolean(query.search) && query.search !== debouncedSearch;
    const workflowsQuery = useWorkflowListQuery({ ...query, search: query.search ? debouncedSearch : '' }, !searchPending);
    const setFavorite = useSetWorkflowFavoriteMutation();
    const [createOpen, setCreateOpen] = useState(false);
    const copySourceQuery = useWorkflowsQuery(createOpen);
    useEffect(() => {
        if (!searchPending && !workflowsQuery.isPlaceholderData && workflowsQuery.data && Number.isInteger(workflowsQuery.data.page) && workflowsQuery.data.page !== query.page) {
            const page = workflowsQuery.data.page;
            setQuery((current) => ({ ...current, page }));
        }
    }, [workflowsQuery.data, workflowsQuery.isPlaceholderData, query.page, searchPending]);

    return (
        <div className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${styles.page} project-space-renewal-page`}>
            <div className={styles.surface}>
                <PageHeader
                    title="Workflow"
                    variant="management"
                    showIcon={false}
                    className={styles.header}
                />
                <div className={`flex ${styles.body}`}>
                    <WorkflowHubList
                        key={userId}
                        preferenceKey={userId}
                        workflows={workflowsQuery.data?.list ?? []}
                        query={query}
                        onQueryChange={setQuery}
                        total={workflowsQuery.data?.total ?? 0}
                        loading={workflowsQuery.isPending}
                        fetching={workflowsQuery.isFetching || searchPending}
                        error={workflowsQuery.isError}
                        onRetry={() => void workflowsQuery.refetch()}
                        onOpen={(workflowId) => navigate(`/workflows/${workflowId}`)}
                        onCreate={() => setCreateOpen(true)}
                        onToggleFavorite={(id, favorite) => setFavorite.mutate({ id, favorite })}
                    />
                </div>
            </div>
            <WorkflowCreateDialog
                open={createOpen}
                onOpenChange={setCreateOpen}
                workflows={copySourceQuery.data ?? []}
                onCreate={(workflowSeed) => navigate('/workflows/new', { state: { workflowSeed } })}
            />
        </div>
    );
}
