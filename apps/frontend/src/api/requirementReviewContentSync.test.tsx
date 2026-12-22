import { createElement, type PropsWithChildren } from 'react';
import { act, cleanup, renderHook, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider, useQueries } from '@tanstack/react-query';
import { AxiosHeaders, type AxiosResponse } from 'axios';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { request } from '@/utils/request';
import { usePatchRequirementMutation } from './requirementApi';
import { requirementInfoReviewQueryKey, useConfirmRequirementInfoReviewMutation, useRequirementInfoReviewQuery, type RequirementInfoReviewDetail } from './requirementReviewApi';
import { createEmptyRequirementInfoReviewValues, resolveRequirementInfoReviewValues } from '@/views/requirement-lifecycle/work-item-execution-v5/requirementInfoReviewModel';

vi.mock('@/utils/request', () => ({ request: { get: vi.fn(), patch: vi.fn(), post: vi.fn() } }));
vi.mock('@/api/activityApi', () => ({
    requirementPatchShouldRefreshActivityTimeline: () => false,
    scheduleActivityTimelineRefresh: vi.fn(),
}));

let client: QueryClient;
const key = requirementInfoReviewQueryKey('work-1');
const oldContent = { title: '旧标题', description: '旧描述' };
const savedContent = { title: '新标题', description: '' };

function review(requirementId = 'req-1', completed = false): RequirementInfoReviewDetail {
    const values = { ...createEmptyRequirementInfoReviewValues(), ...oldContent };
    return {
        workItemId: 'work-1', reviewType: 'REQUIREMENT_INFO_REVIEW',
        taskStatus: completed ? 'completed' : 'in_progress',
        reviewStatus: completed ? 'completed' : 'pending_confirm', aiStatus: 'failed',
        currentRound: { roundId: 'round-1', roundNo: 1, status: 'pending_confirm', manualFallback: true, requirementId },
        latestContent: oldContent,
        sourceSnapshot: {
            editableFields: values,
            contextFields: { project: null, iteration: null, initiatingBusiness: null, leadBusiness: null, proposer: null, owner: null, businessLines: [], followers: [], versions: [], relatedRequirements: [], feedbackTickets: [], testCaseSets: [], testPlans: [] },
            capturedAt: '2026-09-15T00:00:00Z',
        },
        aiSuggestion: null, error: null,
        confirmation: completed ? { confirmedValues: values, confirmedBy: { userId: 'u1', userName: 'user' }, confirmedAt: '2026-09-15T00:00:00Z' } : null,
        permissions: { canRetry: false, canConfirm: !completed },
    };
}

function wrapper({ children }: PropsWithChildren) {
    return createElement(QueryClientProvider, { client }, children);
}

function deferred<T>() {
    let resolve!: (value: T) => void;
    const promise = new Promise<T>((done) => { resolve = done; });
    return { promise, resolve };
}

function response<T>(data: T): AxiosResponse<T> {
    return { data, status: 200, statusText: 'OK', headers: new AxiosHeaders(), config: { headers: new AxiosHeaders() } };
}

beforeEach(() => {
    client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    vi.mocked(request.patch).mockReset();
    vi.mocked(request.get).mockReset();
    vi.mocked(request.patch).mockResolvedValue(response({ id: 'req-1', ...savedContent }));
    client.setQueryData(['requirement', 'req-1'], { id: 'req-1', ...oldContent, members: [{ userId: 'u1' }] });
    client.setQueryData(key, review());
});

afterEach(() => { cleanup(); client.clear(); });

