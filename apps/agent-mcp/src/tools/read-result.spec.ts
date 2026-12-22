import { describe, expect, it } from 'vitest';
import {
    auditListResult,
    bugSearchResult,
    entityResolveResult,
    entityResolveResultMatchesTypes,
    projectListResult,
    requirementContextResult,
    requirementListResult,
    toBackendReadToolResult,
    userSearchResult,
    workItemSearchResult,
} from './read-result';

describe('backend read result contracts', () => {
    it('accepts the empty projected collection responses used by read tools', () => {
        const cases = [
            [entityResolveResult, { resolution: 'not_found', candidates: [] }],
            [userSearchResult, { items: [], total: 0, page: 1, page_size: 20 }],
            [workItemSearchResult, { items: [], total: 0, page: 1, page_size: 20 }],
            [auditListResult, { items: [], total: 0, page: 1, page_size: 20 }],
            [bugSearchResult, { items: [], total: 0, open_count: 0 }],
        ] as const;

        for (const [schema, value] of cases) {
            expect(toBackendReadToolResult(schema, value).isError).toBeUndefined();
        }
    });

    it('preserves the public projection returned by the Agent backend', () => {
        const result = toBackendReadToolResult(requirementListResult, {
            total: 1,
            requirements: [{
                id: 'req-1',
                requirement_no: 'REQ-1',
                title: 'Requirement',
                status: 'in_progress',
                priority: 'P1',
                owner: null,
                current_phase_code: 'BUILD',
                expected_go_live: '2026-07-31',
                updated_at: '2026-07-16T00:00:00Z',
                description: 'backend-added-summary',
                summary: '日报进展摘要',
                backend_added_field: { version: 2 },
            }],
            backend_cursor: 'cursor-2',
        });

        const envelope = JSON.parse(result.content[0].text);
        expect(envelope.ok).toBe(true);
        expect(envelope.result).toEqual({
            total: 1,
            requirements: [{
                id: 'req-1',
                requirement_no: 'REQ-1',
                title: 'Requirement',
                status: 'in_progress',
                priority: 'P1',
                owner: null,
                current_phase_code: 'BUILD',
                expected_go_live: '2026-07-31',
                updated_at: '2026-07-16T00:00:00Z',
                description: 'backend-added-summary',
                summary: '日报进展摘要',
                backend_added_field: { version: 2 },
            }],
            backend_cursor: 'cursor-2',
        });
    });

    it('fails closed for malformed read results', () => {
        const result = toBackendReadToolResult(requirementListResult, {
            total: 1,
            requirements: [{ id: '', title: 'missing required projection fields' }],
        });

        expect(result.isError).toBe(true);
        expect(JSON.parse(result.content[0].text)).toMatchObject({
            error: {
                code: 'INTERNAL_ERROR',
                message: 'backend response contract validation failed',
                details: expect.arrayContaining([
                    expect.objectContaining({ path: ['requirements', 0, 'requirement_no'] }),
                ]),
            },
        });
    });

    it('preserves distinct references for same-name node documents and artifacts', () => {
        const documents = [
            { name: '同名', document_id: 'doc-1', task_id: 'task-1' },
            { name: '同名', artifact_id: 'art-1', work_item_id: 'wi-1' },
        ];
        const result = toBackendReadToolResult(requirementContextResult, {
            ...validRequirementContext(),
            node: { node_id: 'node-1', title: '开发', status: 'active', phase: { id: 'p', name: '开发' }, can_skip: false, documents },
        });
        expect(JSON.parse(result.content[0].text).result.node.documents).toEqual(documents);
    });

    it('preserves the independent requirement summary in context', () => {
        const context = validRequirementContext();
        const result = toBackendReadToolResult(requirementContextResult, context);
        expect(JSON.parse(result.content[0].text).result.requirement.summary).toBe('日报进展摘要');
    });

    it('accepts backend-owned phase-card, node, and work-item relationships', () => {
        const context = validRequirementContext();
        context.phases[0].cards[0].status = 'pending';
        context.work_items[0].requirement_id = 'req-other';

        expect(requirementContextResult.safeParse(context).success).toBe(true);
    });

    it('accepts backend-owned scalar values without duplicating business rules', () => {
        const context = validRequirementContext();
        context.requirement.status = 'backend_future_status';
        context.requirement.priority = 'backend_future_priority';
        context.requirement.updated_at = 'backend-owned-time-format';
        context.phases[0].progress_percent = 150;
        context.work_items[0].status = 'backend_future_work_item_status';

        expect(requirementContextResult.safeParse(context).success).toBe(true);

        const wrongType = validRequirementContext();
        wrongType.requirement.updated_at = 123 as never;
        expect(requirementContextResult.safeParse(wrongType).success).toBe(false);
    });

    it('accepts backend-owned totals and aggregate counts', () => {
        expect(requirementListResult.safeParse({ total: -1, requirements: [] }).success).toBe(true);
        expect(projectListResult.safeParse({ total: 1, projects: [] }).success).toBe(true);
        expect(bugSearchResult.safeParse({
            items: [{
                id: 'bug-1', bug_no: 'BUG-1', title: 'Bug', severity: 'major', bug_type: 'functional',
                status: 'closed', created_at: '2026-07-16T00:00:00Z', updated_at: '2026-07-16T00:00:00Z',
            }],
            total: 1,
            open_count: 1,
        }).success).toBe(true);
    });

    it('validates and retains localized display labels for requirement and Bug lists', () => {
        const requirements = requirementListResult.safeParse({
            total: 1,
            requirements: [{
                id: 'req-1',
                requirement_no: 'REQ-1',
                title: 'Requirement',
                status: 'in_progress',
                status_label: '进行中',
                priority: 'P1',
                owner: null,
                current_phase_code: 'BUILD',
                current_phase_name: '研发阶段',
                expected_go_live: null,
                updated_at: '2026-07-16T00:00:00Z',
            }],
        });
        const bugs = bugSearchResult.safeParse({
            items: [{
                id: 'bug-1',
                bug_no: 'BUG-1',
                title: 'Bug',
                severity: 'critical',
                severity_label: '严重 P1',
                bug_type: 'functional',
                bug_type_label: '功能逻辑问题',
                status: 'handling',
                status_label: '处理中',
                requirement_no: 'REQ-1',
                requirement_title: '支付链路重构',
                created_at: '2026-07-16T00:00:00Z',
                updated_at: '2026-07-16T00:00:00Z',
            }],
            total: 1,
            open_count: 1,
        });

        expect(requirements.success).toBe(true);
        expect(bugs.success).toBe(true);
        if (requirements.success && bugs.success) {
            expect(requirements.data.requirements[0]).toMatchObject({
                status_label: '进行中',
                current_phase_name: '研发阶段',
            });
            expect(bugs.data.items[0]).toMatchObject({
                severity_label: '严重 P1',
                bug_type_label: '功能逻辑问题',
                status_label: '处理中',
                requirement_title: '支付链路重构',
            });
        }
    });

    it('preserves readable assignee names in work-item search results', () => {
        const result = workItemSearchResult.safeParse({
            items: [{
                id: 'work-1',
                title: '竞品分析',
                type: 'requirement',
                status: 'pending',
                priority: 'P1',
                assignee_user_id: 'b9fd5df7-3bec-4b68-862d-00425ce81121',
                assignee_name: 'Tyler-BE-WEB3',
                requirement: { id: 'req-1', name: 'test1' },
                node: { id: 'node-1', name: '竞品分析' },
                planned_start_at: null,
                planned_end_at: null,
                estimate_days: null,
                started_at: null,
                completed_at: null,
                updated_at: '2026-07-23T00:00:00Z',
            }],
            total: 1,
            page: 1,
            page_size: 20,
        });

        expect(result.success).toBe(true);
        if (result.success) {
            expect(result.data.items[0].assignee_name).toBe('Tyler-BE-WEB3');
        }
    });

    it('accepts the fixed project-list projection', () => {
        expect(projectListResult.safeParse({
            total: 1,
            projects: [{
                id: 'project-1', project_key: 'AICP', project_code: 'PRJ-0001', name: '工作台',
                status: 'in_progress', priority: 'P0', project_type: 'business',
                space: { id: 'space-1', name: '研发空间' },
                business: null, owner_user_id: null, planned_delivery_date: null,
                updated_at: '2026-07-17T00:00:00Z',
            }],
        }).success).toBe(true);
    });

    it('accepts backend-owned resolution and pagination semantics', () => {
        expect(entityResolveResult.safeParse({ resolution: 'ambiguous', candidates: [] }).success).toBe(true);
        expect(userSearchResult.safeParse({
            items: [
                { id: 'user-1', name: 'One', roles: [], assignable: true },
                { id: 'user-2', name: 'Two', roles: [], assignable: true },
            ],
            total: 2,
            page: 1,
            page_size: 1,
        }).success).toBe(true);
    });

    it('keeps entity type request correlation outside the result schema', () => {
        expect(entityResolveResultMatchesTypes(entityResolveResult.parse({
            resolution: 'resolved',
            entity: { entity_type: 'project', id: 'project-1', display_name: 'Project' },
            candidates: [],
        }), ['space'])).toBe(false);
        expect(entityResolveResultMatchesTypes(entityResolveResult.parse({
            resolution: 'ambiguous',
            candidates: [
                { entity_type: 'space', id: 'space-1', display_name: 'Space' },
                { entity_type: 'bug', id: 'bug-1', display_name: 'Bug' },
            ],
        }), ['space', 'project'])).toBe(false);
    });

    it('requires both sides of every audit change record', () => {
        expect(auditListResult.safeParse({
            items: [{
                id: 'audit-1',
                resource: { type: 'requirement', id: 'req-1' },
                operator: { id: 'user-1', name: 'User' },
                action: 'update',
                time: '2026-07-16T00:00:00Z',
                source: 'agent',
                execution_status: 'succeeded',
                result_summary: 'updated',
                change_records: [{ field: 'priority', after: 'P1' }],
            }],
            total: 1,
            page: 1,
            page_size: 20,
        }).success).toBe(false);
    });
});

