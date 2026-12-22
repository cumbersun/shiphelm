import { describe, expect, it } from 'vitest';
import { toBackendWriteToolResult } from './result';

const actionId = 'act-1';
const commonNode = {
    requirement_id: 'req-1',
    node_id: 'node-1',
    status: 'done',
    completed_by_user_id: 'user-1',
    requirement_status: 'in_progress',
    current_phase_code: 'RELEASE',
    completed_at: '2026-07-16T00:00:00Z',
};
const workItem = {
    id: 'work-1',
    work_item_id: 'work-1',
    requirement_id: 'req-1',
    node_id: 'node-1',
    title: 'Work item',
    description: '',
    priority: 'P1',
    assignee_user_id: 'user-1',
    status: 'pending',
    planned_start_at: null,
    planned_end_at: null,
    estimate_days: null,
    updated_at: '2026-07-16T00:00:00Z',
};
const project = {
    id: 'project-1',
    project_key: 'PROJECT',
    project_no: 'PRJ-1',
    project_code: 'PRJ-0001',
    name: 'Project',
    description: '',
    status: 'planning',
    priority: 'P1',
    project_type: 'BUSINESS',
    space_id: 'space-1',
    business_id: '',
    lead_business_id: 'business-1',
    business_ids: [],
    owner_user_ids: ['user-1'],
    planned_delivery_date: null,
    planned_closed_date: null,
    approval_date: null,
    closed_date: null,
    project_closed: false,
    created_at: '2026-07-16T00:00:00Z',
    updated_at: '2026-07-16T00:00:00Z',
};

const cases = [
    // REQ-3560：complete 的结果契约。缺相关性分支时它会落到 default:false，
    // 表现为"后端已写入、MCP 却回 DELIVERY_STATUS_UNKNOWN"——本用例把这条钉死。
    {
        tool: 'codrive.artifact.upload.complete',
        target: { type: 'artifact_upload', id: 'upload-1' },
        arguments: { upload_id: 'upload-1' },
        result: {
            artifact_id: 'artifact-1',
            storage_object_id: 'upload-1',
            work_item_id: 'work-1',
            artifact_type: 'FINAL',
            file_name: 'report.pdf',
            format: 'pdf',
            content_type: 'application/pdf',
            size_bytes: 1048576,
            checksum_sha256: 'sha256:abc',
        },
    },
    {
        tool: 'codrive.project.create',
        target: { type: 'space', id: 'space-1' },
        arguments: { space_id: 'space-1' },
        result: project,
    },
    {
        tool: 'codrive.project.update',
        target: { type: 'project', id: 'project-1' },
        arguments: { project_id: 'project-1', patch: { priority: 'P1' } },
        result: project,
    },
    {
        tool: 'codrive.requirement.create',
        target: { type: 'project', id: 'project-1' },
        arguments: { project_id: 'project-1' },
        result: {
            id: 'req-1', requirement_no: 'REQ-1', title: 'Requirement', status: 'in_progress',
            project: { id: 'project-1', name: 'Project' }, created_at: '2026-07-16T00:00:00Z', url: '/requirements/req-1',
        },
    },
    {
        tool: 'codrive.requirement.update',
        target: { type: 'requirement', id: 'req-1' },
        arguments: { requirement_id: 'req-1', patch: { priority: 'P1' } },
        result: {
            id: 'req-1', requirement_no: 'REQ-1', title: 'Requirement', description: '',
            priority: 'P1', owner_user_id: 'user-1', status: 'in_progress', updated_at: '2026-07-16T00:00:00Z',
        },
    },
    {
        tool: 'codrive.bug.create',
        target: { type: 'requirement', id: 'req-1' },
        arguments: { requirement_id: 'req-1' },
        result: {
            id: 'bug-1', bug_no: 'BUG-1', title: 'Bug', status: 'new', severity: 'critical',
            requirement_id: 'req-1', created_by_user_id: 'user-1',
        },
    },
    {
        tool: 'codrive.bug.update',
        target: { type: 'bug', id: 'bug-1' },
        arguments: { bug_id: 'bug-1', patch: { status: 'resolved' } },
        result: {
            id: 'bug-1', bug_no: 'BUG-1', title: 'Bug', status: 'resolved', severity: 'critical',
            requirement_id: 'req-1', updated_by_user_id: 'user-1', resolution: { reason: 'fixed' },
            work_items: [{ id: 'work-1', status: 'completed' }],
        },
    },
    {
        tool: 'codrive.node.transition', target: { type: 'node', id: 'node-1' },
        arguments: { requirement_id: 'req-1', node_id: 'node-1' }, result: commonNode,
    },
    {
        tool: 'codrive.stage.advance', target: { type: 'requirement', id: 'req-1' },
        arguments: { requirement_id: 'req-1', node_id: 'node-1' },
        result: { ...commonNode, from_phase_code: 'DEVELOPMENT', to_phase_code: 'RELEASE', advanced: true },
    },
    {
        tool: 'codrive.gate.pass', target: { type: 'node', id: 'node-1' },
        arguments: { requirement_id: 'req-1', node_id: 'node-1' },
        result: { ...commonNode, decision: 'pass', blocking_bug_count: 0 },
    },
    {
        tool: 'codrive.work_item.create', target: { type: 'node', id: 'node-1' },
        arguments: { requirement_id: 'req-1', node_id: 'node-1' }, result: workItem,
    },
    {
        tool: 'codrive.work_item.delete', target: { type: 'work_item', id: 'work-1' },
        arguments: { work_item_id: 'work-1' }, result: { ...workItem, deleted: true },
    },
    {
        tool: 'codrive.work_item.update', target: { type: 'work_item', id: 'work-1' },
        arguments: { work_item_id: 'work-1', patch: { priority: 'P1' } }, result: workItem,
    },
    {
        tool: 'codrive.bug.remind', target: { type: 'bug', id: 'bug-1' },
        arguments: { bug_id: 'bug-1' },
        result: {
            bug_id: 'bug-1', sent: true, target_user_id: 'user-1', target_user_name: 'Owner',
        },
    },
] as const;

