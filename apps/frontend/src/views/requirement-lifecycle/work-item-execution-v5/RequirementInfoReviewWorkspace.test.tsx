import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { AxiosError, AxiosHeaders } from 'axios';
import { MemoryRouter } from 'react-router-dom';
import { beforeEach, expect, it, vi } from 'vitest';
import type { RequirementInfoReviewDetail } from '@/api/requirementReviewApi';
import type { Requirement, WorkItem } from '@/types/requirementWorkflow';
import { getApiErrorCode, request } from '@/utils/request';
import { createEmptyRequirementInfoReviewValues, REQUIREMENT_REVIEW_SITES_TOOLTIP } from './requirementInfoReviewModel';
import { RequirementInfoReviewWorkspace } from './RequirementInfoReviewWorkspace';

const mocks = vi.hoisted(() => ({
    detail: undefined as RequirementInfoReviewDetail | undefined,
    confirm: vi.fn(),
    confirmPending: false,
    onConfirmed: vi.fn(),
    error: vi.fn(),
    refetch: vi.fn(),
    businessOptions: [{ value: 'business-1', label: '主导业务线' }],
    projects: { list: [{ id: 'project-1', name: '项目一' }] },
    users: { list: [] },
    iterations: { list: [] },
}));

vi.mock('@/api/requirementReviewApi', () => ({
    useRequirementInfoReviewQuery: () => ({ data: mocks.detail, isLoading: false, isError: false, refetch: mocks.refetch }),
    useRetryRequirementInfoReviewMutation: () => ({ isPending: false }),
    useConfirmRequirementInfoReviewMutation: () => ({ mutateAsync: mocks.confirm, isPending: mocks.confirmPending }),
}));
vi.mock('@/api/requirementApi', () => ({
    useProjectsQuery: () => ({ data: mocks.projects, isLoading: false }),
    useUsersQuery: () => ({ data: mocks.users, isLoading: false }),
}));
vi.mock('@/api/parentBusinessApi', () => ({
    useBusinessTreeQuery: () => ({ data: mocks.users, isSuccess: true, isLoading: false }),
    getEditableBusinessTreeCascaderOptions: () => mocks.businessOptions,
    resolveBusinessLineOptionSelection: () => undefined,
    normalizeBusinessLineSelectionIds: (_options: unknown, ids: string[]) => ids,
}));
vi.mock('@/api/iterationApi', () => ({
    useIterationsQuery: () => ({ data: mocks.iterations }),
    formatIterationOptionLabel: () => '',
}));
vi.mock('@/components/BusinessLineCascader', () => ({ BusinessLineCascader: () => null }));
vi.mock('@/components/BusinessLineMultiCascader', () => ({ BusinessLineMultiCascader: () => null }));
vi.mock('@/components/RichTextEditor', () => ({ RichTextEditor: () => null }));
vi.mock('@/ui', () => ({ SelectChevronIcon: () => <span /> }));
vi.mock('@/ui/SidebarUserSelect', () => ({ useSearchBoxAutoFocusClass: () => '' }));
vi.mock('@/utils/errorToast', () => ({ showErrorToast: mocks.error }));

const requirement = { id: 'req-1', spaceId: 'space-1', projectId: 'project-1', actualProposer: '', members: [] } as unknown as Requirement;
const workItem = { id: 'work-1' } as WorkItem;

function workspace() {
    return <MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }}><RequirementInfoReviewWorkspace requirement={requirement} workItem={workItem} onConfirmed={mocks.onConfirmed} /></MemoryRouter>;
}

function deferredConfirmation() {
    let resolve!: (value: unknown) => void;
    let reject!: (reason: unknown) => void;
    const promise = new Promise((accept, decline) => { resolve = accept; reject = decline; });
    mocks.confirm.mockReturnValueOnce(promise);
    return { resolve, reject };
}