it.each([true, false])('uses the saved regional flow and only refreshes affected active queries when enabled=%s', async (enabled) => {
    const queries = {
        detail: ['requirement', 'req-1'],
        artifacts: ['requirement', 'req-1', 'artifacts'],
        reports: ['requirement', 'req-1', 'acceptance-reports'],
        card: ['requirement', 'req-1', 'card', 'rg_design'],
        tasks: ['work-items', { requirementId: 'req-1', workItemType: 'requirement' }],
        reviews: ['work-items', { requirementId: 'req-1', workItemType: 'review' }],
        otherTasks: ['work-items', { requirementId: 'req-2', workItemType: 'requirement' }],
        timeline: ['activity-timeline', 'requirement', 'req-1'],
        list: ['requirements', 'space'],
    };
    const fetches = Object.fromEntries(Object.keys(queries).map(name => [name, vi.fn(async () => null)]));
    const oldDetail = { id: 'req-1', status: 'in_progress', statusText: '需求设计', regionalFlow: { localAcceptance: { enabled: !enabled } } };
    const saved = { ...oldDetail, regionalFlow: { localAcceptance: { enabled } } };
    client.setQueryData(queries.detail, oldDetail);
    vi.mocked(request.patch).mockResolvedValueOnce(response(saved));
    renderHook(() => useQueries({ queries: Object.entries(queries).map(([name, queryKey]) => ({
        queryKey, queryFn: fetches[name], initialData: null, staleTime: Infinity,
    })) }), { wrapper });
    const mutation = renderHook(() => usePatchRequirementMutation('req-1'), { wrapper });
    await act(async () => {
        await mutation.result.current.mutateAsync({ regionalFlowChange: { control: 'localAcceptance', enabled } });
    });
    expect(request.patch).toHaveBeenCalledTimes(1);
    expect(client.getQueryData(queries.detail)).toMatchObject(saved);
    expect(Object.entries(fetches).filter(([, fetch]) => fetch.mock.calls.length > 0).map(([name]) => name))
        .toEqual(enabled ? ['card', 'tasks', 'timeline'] : ['card', 'timeline']);
});

it('shows saved content immediately on entering review while its GET is still pending', async () => {
    const pending = deferred<AxiosResponse<RequirementInfoReviewDetail>>();
    vi.mocked(request.get).mockReturnValue(pending.promise);
    const mutation = renderHook(() => usePatchRequirementMutation('req-1'), { wrapper });
    await act(async () => { await mutation.result.current.mutateAsync({ title: '  新标题  ', description: '' }); });
    const query = renderHook(() => useRequirementInfoReviewQuery('work-1'), { wrapper });
    await waitFor(() => expect(query.result.current.isFetching).toBe(true));
    expect(resolveRequirementInfoReviewValues(query.result.current.data)).toMatchObject(savedContent);
    expect(client.getQueryData(['requirement', 'req-1'])).toMatchObject({ ...savedContent, members: [{ userId: 'u1' }] });
    expect(request.get).toHaveBeenCalledTimes(1);
});

it('updates only saved fields, leaving other requirements and completed snapshots untouched', async () => {
    client.setQueryData(requirementInfoReviewQueryKey('other'), review('req-2'));
    client.setQueryData(requirementInfoReviewQueryKey('completed'), review('req-1', true));
    const mutation = renderHook(() => usePatchRequirementMutation('req-1'), { wrapper });
    await act(async () => { await mutation.result.current.mutateAsync({ title: savedContent.title }); });
    expect(client.getQueryData<RequirementInfoReviewDetail>(key)?.latestContent).toEqual({ ...oldContent, title: savedContent.title });
    expect(client.getQueryData<RequirementInfoReviewDetail>(requirementInfoReviewQueryKey('other'))?.latestContent).toEqual(oldContent);
    expect(resolveRequirementInfoReviewValues(client.getQueryData(requirementInfoReviewQueryKey('completed')))).toMatchObject(oldContent);
});

it('does not change review content after a failed save or an unrelated field update', async () => {
    const mutation = renderHook(() => usePatchRequirementMutation('req-1'), { wrapper });
    vi.mocked(request.patch).mockRejectedValueOnce(new Error('save failed'));
    await act(async () => { await expect(mutation.result.current.mutateAsync(savedContent)).rejects.toThrow('save failed'); });
    expect(client.getQueryData<RequirementInfoReviewDetail>(key)?.latestContent).toEqual(oldContent);
    await act(async () => { await mutation.result.current.mutateAsync({ priority: 'P1' }); });
    expect(client.getQueryData<RequirementInfoReviewDetail>(key)?.latestContent).toEqual(oldContent);
});

