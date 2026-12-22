import { describe, expect, it } from 'vitest';
import type { McpToolResult } from './mcp-tool.interface';
import {
    responseTooLarge,
    storedActionResultUnavailable,
    toBackendWriteToolResult,
    toToolResult,
} from './result';
import { writeResultMatchesRequest } from './write-result-contract';

const actionId = 'act-1';

function requirementUpdateEnvelope(overrides: Record<string, unknown> = {}) {
    return {
        ok: true,
        status: 'succeeded',
        action_id: actionId,
        result_ref: `/api/agent/actions/${actionId}/result`,
        result: {
            id: 'req-1',
            requirement_no: 'REQ-1',
            title: 'Requirement',
            description: 'Description',
            priority: 'P1',
            owner_user_id: 'u1',
            status: 'in_progress',
            updated_at: '2026-07-16T00:00:00Z',
            backend_added_field: { version: 2 },
        },
        error: null,
        change_records: [{ field: 'priority', before: 'P2', after: 'P1' }],
        ...overrides,
    };
}

describe('write result output contract', () => {
    it('accepts one Bug reminder delegated to the ordinary platform behavior', () => {
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: {
                bug_id: 'bug-1',
                sent: true,
                target_user_id: 'user-1',
                target_user_name: 'Dev',
            },
            error: null,
            change_records: [{ field: 'bug.remind', before: null, after: 'Dev' }],
        }, actionId, 'codrive.bug.remind', undefined, {
            target: { type: 'bug', id: 'bug-1' },
            arguments: { bug_id: 'bug-1' },
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: true,
            result: { bug_id: 'bug-1', sent: true, target_user_name: 'Dev' },
        });
    });

    it('accepts a complete project requirement linking batch', () => {
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: {
                project: { id: 'project-1', project_no: 'PRJ-1', project_key: 'PROJECT', name: 'Project' },
                linked_count: 2,
                requirements: [
                    { id: 'req-1', requirement_no: 'REQ-1', title: 'First' },
                    { id: 'req-2', requirement_no: 'REQ-2', title: 'Second' },
                ],
            },
            error: null,
            change_records: [],
        }, actionId, 'codrive.project.requirements.link', undefined, {
            target: { type: 'project', id: 'project-1' },
            arguments: { project_id: 'project-1', requirement_ids: ['req-1', 'req-2'] },
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: true,
            result: { linked_count: 2 },
        });
    });

    it('accepts project creation and update change records', () => {
        const project = {
            id: 'project-1', project_key: 'PROJECT', project_no: 'PRJ-1', project_code: 'PRJ-0001',
            name: 'Project', description: '', status: 'planning', project_level: 'S', project_type: 'BUSINESS',
            space_id: 'space-1', business_id: '', lead_business_id: 'business-1',
            business_ids: ['business-2'], owner_user_ids: ['user-1'],
            planned_delivery_date: null, planned_closed_date: null, approval_date: null, closed_date: null,
            project_closed: false, created_at: '2026-07-16T00:00:00Z', updated_at: '2026-07-16T00:00:00Z',
        };
        const response = toBackendWriteToolResult({
            ok: true, status: 'succeeded', action_id: actionId, result: project,
            result_ref: `/api/agent/actions/${actionId}/result`, error: null,
            change_records: [
                { field: 'business_ids', before: [], after: ['business-2'] },
                { field: 'project.created', before: null, after: { id: 'project-1', project_key: 'PROJECT', name: 'Project', status: 'planning', space_id: 'space-1' } },
            ],
        }, actionId, 'codrive.project.create', undefined, {
            target: { type: 'space', id: 'space-1' }, arguments: { space_id: 'space-1' },
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: true,
            result: { project_level: 'S' },
            change_records: [{ field: 'business_ids' }, { field: 'project.created' }],
        });
    });

    it('preserves backend-approved large project text and identifier collections', () => {
        const project = {
            id: 'project-1', project_key: 'PROJECT', project_no: 'PRJ-1', project_code: 'PRJ-0001',
            name: 'Project', description: '', status: 'planning', priority: 'P1', project_type: 'BUSINESS',
            space_id: 'space-1', business_id: '', lead_business_id: 'business-1',
            business_ids: Array.from({ length: 101 }, (_, index) => `business-${index}`),
            owner_user_ids: [], planned_delivery_date: null, planned_closed_date: null, approval_date: null,
            closed_date: null, project_closed: false, created_at: '2026-07-16T00:00:00Z', updated_at: '2026-07-16T00:00:00Z',
        };
        const longText = 'B'.repeat(10001);
        const response = toBackendWriteToolResult({
            ok: true, status: 'succeeded', action_id: actionId, result: project,
            result_ref: `/api/agent/actions/${actionId}/result`, error: null,
            change_records: [
                { field: 'business_ids', before: [], after: project.business_ids },
                { field: 'background', before: '', after: longText },
            ],
        }, actionId, 'codrive.project.update', undefined, {
            target: { type: 'project', id: 'project-1' }, arguments: { project_id: 'project-1' },
        });

        const envelope = JSON.parse(response.content[0].text);
        expect(envelope.ok).toBe(true);
        expect(envelope.result.business_ids).toHaveLength(101);
        expect(envelope.change_records[1].after).toHaveLength(10001);
    });

    it('accepts legacy project values returned by the shared backend', () => {
        const project = {
            id: 'project-1', project_key: 'PROJECT', project_no: 'PRJ-1', project_code: '',
            name: 'Legacy project', description: 'D'.repeat(1001), status: 'planning', priority: 'P1', project_type: 'DEFAULT',
            space_id: 'space-1', business_id: '', lead_business_id: '', business_ids: [], owner_user_ids: [],
            planned_delivery_date: null, planned_closed_date: null, approval_date: null, closed_date: null,
            project_closed: false, created_at: '2026-07-16T00:00:00Z', updated_at: '2026-07-16T00:00:00Z',
        };
        const response = toBackendWriteToolResult({
            ok: true, status: 'succeeded', action_id: actionId, result: project,
            result_ref: `/api/agent/actions/${actionId}/result`, error: null, change_records: [],
        }, actionId, 'codrive.project.update', undefined, {
            target: { type: 'project', id: 'project-1' }, arguments: { project_id: 'project-1' },
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: true, result: { project_type: 'DEFAULT', lead_business_id: '', description: 'D'.repeat(1001) },
        });
    });

    it('keeps the action reference when a completed write result is too large to transport', () => {
        const value = requirementUpdateEnvelope();
        const original: McpToolResult = {
            content: [{ type: 'text', text: JSON.stringify(value) }],
            structuredContent: value,
        };
        const response = toToolResult(responseTooLarge(original));
        const envelope = JSON.parse(response.content[0].text);

        expect(envelope).toMatchObject({
            ok: false,
            status: 'failed',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: null,
            error: { code: 'RESPONSE_TOO_LARGE', details: null },
        });
        expect(response.structuredContent).toEqual(envelope);
    });

    it('preserves the public result returned by the Agent backend', () => {
        const response = toBackendWriteToolResult({
            ...requirementUpdateEnvelope(),
            next_chips: [{
                type: 'open',
                label: 'Open',
                payload: { requirement_id: 'req-1', project_id: 'project-1' },
            }],
        }, actionId, 'codrive.requirement.update');

        const envelope = JSON.parse(response.content[0].text);
        expect(envelope.result).toEqual({
            id: 'req-1',
            requirement_no: 'REQ-1',
            title: 'Requirement',
            description: 'Description',
            priority: 'P1',
            owner_user_id: 'u1',
            status: 'in_progress',
            updated_at: '2026-07-16T00:00:00Z',
            backend_added_field: { version: 2 },
        });
        expect(envelope.change_records).toEqual([{ field: 'priority', before: 'P2', after: 'P1' }]);
        expect(envelope.next_chips[0].payload).toEqual({
            requirement_id: 'req-1',
            project_id: 'project-1',
        });
        expect(response.structuredContent).toEqual(envelope);
    });

    it('preserves a stored backend success when a known result field drifts', () => {
        const value = requirementUpdateEnvelope();
        value.result.id = null as never;
        const response = toBackendWriteToolResult(value, actionId, 'codrive.requirement.update');
        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: true,
            status: 'succeeded',
            result: { id: null },
            error: null,
        });
    });

    it('preserves backend-owned legacy result timestamps', () => {
        for (const updatedAt of [1784160000, '2026-07-16T08:00:00+08:00']) {
            const response = toBackendWriteToolResult(requirementUpdateEnvelope({
                result: {
                    ...requirementUpdateEnvelope().result,
                    updated_at: updatedAt,
                },
            }), actionId, 'codrive.requirement.update');
            expect(JSON.parse(response.content[0].text)).toMatchObject({
                ok: true,
                result: { updated_at: updatedAt },
                error: null,
            });
        }
    });

    it('correlates backend-normalized identifiers without changing outbound arguments', () => {
        const response = toBackendWriteToolResult(
            requirementUpdateEnvelope(),
            actionId,
            'codrive.requirement.update',
            undefined,
            {
                target: { type: 'requirement', id: ' req-1 ' },
                arguments: { requirement_id: ' req-1 ', patch: { priority: 'P1' } },
            },
        );

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: true,
            status: 'succeeded',
            result: { id: 'req-1' },
            error: null,
        });
    });

    it('correlates both canonical work-item identifiers after backend normalization', () => {
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: {
                id: 'work-1', work_item_id: 'work-1', requirement_id: 'req-1', node_id: 'node-1',
                title: 'Work item', description: '', priority: 'P1', assignee_user_id: 'user-1',
                status: 'pending', planned_start_at: null, planned_end_at: null, estimate_days: null,
                updated_at: '2026-07-21T00:00:00Z',
            },
            error: null,
            change_records: [],
        }, actionId, 'codrive.work_item.update', undefined, {
            target: { type: 'work_item', id: ' work-1 ' },
            arguments: { work_item_id: ' work-1 ', patch: { priority: 'P1' } },
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: true,
            result: { id: 'work-1', work_item_id: 'work-1' },
            error: null,
        });
    });

    it('accepts a successful Bug creation without an associated requirement', () => {
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: {
                id: 'bug-1',
                bug_no: 'BUG-1',
                title: 'Login failure',
                status: 'new',
                severity: 'blocker',
                requirement_id: '',
                created_by_user_id: 'user-1',
            },
            error: null,
            change_records: [{ field: 'bug.status', before: null, after: 'new' }],
        }, actionId, 'codrive.bug.create', undefined, {
            target: { type: 'business', id: 'business-1' },
            arguments: { title: 'Login failure', primary_business_id: 'business-1' },
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: true,
            status: 'succeeded',
            result: { id: 'bug-1', requirement_id: '' },
            error: null,
        });
    });

    it('keeps a requirement-free Bug creation readable through action lookup', () => {
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: {
                id: 'bug-1',
                bug_no: 'BUG-1',
                title: 'Login failure',
                status: 'new',
                severity: 'blocker',
                requirement_id: '',
                created_by_user_id: 'user-1',
            },
            error: null,
            change_records: [{ field: 'bug.status', before: null, after: 'new' }],
        }, actionId, undefined, storedActionResultUnavailable);

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: true,
            status: 'succeeded',
            result: { id: 'bug-1', requirement_id: '' },
            error: null,
        });
    });

    it('rejects a Bug creation associated with an unexpected requirement', () => {
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: {
                id: 'bug-1',
                bug_no: 'BUG-1',
                title: 'Login failure',
                status: 'new',
                severity: 'blocker',
                requirement_id: 'req-unexpected',
                created_by_user_id: 'user-1',
            },
            error: null,
            change_records: [],
        }, actionId, 'codrive.bug.create', undefined, {
            target: { type: 'business', id: 'business-1' },
            arguments: { title: 'Login failure', primary_business_id: 'business-1' },
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: false,
            status: 'failed',
            error: { code: 'DELIVERY_STATUS_UNKNOWN' },
        });
    });

    it('rejects a correlated success that is missing required result fields', () => {
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: { id: 'req-1' },
            error: null,
            change_records: [],
        }, actionId, 'codrive.requirement.update', undefined, {
            target: { type: 'requirement', id: 'req-1' },
            arguments: { requirement_id: 'req-1', patch: { priority: 'P1' } },
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: false,
            status: 'failed',
            error: { code: 'DELIVERY_STATUS_UNKNOWN' },
        });
    });

    /**
     * 2026-09-21 test 实测：同一条需求，`id` 传 REQ-188 必回 DELIVERY_STATUS_UNKNOWN、
     * 传 uuid 必成功——而**两次写入都真的生效了**。stableId 就是个 z.string()
     * （"backend validates accepted values"），后端 resolveAgentRequirementRef 确实
     * 解析编号，所以编号是有意支持的，只有这条契约没跟上。
     * 用户看到"失败"会重试，这是最坏的一种失败模式。
     */
    it('用 REQ- 编号更新需求时，响应按编号也要认得出来', () => {
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: {
                id: '1bd40aba-0e84-4568-9d65-f39fabd8b187',
                requirement_no: 'REQ-188',
                title: '测试',
                description: '',
                priority: 'P1',
                owner_user_id: 'user-1',
                updated_at: '2026-09-21T07:16:32Z',
            },
            error: null,
            change_records: [],
        }, actionId, 'codrive.requirement.update', undefined, {
            target: { type: 'requirement', id: 'REQ-188' },
            arguments: { requirement_id: 'REQ-188', patch: { priority: 'P1' } },
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: true,
            result: { requirement_no: 'REQ-188' },
            error: null,
        });
    });

    it('只给数字的编号写法同样认得出来', () => {
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: {
                id: '1bd40aba-0e84-4568-9d65-f39fabd8b187',
                requirement_no: 'REQ-188',
                title: '测试',
                description: '',
                priority: 'P1',
                owner_user_id: 'user-1',
                updated_at: '2026-09-21T07:16:32Z',
            },
            error: null,
            change_records: [],
        }, actionId, 'codrive.requirement.update', undefined, {
            target: { type: 'requirement', id: '188' },
            arguments: { requirement_id: '188', patch: { priority: 'P1' } },
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({ ok: true, error: null });
    });

    it('编号对不上的响应仍然要拒——不是放弃校验', () => {
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: {
                id: '1bd40aba-0e84-4568-9d65-f39fabd8b187',
                requirement_no: 'REQ-999',
                title: '别的需求',
                description: '',
                priority: 'P1',
                owner_user_id: 'user-1',
                updated_at: '2026-09-21T07:16:32Z',
            },
            error: null,
            change_records: [],
        }, actionId, 'codrive.requirement.update', undefined, {
            target: { type: 'requirement', id: 'REQ-188' },
            arguments: { requirement_id: 'REQ-188', patch: { priority: 'P1' } },
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: false,
            error: { code: 'DELIVERY_STATUS_UNKNOWN' },
        });
    });

    /**
     * 2026-09-21 test 实测 work_item.create：requirement_id 传 REQ-188 回
     * DELIVERY_STATUS_UNKNOWN，而 action.result 是 succeeded、工作项真的建出来了；
     * 传 uuid 则 ok=true。模型看到"失败"会重试 → **建出重复工作项**。
     * 后端 CreateWorkItem / CompleteNode / AdvanceStage / PassGate 都会先解析编号。
     */
    it('用 REQ- 编号建工作项时，响应不能因为编号≠uuid 被判成不匹配', () => {
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: {
                id: 'wi-1',
                work_item_id: 'wi-1',
                requirement_id: '1bd40aba-0e84-4568-9d65-f39fabd8b187',
                node_id: 'node-1',
                title: '契约探针',
                description: '',
                priority: 'P2',
                assignee_user_id: 'user-1',
                status: 'pending',
                planned_start_at: null,
                planned_end_at: null,
                estimate_days: null,
                updated_at: '2026-09-21T08:00:00Z',
            },
            error: null,
            change_records: [],
        }, actionId, 'codrive.work_item.create', undefined, {
            target: { type: 'requirement', id: 'REQ-188' },
            arguments: { requirement_id: 'REQ-188', node_id: 'node-1', title: '契约探针' },
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({ ok: true, error: null });
    });

    it('节点流转用 REQ- 编号同样不该被判成不匹配', () => {
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: {
                requirement_id: '1bd40aba-0e84-4568-9d65-f39fabd8b187',
                node_id: 'node-1',
                status: 'done',
                completed_by_user_id: 'user-1',
                requirement_status: 'in_progress',
                current_phase_code: 'DEV',
                completed_at: '2026-09-21T08:00:00Z',
            },
            error: null,
            change_records: [],
        }, actionId, 'codrive.node.transition', undefined, {
            target: { type: 'requirement', id: 'REQ-188' },
            arguments: { requirement_id: 'REQ-188', node_id: 'node-1', transition: 'complete' },
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({ ok: true, error: null });
    });

    /** node_id 是强关联键，对不上仍然要拒——这条修复不是放弃校验。 */
    it('节点对不上的响应仍然要拒', () => {
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: {
                requirement_id: '1bd40aba-0e84-4568-9d65-f39fabd8b187',
                node_id: 'node-OTHER',
                status: 'done',
                completed_by_user_id: 'user-1',
                requirement_status: 'in_progress',
                current_phase_code: 'DEV',
                completed_at: '2026-09-21T08:00:00Z',
            },
            error: null,
            change_records: [],
        }, actionId, 'codrive.node.transition', undefined, {
            target: { type: 'requirement', id: 'REQ-188' },
            arguments: { requirement_id: 'REQ-188', node_id: 'node-1', transition: 'complete' },
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: false,
            error: { code: 'DELIVERY_STATUS_UNKNOWN' },
        });
    });

    /**
     * 给稳定 ID（uuid）时照旧逐字比对 requirement_id，对不上要拒。
     * 注意别拿 `req-1` 这种当"稳定 ID"写用例——它本身就长得像 REQ-1 编号，
     * 会被 looksLikeEntityNumber 正确命中，用例就测不到想测的分支了。
     */
    it('给稳定 ID（uuid）却与返回不符，仍然要拒', () => {
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: {
                requirement_id: '00000000-0000-0000-0000-0000000000ff',
                node_id: 'node-1',
                status: 'done',
                completed_by_user_id: 'user-1',
                requirement_status: 'in_progress',
                current_phase_code: 'DEV',
                completed_at: '2026-09-21T08:00:00Z',
            },
            error: null,
            change_records: [],
        }, actionId, 'codrive.node.transition', undefined, {
            target: { type: 'requirement', id: '1bd40aba-0e84-4568-9d65-f39fabd8b187' },
            arguments: {
                requirement_id: '1bd40aba-0e84-4568-9d65-f39fabd8b187',
                node_id: 'node-1',
                transition: 'complete',
            },
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: false,
            error: { code: 'DELIVERY_STATUS_UNKNOWN' },
        });
    });

    /**
     * bug.get 早就在 describe 里明说接受 BUG-XXXX，模型自然会照着用。后端
     * UpdateBug / RemindBug 现在也解析编号，**写入真的发生**，返回的却是 uuid——
     * 硬比必然不等，一次已经落库的写入会被判成不匹配、回 DELIVERY_STATUS_UNKNOWN。
     * 与 requirement / work_item 是同一族，改法一致。
     */
    it("用 BUG- 编号改 Bug，响应按编号也要认得出来", () => {
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: {
                id: '3f1c9d84-1f3a-4a4f-9d0c-2b5f7c1e77aa',
                bug_no: 'BUG-101',
                title: '登录失败',
                status: 'open',
                severity: 'major',
                updated_by_user_id: 'user-1',
                resolution: null,
                work_items: [],
            },
            error: null,
            change_records: [],
        }, actionId, 'codrive.bug.update', undefined, {
            target: { type: 'bug', id: "BUG-101" },
            arguments: {"bug_id": "BUG-101", "patch": {"severity": "major"}},
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({ ok: true, error: null });
    });

    it("只给数字的编号写法同样认得出来", () => {
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: {
                id: '3f1c9d84-1f3a-4a4f-9d0c-2b5f7c1e77aa',
                bug_no: 'BUG-101',
                title: '登录失败',
                status: 'open',
                severity: 'major',
                updated_by_user_id: 'user-1',
                resolution: null,
                work_items: [],
            },
            error: null,
            change_records: [],
        }, actionId, 'codrive.bug.update', undefined, {
            target: { type: 'bug', id: "101" },
            arguments: {"bug_id": "101", "patch": {"severity": "major"}},
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({ ok: true, error: null });
    });

    /** 不是放弃校验：编号对不上仍然要拒。 */
    it("编号对不上的 Bug 响应要拒", () => {
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: {
                id: '3f1c9d84-1f3a-4a4f-9d0c-2b5f7c1e77aa',
                bug_no: 'BUG-999',
                title: '登录失败',
                status: 'open',
                severity: 'major',
                updated_by_user_id: 'user-1',
                resolution: null,
                work_items: [],
            },
            error: null,
            change_records: [],
        }, actionId, 'codrive.bug.update', undefined, {
            target: { type: 'bug', id: "BUG-101" },
            arguments: {"bug_id": "BUG-101", "patch": {"severity": "major"}},
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({ ok: false, error: { code: 'DELIVERY_STATUS_UNKNOWN' } });
    });

    /** 给稳定 ID 时照旧逐字比对。 */
    it("给稳定 ID 却与返回不符，仍然要拒", () => {
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: {
                id: '3f1c9d84-1f3a-4a4f-9d0c-2b5f7c1e77aa',
                bug_no: 'BUG-101',
                title: '登录失败',
                status: 'open',
                severity: 'major',
                updated_by_user_id: 'user-1',
                resolution: null,
                work_items: [],
            },
            error: null,
            change_records: [],
        }, actionId, 'codrive.bug.update', undefined, {
            target: { type: 'bug', id: "00000000-0000-0000-0000-0000000000ff" },
            arguments: {"bug_id": "00000000-0000-0000-0000-0000000000ff", "patch": {"severity": "major"}},
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({ ok: false, error: { code: 'DELIVERY_STATUS_UNKNOWN' } });
    });

    /** 催办同理；调用方给 uuid 时后端回的 bug_no 是空串，按 id 逐字比对仍成立。 */
    it("用 BUG- 编号催办，响应按编号认得出来", () => {
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: {
                bug_id: '3f1c9d84-1f3a-4a4f-9d0c-2b5f7c1e77aa',
                bug_no: 'BUG-101',
                sent: true,
                target_user_id: 'user-1',
                target_user_name: '某人',
            },
            error: null,
            change_records: [],
        }, actionId, 'codrive.bug.remind', undefined, {
            target: { type: 'bug', id: "BUG-101" },
            arguments: {"bug_id": "BUG-101"},
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({ ok: true, error: null });
    });

    it("催办给稳定 ID 时 bug_no 为空串也要通过", () => {
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: {
                bug_id: '3f1c9d84-1f3a-4a4f-9d0c-2b5f7c1e77aa',
                bug_no: '',
                sent: true,
                target_user_id: 'user-1',
                target_user_name: '某人',
            },
            error: null,
            change_records: [],
        }, actionId, 'codrive.bug.remind', undefined, {
            target: { type: 'bug', id: "3f1c9d84-1f3a-4a4f-9d0c-2b5f7c1e77aa" },
            arguments: {"bug_id": "3f1c9d84-1f3a-4a4f-9d0c-2b5f7c1e77aa"},
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({ ok: true, error: null });
    });

    it('rejects a scalar stored success as an unavailable action result', () => {
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: 'corrupt',
            error: null,
            change_records: [],
        }, actionId, undefined, storedActionResultUnavailable);

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: false,
            status: 'failed',
            error: { code: 'INTERNAL_ERROR' },
        });
    });

    it('fails closed when a valid response belongs to another requested target', () => {
        const response = toBackendWriteToolResult(
            requirementUpdateEnvelope(),
            actionId,
            'codrive.requirement.update',
            undefined,
            {
                target: { type: 'requirement', id: 'req-2' },
                arguments: { requirement_id: 'req-2', patch: { priority: 'P1' } },
            },
        );
        expect(JSON.parse(response.content[0].text).error.code).toBe('DELIVERY_STATUS_UNKNOWN');
    });


    it('preserves backend-owned astral Unicode text', () => {
        const response = toBackendWriteToolResult(requirementUpdateEnvelope({
            result: {
                ...requirementUpdateEnvelope().result,
                title: '😀'.repeat(500),
            },
        }), actionId, 'codrive.requirement.update');
        expect(JSON.parse(response.content[0].text).ok).toBe(true);
    });

    it('preserves backend-owned change record fields without an MCP allowlist', () => {
        const response = toBackendWriteToolResult(requirementUpdateEnvelope({
            change_records: [{ field: 'new_backend_field', before: 'a', after: 'b' }],
        }), actionId, 'codrive.requirement.update');
        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: true,
            change_records: [{ field: 'new_backend_field', before: 'a', after: 'b' }],
            error: null,
        });
    });

    it('preserves an unknown stored error code and its diagnostic details', () => {
        const response = toBackendWriteToolResult({
            ok: false,
            status: 'failed',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: null,
            error: {
                code: 'SQL_DRIVER_ERROR',
                message: 'postgres://user:secret@db',
                details: { sqlstate: '23505' },
            },
            change_records: [],
        }, actionId, undefined, storedActionResultUnavailable);
        const text = response.content[0].text;
        expect(JSON.parse(text).error).toEqual({
            code: 'SQL_DRIVER_ERROR',
            message: 'postgres://user:secret@db',
            details: { sqlstate: '23505' },
        });
        expect(text).toContain('secret');
    });

    it('preserves a confirmed failed action error when ancillary fields drift', () => {
        const response = toBackendWriteToolResult({
            ok: false,
            status: 'failed',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: { id: 'wrong-object' },
            error: {
                code: 'INTEGRATION_FAILED',
                message: 'Lark rejected the request',
                details: { lark_code: 230001 },
            },
            change_records: [{ field: 'new_backend_field', before: 'a', after: 'b' }],
        }, actionId, 'codrive.requirement.update', storedActionResultUnavailable, {
            target: { type: 'requirement', id: 'req-1' },
            arguments: { requirement_id: 'req-1' },
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: false,
            status: 'failed',
            action_id: actionId,
            result: null,
            error: {
                code: 'INTEGRATION_FAILED',
                message: 'Lark rejected the request',
                details: { lark_code: 230001 },
            },
        });
        expect(JSON.parse(response.content[0].text)).toMatchObject({
            change_records: [{ field: 'new_backend_field', before: 'a', after: 'b' }],
        });
    });

    it('drops an unknown stored failed result without replacing backend diagnostics', () => {
        const response = toBackendWriteToolResult({
            ok: false,
            status: 'failed',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: { backend_partial: { attempted: true } },
            error: {
                code: 'BACKEND_RULE_REJECTED',
                message: 'Backend rejected the operation',
                details: { field: 'status' },
            },
            change_records: [],
        }, actionId, undefined, storedActionResultUnavailable);

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: false,
            status: 'failed',
            action_id: actionId,
            result: null,
            error: {
                code: 'BACKEND_RULE_REJECTED',
                message: 'Backend rejected the operation',
                details: { field: 'status' },
            },
        });
    });

    it('preserves stage-specific fields when reading a stored action result', () => {
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: {
                requirement_id: 'req-1',
                node_id: 'node-1',
                status: 'done',
                completed_by_user_id: 'u1',
                requirement_status: 'in_progress',
                current_phase_code: 'RELEASE',
                completed_at: '2026-07-16T00:00:00Z',
                from_phase_code: 'DEVELOPMENT',
                to_phase_code: 'RELEASE',
                advanced: true,
            },
            error: null,
            change_records: [{
                field: 'requirement.current_phase_code',
                before: 'DEVELOPMENT',
                after: 'RELEASE',
            }],
        }, actionId, undefined, storedActionResultUnavailable);

        expect(JSON.parse(response.content[0].text).result).toMatchObject({
            from_phase_code: 'DEVELOPMENT',
            to_phase_code: 'RELEASE',
            advanced: true,
        });
    });

});