function chooseOptions(select: HTMLSelectElement, codes: string[]) {
    Array.from(select.options).forEach((option) => { option.selected = codes.includes(option.value); });
    fireEvent.change(select);
}

beforeEach(() => {
    mocks.confirm.mockReset().mockResolvedValue({});
    mocks.confirmPending = false;
    mocks.onConfirmed.mockReset();
    mocks.error.mockReset();
    mocks.refetch.mockReset().mockImplementation(async () => ({ data: mocks.detail }));
    mocks.detail = {
        workItemId: 'work-1', reviewType: 'REQUIREMENT_INFO_REVIEW', taskStatus: 'in_progress',
        reviewStatus: 'pending_confirm', aiStatus: '',
        currentRound: { roundId: 'round-1', roundNo: 1, status: 'pending_confirm', manualReview: true, manualFallback: false },
        sourceSnapshot: {
            editableFields: {
                ...createEmptyRequirementInfoReviewValues(), title: '需求一', description: '需求描述',
                priority: 'P2', complexity: 'L2', requirementType: '其它', clientTypes: ['web'],
                projectId: 'project-1', leadBusinessId: 'business-1',
            },
            contextFields: { project: null, iteration: null, initiatingBusiness: null, leadBusiness: null, proposer: null, owner: null, businessLines: [], followers: [], versions: [], relatedRequirements: [], feedbackTickets: [], testCaseSets: [], testPlans: [] },
            capturedAt: '2026-10-13T00:00:00Z',
        },
        latestSites: [],
        aiSuggestion: null, confirmation: null, error: null, permissions: { canRetry: false, canConfirm: true },
    };
});

