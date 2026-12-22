import type { WorkItem, WorkItemsQuery } from '@/api/workbenchApi';
import { buildRequirementWorkItemExecutionPath } from './requirementDetailPreview';

export const TASK_PRESELECT_SKILL_ID_PARAM = 'skillId';
export const TASK_PRESELECT_SKILL_KEY_PARAM = 'skillKey';

export function buildSkillTaskQuery(): WorkItemsQuery {
    return {
        conditions: [
            { spaceId: '', workItemType: 'requirement', field: 'assignee', op: 'in', values: ['$me'] },
            { spaceId: '', workItemType: 'requirement', field: 'workbenchGroupStatus', op: 'in', values: ['pending', 'in_progress'] },
        ],
        conditionLogic: 'and',
        showTerminated: false,
        sort: { field: 'dueDate', order: 'asc' },
        page: 1,
        pageSize: 200,
    };
}

export function filterSkillTaskChoices(items: WorkItem[], keyword: string): WorkItem[] {
    const normalizedKeyword = keyword.trim().toLowerCase();
    return items.filter((item) => {
        if (item.workItemType !== 'requirement' || !['pending', 'in_progress'].includes(item.status)) return false;
        if (!normalizedKeyword) return true;
        return [item.id, item.requirement?.id, item.requirement?.title, item.taskTitle]
            .filter(Boolean)
            .some((value) => String(value).toLowerCase().includes(normalizedKeyword));
    });
}

export function buildSkillTaskExecutionPath(
    task: WorkItem,
    skill: { skillId: string; skillKey?: string },
): string {
    return buildRequirementWorkItemExecutionPath(task.requirement.id, task.id, {
        searchParams: {
            spaceId: task.requirement.spaceId,
            [TASK_PRESELECT_SKILL_ID_PARAM]: skill.skillId,
            [TASK_PRESELECT_SKILL_KEY_PARAM]: skill.skillKey,
        },
    });
}

export function findPreselectedSkill<T extends { id: string; skillKey?: string; name?: string }>(
    skills: T[],
    skillId: string,
    skillKey: string,
): T | undefined {
    const normalizedID = skillId.trim();
    if (normalizedID) {
        const byID = skills.find((skill) => skill.id === normalizedID);
        if (byID) return byID;
    }

    const normalizedKey = skillKey.trim().toLowerCase();
    if (!normalizedKey) return undefined;
    return skills.find((skill) => [skill.skillKey, skill.name]
        .some((value) => value?.trim().toLowerCase() === normalizedKey));
}