it('discards a pre-save review response that arrives after the save succeeds', async () => {
    const pending = deferred<RequirementInfoReviewDetail>();
    const fetching = client.fetchQuery({ queryKey: key, queryFn: () => pending.promise }).catch(() => undefined);
    const mutation = renderHook(() => usePatchRequirementMutation('req-1'), { wrapper });
    await act(async () => { await mutation.result.current.mutateAsync(savedContent); });
    pending.resolve(review());
    await fetching;
    expect(client.getQueryData<RequirementInfoReviewDetail>(key)?.latestContent).toEqual(savedContent);
});

it('refreshes a mounted review with no cached response instead of accepting its pre-save request', async () => {
    client.removeQueries({ queryKey: key });
    const oldRequest = deferred<AxiosResponse<RequirementInfoReviewDetail>>();
    const freshRequest = deferred<AxiosResponse<RequirementInfoReviewDetail>>();
    vi.mocked(request.get).mockReturnValueOnce(oldRequest.promise).mockReturnValue(freshRequest.promise);
    const query = renderHook(() => useRequirementInfoReviewQuery('work-1', true, 'req-1'), { wrapper });
    await waitFor(() => expect(request.get).toHaveBeenCalledTimes(1));
    const mutation = renderHook(() => usePatchRequirementMutation('req-1'), { wrapper });
    await act(async () => { await mutation.result.current.mutateAsync(savedContent); });
    await waitFor(() => expect(request.get).toHaveBeenCalledTimes(2));
    await act(async () => { oldRequest.resolve(response(review())); });
    expect(query.result.current.data).toBeUndefined();
    await act(async () => { freshRequest.resolve(response({ ...review(), latestContent: savedContent })); });
    await waitFor(() => expect(query.result.current.data?.latestContent).toEqual(savedContent));
});

it('discards a pre-save requirement detail response without clearing its other fields', async () => {
    const pending = deferred<{ id: string; title: string; description: string }>();
    const fetching = client.fetchQuery({ queryKey: ['requirement', 'req-1'], queryFn: () => pending.promise }).catch(() => undefined);
    const mutation = renderHook(() => usePatchRequirementMutation('req-1'), { wrapper });
    await act(async () => { await mutation.result.current.mutateAsync(savedContent); });
    pending.resolve({ id: 'req-1', ...oldContent });
    await fetching;
    expect(client.getQueryData(['requirement', 'req-1'])).toMatchObject({ ...savedContent, members: [{ userId: 'u1' }] });
});

it('immediately syncs canonical saved form fields without overwriting unrelated cached fields', async () => {
    const pending = deferred<{ id: string; priority: string; functionalModule: string }>();
    const fetching = client.fetchQuery({ queryKey: ['requirement', 'req-1'], queryFn: () => pending.promise }).catch(() => undefined);
    vi.mocked(request.patch).mockResolvedValue(response({
        id: 'req-1', title: '过期标题', priority: 'P1', functionalModule: 'Workflow',
        infoReviewComplexity: 'L4',
    }));
    const mutation = renderHook(() => usePatchRequirementMutation('req-1'), { wrapper });
    await act(async () => { await mutation.result.current.mutateAsync({ priority: 'P1', functionalModule: ' Workflow ' }); });
    pending.resolve({ id: 'req-1', priority: 'P2', functionalModule: '旧模块' });
    await fetching;
    expect(client.getQueryData(['requirement', 'req-1'])).toEqual({
        id: 'req-1', ...oldContent, members: [{ userId: 'u1' }], priority: 'P1', functionalModule: 'Workflow',
    });
    expect(client.getQueryData<RequirementInfoReviewDetail>(key)?.latestContent).toEqual(oldContent);
});