it('shows the required site prompt and blocks confirmation until at least one site is selected', async () => {
    render(workspace());
    await screen.findByText('需求一');
    expect(screen.getByLabelText(`所属站点提示：${REQUIREMENT_REVIEW_SITES_TOOLTIP}`)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await waitFor(() => expect(screen.getAllByText('请选择所属站点', { selector: 'span' })).toHaveLength(2));
    expect(mocks.confirm).not.toHaveBeenCalled();
});

it('offers all twelve sites, enforces NONE exclusivity, and submits the selected canonical codes', async () => {
    render(workspace());
    fireEvent.click(await screen.findByRole('button', { name: '请选择所属站点' }));
    const select = screen.getByLabelText('请选择所属站点') as HTMLSelectElement;
    expect(Array.from(select.options).map((option) => option.textContent)).toEqual(['主站', 'AU', 'TR', 'UK', 'BS', 'BR', 'AE', 'JP', 'EU', 'MG', 'VN', '不涉及']);
    const choose = (codes: string[]) => {
        Array.from(select.options).forEach((option) => { option.selected = codes.includes(option.value); });
        fireEvent.change(select);
    };
    choose(['AU']);
    choose(['AU', 'UK']);
    choose(['AU', 'UK', 'NONE']);
    expect(Array.from(select.selectedOptions).map((option) => option.value)).toEqual(['NONE']);
    choose(['MAIN', 'NONE']);
    expect(Array.from(select.selectedOptions).map((option) => option.value)).toEqual(['MAIN']);
    choose(['MAIN', 'TR']);
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await waitFor(() => expect(mocks.confirm).toHaveBeenCalledWith(expect.objectContaining({
        roundId: 'round-1', expectedSites: [], values: expect.objectContaining({ sites: ['MAIN', 'TR'] }),
    })));
});

it('reopens a completed review with current sites while preserving its completed status', async () => {
    mocks.detail!.reviewStatus = 'completed';
    mocks.detail!.taskStatus = 'completed';
    mocks.detail!.permissions.canConfirm = false;
    mocks.detail!.confirmation = { confirmedValues: { ...mocks.detail!.sourceSnapshot!.editableFields, sites: ['MAIN'] }, confirmedBy: { userId: 'u1', userName: '用户' }, confirmedAt: '2026-10-13T00:00:00Z' };
    mocks.detail!.latestSites = ['AU', 'UK'];
    render(workspace());
    const displayed = await screen.findByRole('button', { name: 'AU、UK' });
    expect(displayed.hasAttribute('disabled')).toBe(true);
    expect(screen.queryByRole('button', { name: '确认' })).toBeNull();
    expect(mocks.detail!.confirmation.confirmedValues.sites).toEqual(['MAIN']);
});

it('retains an unsaved local site selection while preserving existing classification fields', async () => {
    const view = render(workspace());
    fireEvent.click(await screen.findByRole('button', { name: '请选择所属站点' }));
    const select = screen.getByLabelText('请选择所属站点') as HTMLSelectElement;
    Array.from(select.options).forEach((option) => { option.selected = option.value === 'AU'; });
    fireEvent.change(select);
    mocks.detail = {
        ...mocks.detail!,
        latestSites: ['UK'],
    };
    view.rerender(workspace());
    await screen.findByRole('button', { name: 'L2 功能/规则级' });
    expect(Array.from(select.selectedOptions).map((option) => option.value)).toEqual(['AU']);
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await waitFor(() => expect(mocks.confirm).toHaveBeenCalledWith(expect.objectContaining({
        expectedSites: [],
        values: expect.objectContaining({ sites: ['AU'], complexity: 'L2', requirementType: '其它', clientTypes: ['web'] }),
    })));
});

it('keeps the original site baseline after a wrapped HTTP 409 and requires a new selection before retrying', async () => {
    mocks.detail!.latestSites = ['MAIN'];
    let receivedError: unknown;
    mocks.confirm.mockImplementationOnce(async (input) => {
        try {
            return await request.post('/api/review-work-items/work-1/confirm', input, {
                skipErrorToast: true,
                adapter: async (config) => { throw new AxiosError('Request failed with status code 409', 'ERR_BAD_REQUEST', config, undefined, {
                    status: 409, statusText: 'Conflict', config, headers: new AxiosHeaders(),
                    data: { code: 409, message: '所属站点已被修改，请刷新后重新确认', data: { code: 'REVIEW_SITES_CHANGED' } },
                }); },
            });
        } catch (error) { receivedError = error; throw error; }
    }).mockResolvedValueOnce({});
    mocks.refetch.mockImplementation(async () => ({ data: { ...mocks.detail!, latestSites: ['AU'] } }));
    const view = render(workspace());
    fireEvent.click(await screen.findByRole('button', { name: '需求一' }));
    fireEvent.change(screen.getByPlaceholderText('请输入需求名称'), { target: { value: '本地标题' } });
    fireEvent.click(await screen.findByRole('button', { name: '主站' }));
    const select = screen.getByLabelText('请选择所属站点') as HTMLSelectElement;
    const choose = (codes: string[]) => {
        Array.from(select.options).forEach((option) => { option.selected = codes.includes(option.value); });
        fireEvent.change(select);
    };
    choose(['MAIN', 'TR']);
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await waitFor(() => expect(mocks.refetch).toHaveBeenCalledTimes(1));
    expect(getApiErrorCode(receivedError)).toBe('');
    expect(mocks.confirm).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ expectedSites: ['MAIN'], values: expect.objectContaining({ sites: ['MAIN', 'TR'] }) }));
    mocks.detail = { ...mocks.detail!, latestSites: ['AU'] };
    view.rerender(workspace());
    await screen.findByText('所属站点已更新（当前：AU），请重新选择后确认');
    expect(Array.from(select.selectedOptions).map((option) => option.value)).toEqual(['MAIN', 'TR']);
    choose(['MAIN', 'TR']);
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    expect(mocks.confirm).toHaveBeenCalledTimes(1);
    expect(mocks.onConfirmed).not.toHaveBeenCalled();
    choose(['TR']);
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await waitFor(() => expect(mocks.confirm).toHaveBeenCalledTimes(2));
    expect(mocks.confirm.mock.calls[1][0]).toEqual(expect.objectContaining({ expectedSites: ['AU'], values: expect.objectContaining({ sites: ['TR'], title: '本地标题', complexity: 'L2', requirementType: '其它', clientTypes: ['web'] }) }));
    await waitFor(() => expect(mocks.onConfirmed).toHaveBeenCalledTimes(1));
});

