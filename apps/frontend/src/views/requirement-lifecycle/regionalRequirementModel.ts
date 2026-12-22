import type { RegionalRequirementInfo, Requirement, WorkflowCardState } from '@/types/requirementWorkflow';

export function isRegionalTemplateKey(templateKey: string | undefined): boolean {
    return templateKey === 'ldt_request' || templateKey === 'regional_requirement';
}

export const REGIONAL_FIELDS = [
    { key: 'publicity', label: '是否宣发', options: ['是', '否', '暂定'] },
    { key: 'operations', label: '运营需求', options: ['是', '否'] },
    { key: 'source', label: '需求来源', options: ['高层', '运营', '商务', '合规', '其他'] },
    { key: 'collaborationTeam', label: '协作团队', options: ['分站团队', '主站（外部团队）'] },
    { key: 'plannedCompletionDate', label: '计划完成时间' },
] as const;

export function filledRegionalFields(sites: string[] | undefined, info: RegionalRequirementInfo | undefined): string[] {
    return [
        ...(sites?.length ? ['所属站点'] : []),
        ...REGIONAL_FIELDS.filter(({ key }) => Boolean(info?.[key]?.trim())).map(({ label }) => label),
    ];
}

export function isRegionalSingleDateNode(code: string | undefined): boolean {
    return code === 'rg_assess' || code === 'rg_local_review';
}

type RegionalScheduleNode = { id: string; nodeCode?: string; cardId?: string; isReview?: boolean };
type RegionalSchedulePosition = Pick<Requirement, 'status' | 'regionalCurrentNodeCode' | 'currentVisibleNodeCode'> & {
    cards: Record<string, Pick<WorkflowCardState, 'status'>>;
};

export function resolveRegionalScheduleDefaultNode<T extends RegionalScheduleNode>(
    orderedNodes: T[],
    requirement: RegionalSchedulePosition,
): T | undefined {
    const { cards, status } = requirement;
    const visible = orderedNodes.filter(node => !node.isReview && cards[node.id]?.status !== 'skipped');
    const last = visible[visible.length - 1];
    if (status === 'completed') return last;

    for (const rawCode of [requirement.regionalCurrentNodeCode, requirement.currentVisibleNodeCode]) {
        const code = rawCode?.trim();
        if (!code) continue;
        const current = visible.find(node => node.id === code || node.nodeCode === code || node.cardId === code);
        if (current) return current;
    }

    return visible.find(node => cards[node.id]?.status === 'active')
        ?? visible.find(node => cards[node.id]?.status !== 'done')
        ?? last;
}
