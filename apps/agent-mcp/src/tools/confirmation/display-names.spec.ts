import { describe, expect, it, vi } from 'vitest';
import { confirmationDisplayFields } from './display-names';

describe('confirmationDisplayFields', () => {
    it('shows names for every supported reference while preserving write IDs', async () => {
        const fields = { requirement_id: 'req-1', space_id: 'space-1', assignee_user_ids: ['user-1'] };
        const request = vi.fn(async (_method: string, _path: string, body: { query: string; entity_types: string[] }) => ({
            resolution: 'resolved', candidates: [], entity: {
                entity_type: body.entity_types[0], id: body.query, display_name: `name-${body.query}`,
            },
        }));
        const display = await confirmationDisplayFields(fields, { request } as never);
        expect(display).toEqual({
            requirement_id: 'name-req-1', space_id: 'name-space-1', assignee_user_ids: ['name-user-1'],
        });
        expect(fields).toEqual({ requirement_id: 'req-1', space_id: 'space-1', assignee_user_ids: ['user-1'] });
        expect(request).toHaveBeenCalledWith('POST', '/api/agent/entities:resolve', {
            query: 'req-1', entity_types: ['requirement'], limit: 2,
        });
    });

    it('does not show an unrelated entity or raw ID as a name', async () => {
        const request = vi.fn(async () => ({
            resolution: 'resolved', candidates: [], entity: { entity_type: 'requirement', id: 'other', display_name: 'Wrong' },
        }));
        await expect(confirmationDisplayFields({ requirement_id: 'req-1' }, { request } as never))
            .rejects.toThrow('名称无法确认');
    });

    it('shows the exact requirement number when resolution returns its stable ID', async () => {
        const request = vi.fn(async () => ({
            resolution: 'resolved', candidates: [], entity: {
                entity_type: 'requirement', id: '406a5cfb-aef8-4c4a-9dcb-2aa8a894a1ce',
                display_name: '群聊摘要自然日与短窗口一致性验收', secondary_text: 'REQ-3981',
            },
        }));
        await expect(confirmationDisplayFields({ requirement_id: 'REQ-3981' }, { request } as never))
            .resolves.toEqual({ requirement_id: '群聊摘要自然日与短窗口一致性验收' });
    });

    it.each(['BUG-3547', '3547'])('verifies the Bug number %s against the resolver receipt', async (bug_id) => {
        const bug = {
            entity_type: 'bug', id: '406a5cfb-aef8-4c4a-9dcb-2aa8a894a1ce',
            display_name: '截图附件验收', secondary_text: 'BUG-3547',
        };
        const request = vi.fn().mockResolvedValue({ resolution: 'resolved', candidates: [], entity: bug });
        const fields = { bug_id };
        await expect(confirmationDisplayFields(fields, { request } as never)).resolves.toEqual({ bug_id: bug.display_name });
        expect(fields.bug_id).toBe(bug_id);
        expect(request).toHaveBeenCalledWith('POST', '/api/agent/entities:resolve', { query: bug_id, entity_types: ['bug'], limit: 2 });
    });

    it.each(['BUG-3548', 'REQ-3547', undefined])('rejects an unverified Bug number (%s)', async (secondary_text) => {
        const request = vi.fn().mockResolvedValue({ resolution: 'resolved', candidates: [], entity: {
            entity_type: 'bug', id: 'BUG-3547', display_name: '不同编号', secondary_text,
        } });
        await expect(confirmationDisplayFields({ bug_id: 'BUG-3547' }, { request } as never))
            .rejects.toThrow('名称无法确认');
    });

    it('resolves nested member and assignee changes in confirmation only', async () => {
        const fields = { member_changes: [{ operation: 'add', user_ids: ['user-1'] }],
            assignee_change: { operation: 'replace_all', user_ids: ['user-1'] } };
        const request = vi.fn(async (_method: string, _path: string, body: { query: string; entity_types: string[] }) => ({
            resolution: 'resolved', candidates: [], entity: {
                entity_type: body.entity_types[0], id: body.query, display_name: '张三',
            },
        }));
        const display = await confirmationDisplayFields(fields, { request } as never);
        expect(display.member_changes).toContain('张三');
        expect(display.assignee_change).toContain('张三');
        expect(JSON.stringify(fields)).toContain('user-1');
    });
});


describe('project confirmation reference resolution', () => {
    const project = { entity_type: 'project', id: '879c6f84-515a-4ae1-989d-eb4c765382b3',
        display_name: '项目等级验证', secondary_text: 'PRJ-0944' };
    it.each(['PRJ-0944', 'prj-0944', 'PRJ-944', '944', '0944', ' PRJ-944 '])(
        'resolves %s by canonical number without changing write IDs', async (ref) => {
            const request = vi.fn().mockResolvedValue({ resolution: 'resolved', candidates: [], entity: project });
            const fields = { project_id: ref };
            await expect(confirmationDisplayFields(fields, { request } as never))
                .resolves.toEqual({ project_id: project.display_name });
            expect(request).toHaveBeenCalledWith('POST', '/api/agent/entities:resolve', {
                query: 'PRJ-0944', entity_types: ['project'], limit: 2,
            });
            expect(fields.project_id).toBe(ref);
        },
    );
    it.each([
        { resolution: 'not_found', entity: null },
        { resolution: 'ambiguous', entity: null, candidates: [project, { ...project, id: 'other' }] },
        { entity: { ...project, secondary_text: 'PRJ-0945' } },
        { entity: { ...project, secondary_text: 'REQ-0944' } },
        { entity: { ...project, secondary_text: undefined } },
        { entity: { ...project, entity_type: 'requirement' } },
        { entity: { ...project, display_name: ' ' } },
        { entity: { ...project, display_name: 'PRJ-0944' } },
        { entity: { ...project, id: 'PRJ-0944', secondary_text: 'PRJ-0945' } },
    ])('rejects an unverified project response %#', async (response) => {
        const request = vi.fn().mockResolvedValue({ resolution: 'resolved', candidates: [], ...response });
        await expect(confirmationDisplayFields({ project_id: 'PRJ-0944' }, { request } as never))
            .rejects.toThrow('名称无法确认');
    });
    it('preserves UUID lookup and rejects resolver errors', async () => {
        const request = vi.fn().mockResolvedValue({ resolution: 'resolved', candidates: [], entity: project });
        await expect(confirmationDisplayFields({ project_id: project.id }, { request } as never))
            .resolves.toEqual({ project_id: project.display_name });
        expect(request.mock.calls[0][2].query).toBe(project.id);
        request.mockRejectedValue(new Error('backend unavailable'));
        await expect(confirmationDisplayFields({ project_id: '944' }, { request } as never))
            .rejects.toThrow('backend unavailable');
    });
});