it('syncs the baseline and selection when sites refresh before the user edits them', async () => {
    mocks.detail!.latestSites = ['MAIN'];
    const view = render(workspace());
    await screen.findByRole('button', { name: '主站' });
    fireEvent.click(screen.getByRole('button', { name: '需求一' }));
    fireEvent.change(screen.getByPlaceholderText('请输入需求名称'), { target: { value: '本地标题' } });
    mocks.detail = { ...mocks.detail!, latestSites: ['AU'] };
    view.rerender(workspace());
    await screen.findByRole('button', { name: 'AU' });
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await waitFor(() => expect(mocks.confirm).toHaveBeenCalledWith(expect.objectContaining({ expectedSites: ['AU'], values: expect.objectContaining({ sites: ['AU'], title: '本地标题' }) })));
});

it('retains even an untouched old site selection after a conflict refresh', async () => {
    mocks.detail!.latestSites = ['MAIN'];
    mocks.confirm.mockRejectedValue(Object.assign(new Error('所属站点已被修改，请刷新后重新确认'), { apiCode: 'REVIEW_SITES_CHANGED' }));
    mocks.refetch.mockImplementation(async () => {
        mocks.detail = { ...mocks.detail!, latestSites: ['AU'] };
        return { data: mocks.detail };
    });
    render(workspace());
    await screen.findByRole('button', { name: '主站' });
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await screen.findByText('所属站点已更新（当前：AU），请重新选择后确认');
    expect(screen.getByRole('button', { name: '主站' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    expect(mocks.confirm).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ expectedSites: ['MAIN'], values: expect.objectContaining({ sites: ['MAIN'] }) }));
    expect(mocks.onConfirmed).not.toHaveBeenCalled();
});

it('retains the local selection after confirmation fails', async () => {
    const conflict = new Error('保存失败');
    mocks.confirm.mockRejectedValue(conflict);
    render(workspace());
    fireEvent.click(await screen.findByRole('button', { name: '请选择所属站点' }));
    const select = screen.getByLabelText('请选择所属站点') as HTMLSelectElement;
    Array.from(select.options).forEach((option) => { option.selected = option.value === 'AU'; });
    fireEvent.change(select);
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await waitFor(() => expect(mocks.error).toHaveBeenCalledWith(conflict, '确认信息审查失败，请重试'));
    expect(mocks.onConfirmed).not.toHaveBeenCalled();
    expect(Array.from(select.selectedOptions).map((option) => option.value)).toEqual(['AU']);
});

it('prevents opening sites and the three basic-information editors while confirmation is pending', async () => {
    mocks.detail!.latestSites = ['MAIN'];
    const pending = deferredConfirmation();
    const view = render(workspace());
    await screen.findByRole('button', { name: '主站' });
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await waitFor(() => expect(mocks.confirm).toHaveBeenCalledTimes(1));
    mocks.confirmPending = true;
    view.rerender(workspace());

    const sitesTrigger = screen.getByRole('button', { name: '主站' }) as HTMLButtonElement;
    expect(sitesTrigger.disabled).toBe(true);
    fireEvent.click(sitesTrigger);
    expect(screen.queryByLabelText('请选择所属站点')).toBeNull();
    expect((screen.getByRole('button', { name: '需求一' }) as HTMLButtonElement).disabled).toBe(false);
    expect((screen.getByRole('button', { name: 'P2' }) as HTMLButtonElement).disabled).toBe(false);
    expect((screen.getByRole('button', { name: 'L2 功能/规则级' }) as HTMLButtonElement).disabled).toBe(true);
    expect((screen.getByRole('button', { name: 'web' }) as HTMLButtonElement).disabled).toBe(true);

    await act(async () => pending.resolve({}));
    expect(mocks.onConfirmed).toHaveBeenCalledTimes(1);
    expect(mocks.confirm.mock.calls[0][0]).toEqual(expect.objectContaining({
        expectedSites: ['MAIN'], values: expect.objectContaining({ sites: ['MAIN'] }),
    }));
});