function validRequirementContext() {
    return {
        requirement: {
            id: 'req-1', requirement_no: 'REQ-1', title: 'Requirement', description: '', summary: '日报进展摘要',
            priority: 'P1', status: 'in_progress', current_phase_code: 'BUILD',
            project: { id: 'project-1', name: 'Project' },
            space: { id: 'space-1', name: 'Space' },
            business: { id: 'business-1', name: 'Business' },
            creator: { id: 'user-1', name: 'User' },
            updated_at: '2026-07-16T00:00:00Z',
        },
        members: [],
        phases: [{
            id: 'phase-1', code: 'BUILD', name: 'Build', status: 'active', progress_percent: 50,
            cards: [{ id: 'node-1', code: 'V1', name: 'Review', status: 'in_progress' }],
        }],
        nodes: [{
            id: 'node-1', code: 'V1', title: 'Review', phase_id: 'phase-1', phase_code: 'BUILD',
            role_id: 'role-1', status: 'in_progress', sort_order: 1, can_skip: false,
            planned_start_at: null, planned_end_at: null, started_at: '2026-07-16T00:00:00Z',
            completed_at: null, updated_at: '2026-07-16T00:00:00Z',
        }],
        work_items: [{
            id: 'work-1', requirement_id: 'req-1', node_id: 'node-1', type: 'task', title: 'Implement',
            status: 'in_progress', planned_start_at: null, planned_end_at: null, estimate_days: 1,
            started_at: '2026-07-16T00:00:00Z', completed_at: null, updated_at: '2026-07-16T00:00:00Z',
        }],
        blockers: [],
        recent_changes: [],
    };
}