describe('write result catalog fixtures', () => {
    it.each(cases)('accepts the $tool public result contract', (fixture) => {
        const { tool, target, result } = fixture;
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result,
            result_ref: `/api/agent/actions/${actionId}/result`,
            error: null,
            change_records: [],
        }, actionId, tool, undefined, { target, arguments: fixture.arguments });
        expect(JSON.parse(response.content[0].text)).toMatchObject({ ok: true, action_id: actionId });
    });

    it('flags an artifact upload result that does not match the requested upload_id', () => {
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result: {
                artifact_id: 'artifact-1',
                storage_object_id: 'some-other-upload',
                work_item_id: 'work-1',
                artifact_type: 'FINAL',
                file_name: 'report.pdf',
                format: 'pdf',
                content_type: 'application/pdf',
                size_bytes: 1048576,
            },
            result_ref: `/api/agent/actions/${actionId}/result`,
            error: null,
            change_records: [],
        }, actionId, 'codrive.artifact.upload.complete', undefined, {
            target: { type: 'artifact_upload', id: 'upload-1' },
            arguments: { upload_id: 'upload-1' },
        });
        expect(JSON.parse(response.content[0].text)).toMatchObject({ ok: false });
    });

    it('does not turn a committed write into delivery unknown because backend text is long', () => {
        const longTitle = '需'.repeat(501);
        const longDescription = '描'.repeat(10001);
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result: {
                ...workItem,
                title: longTitle,
                description: longDescription,
            },
            result_ref: `/api/agent/actions/${actionId}/result`,
            error: null,
            change_records: [{ field: 'description', before: '', after: longDescription }],
        }, actionId, 'codrive.work_item.create', undefined, {
            target: { type: 'node', id: 'node-1' },
            arguments: { requirement_id: 'req-1', node_id: 'node-1' },
        });

        expect(JSON.parse(response.content[0].text)).toMatchObject({
            ok: true,
            result: { title: longTitle, description: longDescription },
            change_records: [{ field: 'description', before: '', after: longDescription }],
        });
    });

    it('does not impose MCP-only collection limits on committed Bug updates', () => {
        const workItems = Array.from({ length: 101 }, (_, index) => ({
            id: `work-${index}`,
            status: 'completed' as const,
        }));
        const changeRecords = workItems.map((item) => ({
            field: `work_items.${item.id}.status`,
            before: 'pending',
            after: 'completed',
        }));
        const response = toBackendWriteToolResult({
            ok: true,
            status: 'succeeded',
            action_id: actionId,
            result: {
                id: 'bug-1', bug_no: 'BUG-1', title: 'Bug', status: 'resolved', severity: 'critical',
                requirement_id: 'req-1', updated_by_user_id: 'user-1', resolution: { reason: 'fixed' },
                work_items: workItems,
            },
            result_ref: `/api/agent/actions/${actionId}/result`,
            error: null,
            change_records: changeRecords,
        }, actionId, 'codrive.bug.update', undefined, {
            target: { type: 'bug', id: 'bug-1' },
            arguments: { bug_id: 'bug-1', patch: { status: 'resolved' } },
        });

        const envelope = JSON.parse(response.content[0].text);
        expect(envelope.ok).toBe(true);
        expect(envelope.result.work_items).toHaveLength(101);
        expect(envelope.change_records).toHaveLength(101);
    });
});