it('freezes an already open site editor and rejects a late change before confirmation succeeds', async () => {
    mocks.detail!.latestSites = ['MAIN'];
    const pending = deferredConfirmation();
    const view = render(workspace());
    fireEvent.click(await screen.findByRole('button', { name: '主站' }));
    const sites = screen.getByLabelText('请选择所属站点') as HTMLSelectElement;
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await waitFor(() => expect(mocks.confirm).toHaveBeenCalledTimes(1));
    mocks.confirmPending = true;
    view.rerender(workspace());

    expect(sites.disabled).toBe(true);
    // fireEvent still invokes the mock select's onChange while disabled: verify the business guard too.
    chooseOptions(sites, ['MAIN', 'AU']);
    expect(Array.from(sites.selectedOptions).map((option) => option.value)).toEqual(['MAIN']);
    expect(mocks.confirm.mock.calls[0][0].values.sites).toEqual(['MAIN']);

    await act(async () => pending.resolve({}));
    expect(mocks.onConfirmed).toHaveBeenCalledTimes(1);
    mocks.detail = {
        ...mocks.detail!, reviewStatus: 'completed', taskStatus: 'completed', latestSites: ['MAIN'],
        permissions: { canRetry: false, canConfirm: false },
        confirmation: { confirmedValues: { ...mocks.detail!.sourceSnapshot!.editableFields, sites: ['MAIN'] }, confirmedBy: { userId: 'u1', userName: '用户' }, confirmedAt: '2026-10-14T00:00:00Z' },
    };
    mocks.confirmPending = false;
    view.rerender(workspace());
    await screen.findByRole('button', { name: '主站' });
    expect(screen.queryByRole('button', { name: '主站、AU' })).toBeNull();
});

