import { describe, expect, it, vi } from 'vitest';
import { MissionListTool, MissionGetTool, SaveMissionTool, DeleteMissionTool } from './mission.tools';
import { userContext } from '../auth/user-context';
import { AgentApiError } from '../backend/agent-api-error';

const ID = '11111111-1111-4111-8111-111111111111';
const SPACE = '22222222-2222-4222-8222-222222222222';
const BIZ = '33333333-3333-4333-8333-333333333333';
export const missionFixture = {
    id: ID, spaceId: SPACE, missionNo: 'MIS-0001', title: '验收', description: '', priority: 'P2', status: 'pending',
    iterationId: '', assigneeUserId: ID, estimateDays: null, plannedStartAt: null, plannedEndAt: null,
    startedAt: null, completedAt: null, businesses: [{ businessId: BIZ, businessType: 'LEAD' }],
    members: [{ userId: ID, memberType: 'OWNER', username: '本人' }], creator: {}, createdBy: ID, updatedBy: ID,
    createdAt: '2026-11-06T00:00:00Z', updatedAt: '2026-11-06T00:00:00.123456Z', url: 'https://example.test/tasks',
};

describe('Mission MCP contracts', () => {
    it('save creates using business fields; server defaults actor/space/priority, never inventing them', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({}) };
        const api = { request: vi.fn().mockResolvedValue({ resolution: 'resolved', entity: { entity_type: 'business', id: BIZ, display_name: '平台业务线' }, candidates: [] }) };
        await new SaveMissionTool(executor as never, api as never).handle({ title: '验收', lead_business_id: BIZ, mission_info: '业务说明' });
        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            tool: 'codrive.mission.create', method: 'POST', arguments: { title: '验收', lead_business_id: BIZ, description: '业务说明' },
        }));
        expect(api.request).not.toHaveBeenCalledWith('GET', expect.stringContaining('user'));
    });
    it('forwards explicit body format and retains dynamic get capabilities', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({}) };
        const api = { request: vi.fn().mockResolvedValue({ ...missionFixture, version: missionFixture.updatedAt, allowed_actions: ['update'], allowed_status_transitions: ['completed'], field_rules: {}, blocked_reasons: {} }) };
        await new SaveMissionTool(executor as never, api as never).handle({ id: ID, mission_info: '**正文**', mission_info_format: 'markdown' });
        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({ arguments: expect.objectContaining({ patch: { description: '**正文**', description_format: 'markdown' } }) }));
        expect(JSON.stringify(await new MissionGetTool(api as never).handle({ id: ID }))).toContain('allowed_status_transitions');
    });
    it('pins the page space into confirmation and idempotency arguments before create', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({}) };
        const api = { request: vi.fn().mockImplementation((_method: string, _path: string, args: { entity_types: string[]; query: string }) =>
            Promise.resolve({ resolution: 'resolved', entity: { entity_type: args.entity_types[0], id: args.query, display_name: '已核实名称' }, candidates: [] })) };
        await userContext.run({ token: 'test', requestId: 'test', spaceId: SPACE }, () =>
            new SaveMissionTool(executor as never, api as never).handle({ title: '验收', lead_business_id: BIZ }));
        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            target: { type: 'space', id: SPACE }, arguments: { title: '验收', lead_business_id: BIZ, space_id: SPACE },
        }));
    });
    it('save updates only requested fields with the exact read version', async () => {
        const executor = { execute: vi.fn().mockResolvedValue({}) };
        const api = { request: vi.fn().mockResolvedValue(missionFixture) };
        await new SaveMissionTool(executor as never, api as never).handle({ id: 'mis-1', priority: 'P1' });
        expect(executor.execute).toHaveBeenCalledWith(expect.objectContaining({
            arguments: { mission_id: ID, expected_updated_at: missionFixture.updatedAt, patch: { priority: 'P1' } },
        }));
    });
    it.each([{ id: 123 }, { title: 123 }, { title: 'x', lead_business_id: BIZ, status: 'canceled' }, { id: ID, assignee_user_id: null }])('rejects malformed transport input without writing: %j', async input => {
        const executor = { execute: vi.fn() };
        await new SaveMissionTool(executor as never, { request: vi.fn() } as never).handle(input);
        expect(executor.execute).not.toHaveBeenCalled();
    });
    it('passes statistics to one backend aggregate call, not a detail paging loop', async () => {
        const api = { request: vi.fn().mockResolvedValue({ items: [], total: 0, has_more: false, next_cursor: '', summary: { total: 0 } }) };
        await new MissionListTool(api as never).handle({ space_id: SPACE, summary_only: true, group_by: ['assignee_user'] });
        expect(api.request).toHaveBeenCalledExactlyOnceWith('POST', '/api/agent/missions:search', { space_id: SPACE, summary_only: true, group_by: ['assignee_user'] });
    });
    it('does not write after a mismatched get response', async () => {
        const executor = { execute: vi.fn() };
        const api = { request: vi.fn().mockResolvedValue({ ...missionFixture, missionNo: 'MIS-9999' }) };
        await new DeleteMissionTool(executor as never, api as never).handle({ id: 'MIS-1' });
        expect(executor.execute).not.toHaveBeenCalled();
    });
    it('preserves backend permission denial as an error', async () => {
        const api = { request: vi.fn().mockRejectedValue(new AgentApiError('PERMISSION_DENIED', 'denied', 403)) };
        const result = await new MissionGetTool(api as never).handle({ id: ID });
        expect(JSON.stringify(result)).toContain('PERMISSION_DENIED');
    });
});
