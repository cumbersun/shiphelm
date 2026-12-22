import type { EntityKind, EntityViewConfig, FilterGroup } from '@/components/advanced-entity/advancedEntityTypes';

/** Read operations a mounted page can reproduce with an existing MCP contract. */
export type PageRead = { tool: string; args: Record<string, unknown> } | { unavailable: string };

const entityTools: Record<string, [string, string]> = {
    bug: ['bug.get', 'bug'],
    requirement: ['requirement.context', 'requirement_id'],
    project: ['project.get', 'project'],
    mission: ['mission.get', 'id'],
    feedback: ['feedback.get', 'id'],
};

export function entityRead(entity: { type: string; id: string; workItemId?: string }, selection?: { caseId?: string; reviewId?: string }): PageRead | undefined {
    if (entity.workItemId) return { tool: 'codrive.work_item.get', args: { work_item: entity.workItemId } };
    if (entity.type === 'case_set') {
        if (selection?.reviewId) return {
            tool: 'codrive.case_review.query',
            args: { review_id: selection.reviewId, ...(selection.caseId && { case_id: selection.caseId }), view: selection.caseId ? 'comments' : 'detail' },
        };
        return { tool: 'codrive.case_set.get', args: { set_id: entity.id } };
    }
    if (entity.type === 'iteration') return { tool: 'codrive.iteration.list', args: { id: entity.id, include_phases: true } };
    const target = entityTools[entity.type];
    if (target) return { tool: 'codrive.' + target[0], args: { [target[1]]: entity.id } };
}


const listArrayFields: Partial<Record<EntityKind, Record<string, string>>> = {
    bugs: { status: 'statuses', severity: 'severities' },
    projects: { status: 'statuses', project_level: 'project_levels' },
    requirements: { priority: 'priorities', complexity: 'complexities', workflow_status: 'workflow_statuses' },
};

function listFilterArgs(entity: EntityKind, group?: FilterGroup): Record<string, unknown> | undefined {
    const args: Record<string, unknown> = {};
    if (!group?.children.length) return args;
    if (group.logic !== 'and' && group.children.length > 1) return;
    for (const condition of group.children) {
        if (condition.type !== 'condition' || !['eq', 'in'].includes(condition.op)) return;
        const key = listArrayFields[entity]?.[condition.field];
        const values = Array.isArray(condition.value) ? condition.value : [condition.value];
        if (!key || key in args || !values.length || values.some(v => typeof v !== 'string' || !v)) return;
        args[key] = values;
    }
    return args;
}

export function listRead(entity: EntityKind, config: EntityViewConfig, space: string | null | undefined, savedView?: string): PageRead {
    if (savedView) return { tool: 'codrive.view.query', args: { view: savedView } };
    const unavailable = { unavailable: '现有列表工具无法精确重现当前条件，请说明限制并保留页面范围' };
    const filterArgs = listFilterArgs(entity, config.filter);
    if (!space || !filterArgs || config.includeClosed === false) return unavailable;
    const base = config.baseView || 'all';
    const keyword = config.keyword?.trim();
    if (entity === 'tasks') {
        const relation: Record<string, string> = { all: 'all', created: 'created', participating: 'participating', following: 'watching', mine_created: 'created', mine_participated: 'participating', mine_watching: 'watching' };
        if (!relation[base]) return unavailable;
        return { tool: 'codrive.mission.list', args: { space_id: space, view: relation[base], ...(keyword && { keyword }) } };
    }
    if (base !== 'all') return unavailable;
    switch (entity) {
        case 'requirements': return { tool: 'codrive.requirement.list', args: { space_id: space, ...filterArgs, ...(keyword && { keyword }) } };
        case 'projects': return { tool: 'codrive.project.list', args: { space_id: space, ...filterArgs, ...(keyword && { name: keyword }) } };
        case 'bugs': return { tool: 'codrive.bug.search', args: { ...filterArgs, ...(keyword && { keyword }) } };
        case 'feedbacks': return { tool: 'codrive.feedback.list', args: { space_id: space, ...(keyword && { keyword }) } };
    }
}