it('restores site editing after a failed pending confirmation and retains other editable field behavior', async () => {
    mocks.detail!.latestSites = ['MAIN'];
    const pending = deferredConfirmation();
    const view = render(workspace());
    fireEvent.click(await screen.findByRole('button', { name: '主站' }));
    const sites = screen.getByLabelText('请选择所属站点') as HTMLSelectElement;
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await waitFor(() => expect(mocks.confirm).toHaveBeenCalledTimes(1));
    mocks.confirmPending = true;
    view.rerender(workspace());
    chooseOptions(sites, ['MAIN', 'AU']);

    // Sites and the three independent properties freeze; title and priority retain their existing pending behavior.
    fireEvent.click(screen.getByRole('button', { name: '需求一' }));
    const title = screen.getByPlaceholderText('请输入需求名称') as HTMLInputElement;
    expect(title.disabled).toBe(false);
    fireEvent.change(title, { target: { value: '保留本地标题' } });
    fireEvent.click(screen.getByRole('button', { name: 'P2' }));
    const priority = screen.getByLabelText('请选择优先级') as HTMLSelectElement;
    expect(priority.disabled).toBe(false);
    fireEvent.change(priority, { target: { value: 'P1' } });
    fireEvent.click(screen.getByRole('button', { name: 'L2 功能/规则级' }));
    expect(screen.queryByLabelText('请选择复杂度')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'web' }));
    expect(screen.queryByLabelText('请选择所属端')).toBeNull();

    const failure = new Error('保存失败');
    await act(async () => pending.reject(failure));
    await waitFor(() => expect(mocks.error).toHaveBeenCalledWith(failure, '确认信息审查失败，请重试'));
    expect(mocks.onConfirmed).not.toHaveBeenCalled();
    mocks.confirmPending = false;
    view.rerender(workspace());
    const sitesTrigger = screen.getByRole('button', { name: '主站' }) as HTMLButtonElement;
    expect(sitesTrigger.disabled).toBe(false);
    fireEvent.click(sitesTrigger);
    const restoredSites = screen.getByLabelText('请选择所属站点') as HTMLSelectElement;
    expect(restoredSites.disabled).toBe(false);
    expect(Array.from(restoredSites.selectedOptions).map((option) => option.value)).toEqual(['MAIN']);
    chooseOptions(restoredSites, ['MAIN', 'TR']);
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await waitFor(() => expect(mocks.confirm).toHaveBeenCalledTimes(2));
    expect(mocks.confirm.mock.calls[0][0]).toEqual(expect.objectContaining({
        roundId: 'round-1', expectedSites: ['MAIN'], values: expect.objectContaining({ title: '需求一', priority: 'P2', complexity: 'L2', clientTypes: ['web'], sites: ['MAIN'] }),
    }));
    expect(mocks.confirm.mock.calls[1][0]).toEqual(expect.objectContaining({
        roundId: 'round-1', expectedSites: ['MAIN'], values: expect.objectContaining({ title: '保留本地标题', priority: 'P1', complexity: 'L2', requirementType: '其它', clientTypes: ['web'], sites: ['MAIN', 'TR'], projectId: 'project-1', leadBusinessId: 'business-1' }),
    }));
    await waitFor(() => expect(mocks.onConfirmed).toHaveBeenCalledTimes(1));
});


it('syncs the three untouched current properties while preserving another dirty review field', async () => {
    mocks.detail!.latestSites = ['MAIN'];
    mocks.detail!.latestInfoFields = { requirementType: null, complexity: null, clientTypes: null };
    const view = render(workspace());
    fireEvent.click(await screen.findByRole('button', { name: '需求一' }));
    fireEvent.change(screen.getByPlaceholderText('请输入需求名称'), { target: { value: '本地标题' } });
    mocks.detail = { ...mocks.detail!, latestInfoFields: { requirementType: '交易产品/订单/策略', complexity: 'L3', clientTypes: ['APP', 'BE'] } };
    view.rerender(workspace());
    await screen.findByRole('button', { name: 'L3 跨端/跨系统级' });
    expect(screen.getByRole('button', { name: '交易产品/订单/策略' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'APP、服务端' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await waitFor(() => expect(mocks.confirm).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
        expectedInfoFields: mocks.detail!.latestInfoFields,
        values: expect.objectContaining({ title: '本地标题', requirementType: '交易产品/订单/策略', complexity: 'L3', clientTypes: ['APP', 'BE'], sites: ['MAIN'], priority: 'P2' }),
    })));
});

it('keeps edited property drafts and their raw baseline while syncing untouched properties', async () => {
    mocks.detail!.latestSites = ['MAIN'];
    mocks.detail!.latestInfoFields = { requirementType: null, complexity: null, clientTypes: null };
    const view = render(workspace());
    fireEvent.click(await screen.findByRole('button', { name: 'L2 功能/规则级' }));
    fireEvent.change(screen.getByLabelText('请选择复杂度'), { target: { value: 'L3' } });
    mocks.detail = { ...mocks.detail!, latestInfoFields: { requirementType: '交易产品/订单/策略', complexity: 'L4', clientTypes: [] } };
    view.rerender(workspace());
    expect((screen.getByLabelText('请选择复杂度') as HTMLSelectElement).value).toBe('L3');
    fireEvent.click(screen.getByRole('button', { name: '未填写' }));
    chooseOptions(screen.getByLabelText('请选择所属端') as HTMLSelectElement, ['APP']);
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await waitFor(() => expect(mocks.confirm).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
        expectedInfoFields: { requirementType: '交易产品/订单/策略', complexity: null, clientTypes: [] },
        values: expect.objectContaining({ requirementType: '交易产品/订单/策略', complexity: 'L3', clientTypes: ['APP'] }),
    })));
});

