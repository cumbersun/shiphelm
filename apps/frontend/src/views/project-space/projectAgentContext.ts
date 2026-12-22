import type { PageContext } from '@/api/codriveAgentTypes';
import { buildAgentRoleSnapshot } from '../codrive-agent/context/agentRoleSnapshot';

export interface ProjectAgentContextInput {
    projectId: string;
    name?: string | null;
    spaceId?: string | null;
    spaceName?: string | null;
    updatedAt?: string | number | null;
    currentUserRoles?: string[];
}

export interface ProjectAgentContextOverride {
    context: PageContext;
    label: string;
}

export function buildProjectAgentContextOverride(
    input: ProjectAgentContextInput,
): ProjectAgentContextOverride {
    const projectId = input.projectId.trim();
    const name = input.name?.trim();
    const spaceId = input.spaceId?.trim();
    const spaceName = input.spaceName?.trim();
    const version = input.updatedAt == null ? '' : String(input.updatedAt).trim();

    return {
        context: {
            page_type: 'project_detail',
            page_context_id: projectId,
            entity: {
                type: 'project_detail',
                id: projectId,
                ...(spaceId ? { space_id: spaceId } : {}),
                ...(spaceName ? { space_name: spaceName } : {}),
                ...(name ? { title: name } : {}),
                ...(version ? { version } : {}),
                ...buildAgentRoleSnapshot(input.currentUserRoles),
            },
        },
        label: name ? `项目 · ${name}` : '项目详情',
    };
}

export function isProjectAgentContextOverride(
    override: ProjectAgentContextOverride | null,
    projectId: string,
): boolean {
    return (
        override?.context.page_type === 'project_detail' &&
        override.context.page_context_id === projectId
    );
}
