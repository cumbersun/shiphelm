export type WorkflowSort = { field: 'updatedAt' | 'callCount' | 'favoriteCount'; direction: 'desc' | 'asc' };
export interface WorkflowListQuery {
    page: number;
    pageSize: number;
    view: 'all' | 'mine' | 'favorites';
    search: string;
    scene: string;
    scope: string;
    sort: WorkflowSort | null;
}
export const DEFAULT_WORKFLOW_LIST_QUERY: WorkflowListQuery = {
    page: 1, pageSize: 20, view: 'all', search: '', scene: 'all', scope: 'all', sort: null,
};