it('acknowledges each conflicted property separately after a wrapped HTTP 409; changing one cannot rebase another old draft', async () => {
    mocks.detail!.latestSites = ['MAIN'];
    mocks.detail!.latestInfoFields = { requirementType: '其它', complexity: 'L2', clientTypes: ['web', 'APP'] };
    let receivedError: unknown;
    mocks.confirm.mockImplementationOnce(async (input) => {
        try {
            return await request.post('/api/review-work-items/work-1/confirm', input, {
                skipErrorToast: true,
                adapter: async (config) => { throw new AxiosError('Request failed with status code 409', 'ERR_BAD_REQUEST', config, undefined, {
                    status: 409, statusText: 'Conflict', config, headers: new AxiosHeaders(),
                    data: { code: 409, message: '分类、复杂度或所属端已被修改，请刷新后重新确认', data: { code: 'REVIEW_INFO_FIELDS_CHANGED' } },
                }); },
            });
        } catch (error) { receivedError = error; throw error; }
    }).mockResolvedValueOnce({});
    mocks.refetch.mockImplementation(async () => {
        mocks.detail = { ...mocks.detail!, latestInfoFields: { requirementType: '交易产品/订单/策略', complexity: 'L4', clientTypes: ['APP', 'web'] } };
        return { data: mocks.detail };
    });
    render(workspace());
    fireEvent.click(await screen.findByRole('button', { name: '需求一' }));
    fireEvent.change(screen.getByPlaceholderText('请输入需求名称'), { target: { value: '保留本地标题' } });
    fireEvent.click(screen.getByRole('button', { name: 'L2 功能/规则级' }));
    fireEvent.change(screen.getByLabelText('请选择复杂度'), { target: { value: 'L3' } });
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await screen.findByText('分类已更新，请重新选择后确认');
    expect(getApiErrorCode(receivedError)).toBe('');
    expect(mocks.confirm.mock.calls[0][0].expectedInfoFields).toEqual({ requirementType: '其它', complexity: 'L2', clientTypes: ['web', 'APP'] });
    fireEvent.change(screen.getByLabelText('请选择复杂度'), { target: { value: 'L2' } });
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    expect(mocks.confirm).toHaveBeenCalledTimes(1);
    expect(screen.getByText('分类已更新，请重新选择后确认')).toBeTruthy();
    // Independent-property conflicts do not freeze or rebase the existing site editor.
    fireEvent.click(screen.getByRole('button', { name: '主站' }));
    chooseOptions(screen.getByLabelText('请选择所属站点') as HTMLSelectElement, ['MAIN', 'TR']);
    fireEvent.click(screen.getByRole('button', { name: '其它' }));
    fireEvent.change(screen.getByLabelText('请选择需求类型'), { target: { value: '其它' } });
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    expect(mocks.confirm).toHaveBeenCalledTimes(1);
    fireEvent.change(screen.getByLabelText('请选择需求类型'), { target: { value: '增长/营销/触达/运营/活动' } });
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await waitFor(() => expect(mocks.confirm).toHaveBeenCalledTimes(2));
    expect(mocks.confirm.mock.calls[1][0]).toEqual(expect.objectContaining({
        expectedInfoFields: { requirementType: '交易产品/订单/策略', complexity: 'L4', clientTypes: ['APP', 'web'] },
        values: expect.objectContaining({ title: '保留本地标题', requirementType: '增长/营销/触达/运营/活动', complexity: 'L2', clientTypes: ['web', 'APP'], sites: ['MAIN', 'TR'], priority: 'P2' }),
    }));
});