it('refreshes the visible requirement list immediately after review confirmation, without closing the drawer', async () => {
    const refresh = vi.fn();
    window.addEventListener('aicp:list-refresh', refresh);
    const mutation = renderHook(() => useConfirmRequirementInfoReviewMutation('work-1', 'req-1'), { wrapper });
    vi.mocked(request.post).mockResolvedValue(response({}));
    try {
        await act(async () => {
            await mutation.result.current.mutateAsync({ roundId: 'round-1', values: createEmptyRequirementInfoReviewValues(), expectedContent: oldContent });
        });
        expect(refresh).toHaveBeenCalledTimes(1);
        expect(client.getQueryState(['requirement', 'req-1'])?.isInvalidated).toBe(true);
        refresh.mockClear();
        vi.mocked(request.post).mockRejectedValue(new Error('confirmation failed'));
        await act(async () => {
            await expect(mutation.result.current.mutateAsync({ roundId: 'round-1', values: createEmptyRequirementInfoReviewValues(), expectedContent: oldContent })).rejects.toThrow('confirmation failed');
        });
        expect(refresh).not.toHaveBeenCalled();
    } finally {
        window.removeEventListener('aicp:list-refresh', refresh);
    }
});

it.each([
    { patch: { infoReviewSites: ['AU', 'UK'] }, expected: { sites: ['AU', 'UK'] } },
    { patch: { infoReviewSites: [] }, expected: { sites: [] } },
])('syncs independently saved sites $patch into pending and completed reviews, preserving the conclusion', async ({ patch, expected }) => {
    const completedKey = requirementInfoReviewQueryKey('completed');
    const beforePending = review();
    const beforeCompleted = review('req-1', true);
    client.setQueryData(key, beforePending);
    client.setQueryData(completedKey, beforeCompleted);
    client.setQueryData(requirementInfoReviewQueryKey('other'), review('req-2'));
    vi.mocked(request.patch).mockResolvedValue(response({ id: 'req-1', ...oldContent, ...patch }));
    const mutation = renderHook(() => usePatchRequirementMutation('req-1'), { wrapper });
    await act(async () => { await mutation.result.current.mutateAsync(patch); });

    expect(request.patch).toHaveBeenCalledWith('/api/requirements/req-1', patch);
    expect(resolveRequirementInfoReviewValues(client.getQueryData(key))).toMatchObject(expected);
    expect(resolveRequirementInfoReviewValues(client.getQueryData(completedKey))).toMatchObject(expected);
    expect(client.getQueryData<RequirementInfoReviewDetail>(completedKey)).toMatchObject({
        reviewStatus: 'completed', taskStatus: 'completed',
        confirmation: beforeCompleted.confirmation, sourceSnapshot: beforeCompleted.sourceSnapshot,
    });
    expect(client.getQueryData<RequirementInfoReviewDetail>(key)?.sourceSnapshot).toEqual(beforePending.sourceSnapshot);
    expect(client.getQueryData<RequirementInfoReviewDetail>(requirementInfoReviewQueryKey('other'))?.latestSites).toBeUndefined();
    expect(client.getQueryData(['requirement', 'req-1'])).toMatchObject(patch);
    expect(client.getQueryState(completedKey)?.isInvalidated).toBe(true);
});

it('uses returned canonical sites and discards a review response that started before the independent save', async () => {
    const pending = deferred<RequirementInfoReviewDetail>();
    const fetching = client.fetchQuery({ queryKey: key, queryFn: () => pending.promise }).catch(() => undefined);
    vi.mocked(request.patch).mockResolvedValue(response({ id: 'req-1', ...oldContent, infoReviewSites: ['AU'] }));
    const mutation = renderHook(() => usePatchRequirementMutation('req-1'), { wrapper });
    await act(async () => { await mutation.result.current.mutateAsync({ infoReviewSites: ['AU', 'AU'] }); });
    pending.resolve(review());
    await fetching;
    expect(resolveRequirementInfoReviewValues(client.getQueryData(key)).sites).toEqual(['AU']);
});

