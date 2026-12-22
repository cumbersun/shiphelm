import type { CommandTargetType } from '@/api/globalNavigationApi';
import {
    readOpenedBugId,
    readOpenedProjectId,
    readOpenedRequirementId,
    REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM,
} from '@/views/requirement-lifecycle/requirementDetailPreview';

export interface CurrentCommandTarget {
    type: Exclude<CommandTargetType, 'page' | 'space'>;
    targetId: string;
}

function decodePathValue(value?: string) {
    if (!value) return null;
    try {
        return decodeURIComponent(value);
    } catch {
        return value;
    }
}

export function resolveCurrentCommandTarget(pathname: string, search: string): CurrentCommandTarget | null {
    const params = new URLSearchParams(search);
    const workItemId = params.get(REQUIREMENT_PREVIEW_WORK_ITEM_ID_PARAM)?.trim();
    if (workItemId && readOpenedRequirementId(params)) return { type: 'task', targetId: workItemId };

    const openedBugId = readOpenedBugId(params);
    if (openedBugId) return { type: 'bug', targetId: openedBugId };
    const openedRequirementId = readOpenedRequirementId(params);
    if (openedRequirementId) return { type: 'requirement', targetId: openedRequirementId };
    const openedProjectId = readOpenedProjectId(params);
    if (openedProjectId) return { type: 'project', targetId: openedProjectId };

    const workItemMatch = pathname.match(/^\/(?:board\/[^/]+|project-space\/requirements\/[^/]+)\/work-items\/([^/?#]+)/);
    const routeWorkItemId = decodePathValue(workItemMatch?.[1]);
    if (routeWorkItemId) return { type: 'task', targetId: routeWorkItemId };

    const routeDefinitions: Array<{ pattern: RegExp; type: CurrentCommandTarget['type'] }> = [
        { pattern: /^\/project-space\/bugs\/([^/?#]+)/, type: 'bug' },
        { pattern: /^\/project-space\/projects\/([^/?#]+)/, type: 'project' },
        { pattern: /^\/project-space\/view-management\/([^/?#]+)/, type: 'query_view' },
        { pattern: /^\/project-space\/resource-calendar\/([^/?#]+)/, type: 'resource_calendar_view' },
        { pattern: /^\/project-space\/requirements\/([^/?#]+)/, type: 'requirement' },
        { pattern: /^\/board\/([^/?#]+)/, type: 'requirement' },
    ];
    for (const definition of routeDefinitions) {
        const targetId = decodePathValue(pathname.match(definition.pattern)?.[1]);
        if (targetId) return { type: definition.type, targetId };
    }
    return null;
}