it('keeps property confirmation blocked when the latest property refresh fails', async () => {
    mocks.detail!.latestSites = ['MAIN'];
    mocks.detail!.latestInfoFields = { requirementType: '其它', complexity: 'L2', clientTypes: ['web'] };
    mocks.confirm.mockRejectedValue(new Error('分类、复杂度或所属端已被修改，请刷新后重新确认'));
    mocks.refetch.mockRejectedValue(new Error('offline'));
    render(workspace());
    await screen.findByRole('button', { name: 'L2 功能/规则级' });
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await screen.findByText('复杂度信息刷新失败，请刷新页面后重新选择并确认');
    fireEvent.click(screen.getByRole('button', { name: 'L2 功能/规则级' }));
    fireEvent.change(screen.getByLabelText('请选择复杂度'), { target: { value: 'L3' } });
    expect((screen.getByLabelText('请选择复杂度') as HTMLSelectElement).value).toBe('L2');
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    expect(mocks.confirm).toHaveBeenCalledTimes(1);
    expect(mocks.onConfirmed).not.toHaveBeenCalled();
});

it.each([
    ['complexity', 'L2 功能/规则级', '请选择复杂度', 'L3', 'L2'],
    ['requirementType', '其它', '请选择需求类型', '交易产品/订单/策略', '其它'],
    ['clientTypes', 'web', '请选择所属端', ['APP'], ['web']],
] as const)('freezes the open %s editor during confirmation, guards late callbacks, and restores after failure', async (_key, trigger, placeholder, changed, original) => {
    mocks.detail!.latestSites = ['MAIN'];
    mocks.detail!.latestInfoFields = { requirementType: null, complexity: null, clientTypes: null };
    const pending = deferredConfirmation(); const view = render(workspace());
    fireEvent.click(await screen.findByRole('button', { name: trigger }));
    const select = screen.getByLabelText(placeholder) as HTMLSelectElement;
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await waitFor(() => expect(mocks.confirm).toHaveBeenCalledTimes(1));
    mocks.confirmPending = true; view.rerender(workspace());
    expect(select.disabled).toBe(true);
    if (Array.isArray(changed)) chooseOptions(select, [...changed]); else fireEvent.change(select, { target: { value: changed } });
    if (Array.isArray(original)) expect(Array.from(select.selectedOptions).map((o) => o.value)).toEqual(original); else expect(select.value).toBe(original);
    await act(async () => pending.reject(new Error('failed')));
    mocks.confirmPending = false; view.rerender(workspace());
    expect(select.disabled).toBe(false);
    if (Array.isArray(changed)) chooseOptions(select, [...changed]); else fireEvent.change(select, { target: { value: changed } });
    fireEvent.click(screen.getByRole('button', { name: '确认' }));
    await waitFor(() => expect(mocks.confirm).toHaveBeenCalledTimes(2));
    expect(mocks.confirm.mock.calls[1][0].expectedInfoFields).toEqual({ requirementType: null, complexity: null, clientTypes: null });
    expect(mocks.confirm.mock.calls[1][0].values[_key]).toEqual(changed);
});

it('shows current independently edited fields without AI badges and keeps other AI field badges', async () => {
    mocks.detail!.currentRound!.manualReview = false;
    mocks.detail!.latestInfoFields = { requirementType: '交易产品/订单/策略', complexity: 'L3', clientTypes: ['APP'] };
    render(workspace());
    await screen.findByRole('button', { name: 'L3 跨端/跨系统级' });
    expect(screen.queryByLabelText(/^复杂度原值：/)).toBeNull();
    expect(screen.queryByLabelText(/^需求类型原值：/)).toBeNull();
    expect(screen.queryByLabelText(/^所属端原值：/)).toBeNull();
    expect(screen.getByLabelText('优先级原值：P2')).toBeTruthy();
    expect(screen.getByLabelText('需求名称原值：需求一')).toBeTruthy();
});