it('does not sync sites after a failed save or a response that lacks the persisted field', async () => {
    const mutation = renderHook(() => usePatchRequirementMutation('req-1'), { wrapper });
    vi.mocked(request.patch).mockRejectedValueOnce(new Error('save failed'));
    await act(async () => {
        await expect(mutation.result.current.mutateAsync({ infoReviewSites: ['MAIN'] })).rejects.toThrow('save failed');
    });
    expect(client.getQueryData<RequirementInfoReviewDetail>(key)?.latestSites).toBeUndefined();
    await act(async () => { await mutation.result.current.mutateAsync({ infoReviewSites: ['MAIN'] }); });
    expect(client.getQueryData<RequirementInfoReviewDetail>(key)?.latestSites).toBeUndefined();
});

it('adds selected sites and the read site baseline to the existing review confirmation payload', async () => {
    vi.mocked(request.post).mockReset().mockResolvedValue(response({}));
    const mutation = renderHook(() => useConfirmRequirementInfoReviewMutation('work-1', 'req-1'), { wrapper });
    const input = { roundId: 'round-1', values: { ...createEmptyRequirementInfoReviewValues(), sites: ['AU'] }, expectedContent: oldContent, expectedSites: [] };
    await act(async () => { await mutation.result.current.mutateAsync(input); });
    expect(request.post).toHaveBeenCalledWith('/api/review-work-items/work-1/confirm', input, { skipErrorToast: true });
    expect(vi.mocked(request.post).mock.calls[0][1]).not.toHaveProperty('expectedClassification');
});

it.each([
    ['infoReviewRequirementType', 'requirementType', '交易产品/订单/策略'],
    ['infoReviewComplexity', 'complexity', 'L3'],
    ['infoReviewClientTypes', 'clientTypes', ['APP']],
] as const)('syncs only saved %s to this requirement and unfinished/completed reviews without rewriting snapshots', async (patchKey, reviewKey, value) => {
    const initial = { requirementType: '其它', complexity: 'L2', clientTypes: ['web'] };
    client.setQueryData<RequirementInfoReviewDetail>(key, { ...review(), latestInfoFields: initial });
    const completeKey = requirementInfoReviewQueryKey('completed');
    const complete = { ...review('req-1', true), latestInfoFields: initial };
    client.setQueryData(completeKey, complete);
    const otherKey = requirementInfoReviewQueryKey('other');
    client.setQueryData(otherKey, { ...review('req-2'), latestInfoFields: initial });
    client.setQueryData(['requirement', 'req-1'], { id: 'req-1', infoReviewRequirementType: '其它', infoReviewComplexity: 'L2', infoReviewClientTypes: ['web'], members: [{ userId: 'u1' }] });
    vi.mocked(request.patch).mockResolvedValue(response({ id: 'req-1', infoReviewRequirementType: '增长/营销/触达/运营/活动', infoReviewComplexity: 'L4', infoReviewClientTypes: ['BE'], [patchKey]: value }));
    const mutation = renderHook(() => usePatchRequirementMutation('req-1'), { wrapper });
    await act(async () => { await mutation.result.current.mutateAsync({ [patchKey]: value }); });
    expect(request.patch).toHaveBeenCalledExactlyOnceWith('/api/requirements/req-1', { [patchKey]: value });
    const expected = { ...initial, [reviewKey]: value };
    expect(client.getQueryData<RequirementInfoReviewDetail>(key)?.latestInfoFields).toEqual(expected);
    expect(client.getQueryData<RequirementInfoReviewDetail>(completeKey)?.latestInfoFields).toEqual(expected);
    expect(client.getQueryData<RequirementInfoReviewDetail>(otherKey)?.latestInfoFields).toEqual(initial);
    expect(client.getQueryData<RequirementInfoReviewDetail>(completeKey)?.confirmation).toEqual(complete.confirmation);
    expect(client.getQueryData<RequirementInfoReviewDetail>(completeKey)?.sourceSnapshot).toEqual(complete.sourceSnapshot);
    expect(client.getQueryData<RequirementInfoReviewDetail>(completeKey)?.reviewStatus).toBe('completed');
    const savedRequirement = client.getQueryData(['requirement', 'req-1']);
    expect(savedRequirement).toEqual({ id: 'req-1', infoReviewRequirementType: '其它', infoReviewComplexity: 'L2', infoReviewClientTypes: ['web'], members: [{ userId: 'u1' }], [patchKey]: value });
});

