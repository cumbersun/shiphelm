import { afterAll, afterEach, beforeAll, expect, test } from 'vitest';
import { setupServer } from 'msw/node';
import { http, HttpResponse } from 'msw';
import { request } from '@/utils/request';
import { saveMissionAcceptanceResult, applyMissionAcceptanceAction } from '@/api/taskMissionApi';

const origin = 'https://acceptance-contract.test';
const server = setupServer();
const previousBaseURL = request.defaults.baseURL;
beforeAll(() => { request.defaults.baseURL = origin; server.listen({onUnhandledRequest: 'error'}); });
afterEach(() => server.resetHandlers());
afterAll(() => { server.close(); request.defaults.baseURL = previousBaseURL; });

test('MSW 对接真实请求封装：结果响应解包，状态动作透传双版本', async () => {
    const received: Array<unknown> = [];
    server.use(http.put(`${origin}/api/missions/m/acceptance/result`, async ({request: input}) => {
        received.push(await input.json());
        return HttpResponse.json({code: 200, message: 'success', data: {result: 'passed', resultVersion: 1, changed: true}});
    }), http.patch(`${origin}/api/missions/m`, async ({request: input}) => {
        received.push(await input.json());
        return HttpResponse.json({code: 200, message: 'success', data: {id: 'm', taskType: 'acceptance', status: 'completed'}});
    }));
    expect(await saveMissionAcceptanceResult('m', {result: 'passed', expectedVersion: 0, idempotencyKey: 'result-receipt'})).toEqual({result: 'passed', resultVersion: 1, changed: true});
    expect(await applyMissionAcceptanceAction('m', {acceptanceAction: 'complete', expectedResultVersion: 1, idempotencyKey: 'completion-receipt'})).toMatchObject({status: 'completed'});
    expect(received).toEqual([{result: 'passed', expectedVersion: 0, idempotencyKey: 'result-receipt'}, {acceptanceAction: 'complete', expectedResultVersion: 1, idempotencyKey: 'completion-receipt'}]);
});

test('MSW 冲突和拒绝权限经过真实拦截器保留 HTTP 状态', async () => {
    server.use(http.put(`${origin}/api/missions/m/acceptance/result`, () => HttpResponse.json({code: 409, message: '版本冲突'}, {status: 409})), http.patch(`${origin}/api/missions/m`, () => HttpResponse.json({code: 403, message: '无权复核'}, {status: 403})));
    await expect(saveMissionAcceptanceResult('m', {result: 'failed', expectedVersion: 0, idempotencyKey: 'r'})).rejects.toMatchObject({status: 409});
    await expect(applyMissionAcceptanceAction('m', {acceptanceAction: 'complete', expectedResultVersion: 0, idempotencyKey: 'c'})).rejects.toMatchObject({status: 403});
});

test('MSW 详情经真实 Gateway 保留安全整数结果版本与动态能力，不依赖相同毫秒时间', async () => {
    const { createMissionTaskGateway } = await import('./missionTaskGateway');
    const id = '11111111-1111-4111-8111-111111111111';
    const version = Number.MAX_SAFE_INTEGER - 10;
    const context = { spaceId: 'space', userId: 'reviewer', userName: '复核人' };
    const capabilities = (allowed: boolean) => ({
        canSubmitAcceptance: allowed, canComplete: allowed, canManage: allowed,
        canEditMetadata: allowed, canManageDocuments: allowed,
    });
    let revision = 0;
    server.use(http.get(`${origin}/api/missions/${id}`, () => {
        const index = revision++;
        return HttpResponse.json({ code: 200, message: 'success', data: {
            id, spaceId: 'space', missionNo: '123', title: '产品验收复核', taskType: 'acceptance',
            status: 'pending', priority: 'P2', iterationId: '', estimateDays: 1.5,
            description: 'https://acceptance-contract.test/board/requirement',
            plannedStartAt: '2026-11-05T16:00:00Z', plannedEndAt: '2026-11-13T16:00:00Z',
            startedAt: null, completedAt: null, businesses: [], members: [], createdBy: '',
            creator: { userId: '', memberType: '' }, updatedBy: '', createdAt: '2026-11-06T00:30:00+08:00',
            updatedAt: `2026-11-06T00:30:00.00000${index + 1}+08:00`,
            acceptance: { requirementId: 'requirement', role: 'owner', reviewerId: 'reviewer', assignmentState: 'assigned',
                result: index === 0 ? null : 'conditional_passed', resultVersion: version - 2 + index,
                ...capabilities(index === 1) },
        } });
    }));
    const gateway = createMissionTaskGateway();
    const first = await gateway.get(context, id);
    const second = await gateway.get(context, id);
    expect(Date.parse(first.updatedAt)).toBe(Date.parse(second.updatedAt));
    expect(first.version).toBe(Date.parse(first.updatedAt));
    expect(second.version).toBe(Date.parse(second.updatedAt));
    expect(first.acceptance?.resultVersion).toBe(version - 2);
    expect(second.acceptance?.resultVersion).toBe(version - 1);
    expect(first.acceptance).toMatchObject({ result: null, ...capabilities(false) });
    expect(second.acceptance).toMatchObject({ result: 'conditional_passed', ...capabilities(true) });
    for (const task of [first, second]) {
        expect(task).toMatchObject({ startDate: '2026-11-06', endDate: '2026-11-13', permissions: { edit: true, delete: true } });
    }
});

test('MSW 结果写入安全整数原样传输，重试复用请求身份与版本', async () => {
    const version = Number.MAX_SAFE_INTEGER - 10;
    const input = { result: 'conditional_passed' as const, expectedVersion: version, idempotencyKey: 'stable-high-version' };
    const received: unknown[] = [];
    server.use(http.put(`${origin}/api/missions/m/acceptance/result`, async ({ request: command }) => {
        received.push(await command.json());
        return HttpResponse.json({ code: 200, message: 'success', data: { result: 'conditional_passed', resultVersion: version + 1, changed: received.length === 1 } });
    }));
    expect(await saveMissionAcceptanceResult('m', input)).toEqual({ result: 'conditional_passed', resultVersion: version + 1, changed: true });
    expect(await saveMissionAcceptanceResult('m', input)).toEqual({ result: 'conditional_passed', resultVersion: version + 1, changed: false });
    expect(received).toEqual([input, input]);
});
