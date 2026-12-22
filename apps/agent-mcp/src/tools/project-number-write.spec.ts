import { describe, expect, it } from 'vitest';
import { entityRefMatches } from './entity-ref';
import { toBackendWriteToolResult } from './result';

/**
 * 项目短号「能读不能写」——「写成功却报失败」这一族的第 6 例。
 *
 * 2026-09-22 test e2e 实测：在 Lark 里让 Abee 给 PRJ-0853 打标签，连点两次「确认」，
 * 库里 tags 表 0 条。后端 UpdateProject 当时完全不解析 PRJ-XXXX，而同一天上线的
 * codrive.project.get 已经认了——读写不对称是那条 commit 造出来的。
 *
 * 后端解析上了之后，契约这一层若还按字面比 project_id，就会把一次真的写入判成
 * DELIVERY_STATUS_UNKNOWN。两件事必须一起做，这组用例把两侧都钉住。
 */

const actionId = '11111111-1111-4111-8111-111111111111';

function projectResult(overrides: Record<string, unknown> = {}) {
    return {
        id: 'project-1', project_key: 'PROJECT', project_no: 'PRJ-0853', project_code: '',
        name: 'Project', description: '', status: 'planning', priority: 'P1', project_type: 'BUSINESS',
        space_id: 'space-1', business_id: '', lead_business_id: '', business_ids: [], owner_user_ids: [],
        planned_delivery_date: null, planned_closed_date: null, approval_date: null, closed_date: null,
        project_closed: false, created_at: '2026-07-16T00:00:00Z', updated_at: '2026-07-16T00:00:00Z',
        ...overrides,
    };
}

function updateEnvelope(requestedProjectId: string) {
    const response = toBackendWriteToolResult({
        ok: true, status: 'succeeded', action_id: actionId, result: projectResult(),
        result_ref: `/api/agent/actions/${actionId}/result`, error: null, change_records: [],
    }, actionId, 'codrive.project.update', undefined, {
        target: { type: 'project', id: requestedProjectId },
        arguments: { project_id: requestedProjectId },
    });
    return JSON.parse(response.content[0].text);
}

describe('entityRefMatches 对项目编号的三种写法', () => {
    it('稳定 ID、完整编号、只给数字都算命中', () => {
        expect(entityRefMatches('project-1', 'project-1', 'PRJ-0853')).toBe(true);
        expect(entityRefMatches('PRJ-0853', 'project-1', 'PRJ-0853')).toBe(true);
        expect(entityRefMatches('853', 'project-1', 'PRJ-0853')).toBe(true);
    });

    it('带前缀但没补零的 PRJ-853 也命中——后端认这种写法，契约不能判它不符', () => {
        expect(entityRefMatches('PRJ-853', 'project-1', 'PRJ-0853')).toBe(true);
    });

    it('跨种类不得混淆：REQ-853 不是 PRJ-0853', () => {
        expect(entityRefMatches('REQ-853', 'project-1', 'PRJ-0853')).toBe(false);
        expect(entityRefMatches('WI-853', 'project-1', 'PRJ-0853')).toBe(false);
    });

    it('编号对不上仍然拒——放宽的是写法，不是校验', () => {
        expect(entityRefMatches('PRJ-0854', 'project-1', 'PRJ-0853')).toBe(false);
        expect(entityRefMatches('PRJ-854', 'project-1', 'PRJ-0853')).toBe(false);
        expect(entityRefMatches('854', 'project-1', 'PRJ-0853')).toBe(false);
        expect(entityRefMatches('project-2', 'project-1', 'PRJ-0853')).toBe(false);
    });
});

describe('codrive.project.update 契约按「稳定 ID 或编号」判定', () => {
    it.each(['project-1', 'PRJ-0853', 'PRJ-853', '853'])('入参 %s 时 envelope 仍为 ok', (ref) => {
        expect(updateEnvelope(ref)).toMatchObject({ ok: true, result: { id: 'project-1' } });
    });

    it('指向别的项目时不得放行', () => {
        expect(updateEnvelope('PRJ-0854').ok).not.toBe(true);
    });
});