// REQ-3774 D：改派的写结果契约。
// 相关性判据缺失或写错，后果是 backend 明明写成功了、MCP 却回 DELIVERY_STATUS_UNKNOWN——
// 库里改了而模型以为没成，用户重试再改一遍。requirement.create 的 project_id、
// activity.save 的 object_id、artifact.upload.complete 都各踩过一次，这里一并钉死。
describe('codrive.node.assign write result contract', () => {
    const NODE_A = 'node-a';
    const NODE_B = 'node-b';
    // 需求 ID 用真实形状的稳定 ID：'req-1' 这种假数据恰好长得像 REQ-1 编号
    // （looksLikeEntityNumber 认它），会让"给稳定 ID 时逐字比对"那条用例失去意义。
    const REQ_ID = '3f9a1c04-7b2e-4d51-8a63-0c5d7e91b204';
    const OTHER_REQ_ID = '8c1d2e3f-4a5b-4c6d-9e70-1f2a3b4c5d6e';

    function assignEnvelope(nodes: Array<Record<string, unknown>>, requirementId = REQ_ID) {
        return {
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result: { requirement_id: requirementId, nodes },
            error: null,
            change_records: [],
        };
    }

    const nodeRow = (nodeId: string) => ({
        node_id: nodeId,
        before_member_user_ids: ['user-old'],
        member_user_ids: ['user-new'],
        primary_assignee_user_id: 'user-new',
    });

    function run(envelope: unknown, args: Record<string, unknown>): McpToolResult {
        return toBackendWriteToolResult(envelope as never, actionId, 'codrive.node.assign', undefined, {
            target: { type: 'requirement', id: String(args.requirement_id) },
            arguments: args,
        });
    }

    it('节点集合对得上就接受，顺序不同也算对得上', () => {
        const response = run(assignEnvelope([nodeRow(NODE_B), nodeRow(NODE_A)]), {
            requirement_id: REQ_ID,
            assignments: [
                { node_id: NODE_A, member_user_ids: ['user-new'] },
                { node_id: NODE_B, member_user_ids: ['user-new'] },
            ],
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: true,
            result: { requirement_id: REQ_ID, nodes: [{ node_id: NODE_B }, { node_id: NODE_A }] },
        });
    });

    it('调用方给 REQ 编号时，不因为返回的是解析后的稳定 ID 就判成不匹配', () => {
        const response = run(assignEnvelope([nodeRow(NODE_A)], REQ_ID), {
            requirement_id: 'REQ-3774',
            assignments: [{ node_id: NODE_A, member_user_ids: ['user-new'] }],
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({ ok: true });
    });

    it('返回的节点与请求的对不上时拒绝，不把别的改派结果当成本次的', () => {
        const response = run(assignEnvelope([nodeRow('node-other')]), {
            requirement_id: REQ_ID,
            assignments: [{ node_id: NODE_A, member_user_ids: ['user-new'] }],
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            error: { code: 'DELIVERY_STATUS_UNKNOWN' },
        });
    });

    it('返回的节点数与请求的对不上时拒绝', () => {
        const response = run(assignEnvelope([nodeRow(NODE_A)]), {
            requirement_id: REQ_ID,
            assignments: [
                { node_id: NODE_A, member_user_ids: ['user-new'] },
                { node_id: NODE_B, member_user_ids: ['user-new'] },
            ],
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            error: { code: 'DELIVERY_STATUS_UNKNOWN' },
        });
    });

    it('调用方给稳定 ID 时仍逐字比对需求', () => {
        const response = run(assignEnvelope([nodeRow(NODE_A)], OTHER_REQ_ID), {
            requirement_id: REQ_ID,
            assignments: [{ node_id: NODE_A, member_user_ids: ['user-new'] }],
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            error: { code: 'DELIVERY_STATUS_UNKNOWN' },
        });
    });

    it('改派前的成员必须原样保留在返回体里——它是"整体替换"语义的安全网', () => {
        const response = run(assignEnvelope([{
            node_id: NODE_A,
            before_member_user_ids: ['user-old-1', 'user-old-2'],
            member_user_ids: ['user-new'],
            primary_assignee_user_id: 'user-new',
        }]), {
            requirement_id: REQ_ID,
            assignments: [{ node_id: NODE_A, member_user_ids: ['user-new'] }],
        });

        expect(JSON.parse(response.content[0].text).result.nodes[0].before_member_user_ids)
            .toEqual(['user-old-1', 'user-old-2']);
    });
});

// REQ-3774 E：审查处理的写结果契约。
describe('codrive.review.act write result contract', () => {
    function run(result: Record<string, unknown>, args: Record<string, unknown>): McpToolResult {
        return toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result_ref: `/api/agent/actions/${actionId}/result`,
            result,
            error: null,
            change_records: [],
        } as never, actionId, 'codrive.review.act', undefined, {
            target: { type: 'work_item', id: String(args.work_item_id) },
            arguments: args,
        });
    }

    it('工作项 + 动作 + 问题项三者都对得上才认', () => {
        const response = run(
            { work_item_id: 'wi-1', action: 'apply_finding', finding_id: 'f-1', status: 'applied' },
            { work_item_id: 'wi-1', action: 'apply_finding', finding_id: 'f-1' },
        );
        expect(JSON.parse(response.content[0].text)).toMatchObject({ ok: true, result: { status: 'applied' } });
    });

    it('动作对不上时拒绝，不把上一次动作的结果当成本次的', () => {
        const response = run(
            { work_item_id: 'wi-1', action: 'confirm_all', status: 'accepted' },
            { work_item_id: 'wi-1', action: 'apply_finding', finding_id: 'f-1' },
        );
        expect(JSON.parse(response.content[0].text)).toMatchObject({ error: { code: 'DELIVERY_STATUS_UNKNOWN' } });
    });

    it('问题项对不上时拒绝', () => {
        const response = run(
            { work_item_id: 'wi-1', action: 'apply_finding', finding_id: 'f-other', status: 'applied' },
            { work_item_id: 'wi-1', action: 'apply_finding', finding_id: 'f-1' },
        );
        expect(JSON.parse(response.content[0].text)).toMatchObject({ error: { code: 'DELIVERY_STATUS_UNKNOWN' } });
    });

    it('异步动作的 accepted 是合法状态，不在这一层被粉饰成成功', () => {
        const response = run(
            { work_item_id: 'wi-1', action: 'confirm_all', status: 'accepted' },
            { work_item_id: 'wi-1', action: 'confirm_all' },
        );
        expect(JSON.parse(response.content[0].text)).toMatchObject({ ok: true, result: { status: 'accepted' } });
    });

    // 2026-09-22 第三轮 P0：角色协同确认是同步落库的，状态词要与异步的 accepted 分开。
    it('角色协同确认回 confirmed，不与异步的 accepted 混为一谈', () => {
        const response = run(
            { work_item_id: 'wi-c', action: 'confirm', status: 'confirmed' },
            { work_item_id: 'wi-c', action: 'confirm' },
        );
        expect(JSON.parse(response.content[0].text)).toMatchObject({ ok: true, result: { status: 'confirmed' } });
    });

    it('协同确认的 retry 与质量审查的 retry 同名，仍按动作逐一对上', () => {
        const ok = run(
            { work_item_id: 'wi-c', action: 'retry', status: 'accepted' },
            { work_item_id: 'wi-c', action: 'retry' },
        );
        expect(JSON.parse(ok.content[0].text)).toMatchObject({ ok: true, result: { status: 'accepted' } });
        // 反证：请求 confirm 却回 retry 的结果，仍然要被判成对不上。
        const bad = run(
            { work_item_id: 'wi-c', action: 'retry', status: 'accepted' },
            { work_item_id: 'wi-c', action: 'confirm' },
        );
        expect(JSON.parse(bad.content[0].text)).toMatchObject({ error: { code: 'DELIVERY_STATUS_UNKNOWN' } });
    });

    it('重复处理返回 already_applied，同样是合法状态', () => {
        const response = run(
            { work_item_id: 'wi-1', action: 'apply_finding', finding_id: 'f-1', status: 'already_applied', resolved_as: 'apply' },
            { work_item_id: 'wi-1', action: 'apply_finding', finding_id: 'f-1' },
        );
        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: true, result: { status: 'already_applied', resolved_as: 'apply' },
        });
    });

    /**
     * 「写成功却报失败」这一族的**第 6 例**，2026-09-22 test e2e 实测抓到：
     * lark_chat.save 第一版写成 entityRefMatches(ref, uuid, undefined)——那个函数
     * 第三参不是字符串时直接返回 false，等于永远不匹配。四个写动作全部真的生效了
     * （群真建出来了、绑定读回都对），信封却条条回 DELIVERY_STATUS_UNKNOWN。
     */
    describe('codrive.lark_chat.save 的对象匹配', () => {
        const uuid = '9bbffcc2-9cf7-426e-af1f-c329355a25bf';
        // 真实签名是 (tool, result, request{target,arguments})，不是三个平铺参数。
        const matches = (args: Record<string, unknown>, result: Record<string, unknown>) =>
            writeResultMatchesRequest('codrive.lark_chat.save', result, {
                target: { type: String(args.object_type), id: String(args.object_id) },
                arguments: args,
            });

        it('请求给编号、返回给 uuid：算命中', () => {
            for (const ref of ['REQ-3546', '3546', 'PRJ-0851', '851']) {
                expect(
                    matches({ object_type: 'requirement', object_id: ref }, { object_type: 'requirement', object_id: uuid, action: 'bind', bound: true }),
                    `${ref} 应算命中`,
                ).toBe(true);
            }
        });

        it('请求给 uuid：逐字比对照旧生效', () => {
            expect(matches({ object_type: 'requirement', object_id: uuid }, { object_type: 'requirement', object_id: uuid, action: 'bind', bound: true })).toBe(true);
            expect(matches({ object_type: 'requirement', object_id: uuid }, { object_type: 'requirement', object_id: 'another-uuid', action: 'bind', bound: true })).toBe(false);
        });

        it('对象类型串了要判错：需求的群不能当成项目的群', () => {
            expect(matches({ object_type: 'requirement', object_id: 'REQ-3546' }, { object_type: 'project', object_id: uuid, action: 'bind', bound: true })).toBe(false);
        });
    });

});