it('cancels older requirement/review requests before syncing a newly saved property', async () => {
    const initial = { requirementType: '其它', complexity: null, clientTypes: null };
    client.setQueryData(key, { ...review(), latestInfoFields: initial });
    const oldReview = deferred<RequirementInfoReviewDetail>();
    const oldRequirement = deferred<{ id: string; infoReviewRequirementType: string }>();
    const fetchingReview = client.fetchQuery({ queryKey: key, queryFn: () => oldReview.promise }).catch(() => undefined);
    const fetchingRequirement = client.fetchQuery({ queryKey: ['requirement', 'req-1'], queryFn: () => oldRequirement.promise }).catch(() => undefined);
    vi.mocked(request.patch).mockResolvedValue(response({ id: 'req-1', infoReviewRequirementType: '' }));
    const mutation = renderHook(() => usePatchRequirementMutation('req-1'), { wrapper });
    await act(async () => { await mutation.result.current.mutateAsync({ infoReviewRequirementType: '' }); });
    oldReview.resolve({ ...review(), latestInfoFields: initial }); oldRequirement.resolve({ id: 'req-1', infoReviewRequirementType: '其它' });
    await Promise.all([fetchingReview, fetchingRequirement]);
    expect(client.getQueryData<RequirementInfoReviewDetail>(key)?.latestInfoFields).toEqual({ ...initial, requirementType: '' });
    expect(client.getQueryData(['requirement', 'req-1'])).toMatchObject({ infoReviewRequirementType: '' });
});

it('does not sync the three properties after failed saves, unrelated changes, or a response lacking the saved field', async () => {
    const initial = { requirementType: '其它', complexity: 'L2', clientTypes: ['web'] };
    client.setQueryData(key, { ...review(), latestInfoFields: initial });
    const mutation = renderHook(() => usePatchRequirementMutation('req-1'), { wrapper });
    vi.mocked(request.patch).mockRejectedValueOnce(new Error('failed'));
    await act(async () => { await expect(mutation.result.current.mutateAsync({ infoReviewComplexity: 'L3' })).rejects.toThrow('failed'); });
    await act(async () => { await mutation.result.current.mutateAsync({ priority: 'P1' }); });
    await act(async () => { await mutation.result.current.mutateAsync({ infoReviewComplexity: 'L3' }); });
    expect(client.getQueryData<RequirementInfoReviewDetail>(key)?.latestInfoFields).toEqual(initial);
});

it('refreshes an uncached mounted basic-information review rather than accepting its pre-save request', async () => {
    client.removeQueries({ queryKey: key });
    const oldRequest = deferred<AxiosResponse<RequirementInfoReviewDetail>>();
    const freshRequest = deferred<AxiosResponse<RequirementInfoReviewDetail>>();
    vi.mocked(request.get).mockReturnValueOnce(oldRequest.promise).mockReturnValue(freshRequest.promise);
    vi.mocked(request.patch).mockResolvedValue(response({ id: 'req-1', infoReviewComplexity: 'L3' }));
    const query = renderHook(() => useRequirementInfoReviewQuery('work-1', true, 'req-1'), { wrapper });
    await waitFor(() => expect(request.get).toHaveBeenCalledTimes(1));
    const mutation = renderHook(() => usePatchRequirementMutation('req-1'), { wrapper });
    await act(async () => { await mutation.result.current.mutateAsync({ infoReviewComplexity: 'L3' }); });
    await waitFor(() => expect(request.get).toHaveBeenCalledTimes(2));
    await act(async () => { oldRequest.resolve(response({ ...review(), latestInfoFields: { requirementType: null, complexity: 'L2', clientTypes: null } })); });
    expect(query.result.current.data).toBeUndefined();
    await act(async () => { freshRequest.resolve(response({ ...review(), latestInfoFields: { requirementType: null, complexity: 'L3', clientTypes: null } })); });
    await waitFor(() => expect(query.result.current.data?.latestInfoFields?.complexity).toBe('L3'));
});
