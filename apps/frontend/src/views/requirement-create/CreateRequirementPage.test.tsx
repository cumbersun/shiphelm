import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';
import { Form } from 'antd';
import { AxiosError, type AxiosAdapter } from 'axios';
import { afterEach, beforeEach, expect, it, vi, type MockInstance } from 'vitest';
import { request } from '@/utils/request';
import { appMessage } from '@/utils/appMessage';
import { createPortal } from 'react-dom';
import { CreateRequirementPage, RelatedRequirementSelect } from './CreateRequirementPage';
import { buildFormDraftKey, writeFormDraft } from '@/utils/formDraft';

const fixture = vi.hoisted(() => ({
    notify: vi.fn(), sidebar: vi.fn(), participantRows: vi.fn(), user: { userId: 'user-1', username: '测试用户' },
    templates: { list: [{ id: 'published-template', name: '已发布需求' }] as Array<{ id: string; name: string; templateKey?: string; version?: number }> },
    users: { list: [{ id: 'user-1', username: '测试用户' }] },
    projects: { list: [{ id: 'project-1', name: '测试项目', status: 'active' }] },
    spaces: { list: [{ id: 'space-1', name: '测试空间' }] },
    tree: { list: [{ id: 'space-1', name: '测试空间', status: 'ACTIVE', businesses: [
        { id: 'business-1', name: '测试业务线', status: 'ACTIVE', children: [] },
    ] }] },
    empty: [],
}));
vi.mock('@gate/gate-ui', () => ({
    showNotification: fixture.notify,
    Tooltip: ({ children }: any) => <>{children}</>,
    Button: ({ children, htmlType, disabled, loading, onClick }: any) => <button type={htmlType || 'button'} disabled={disabled || loading} onClick={onClick}>{children}</button>,
    Alert: ({ children }: any) => <div>{children}</div>, SearchMultiSelect: (p: any) => <>{p.targetComponent({ onClick: p.onDropdownOpen, dropdownOpened: p.dropdownOpened })}{p.dropdownOpened && createPortal(<div role="listbox"><input aria-label="搜索关联需求" /><button onClick={() => p.onChange(['r1'])}>关联一</button>{p.footerSection}</div>, document.body)}</>,
    Input: ({ rightSection: _rightSection, ...props }: any) => <input {...props} />,
}));
vi.mock('@/ui', () => ({ DrawerClose: () => null, FileUpload: () => null }));
vi.mock('@/ui/useUserPickerOrder', () => ({ useUserPickerOrder: () => ({ orderOptions: (items: unknown) => items }) }));
vi.mock('@/components/rich-text-editor', () => ({ RichTextEditor: ({ value, onChange }: any) => <textarea aria-label="需求描述" value={value} onChange={e => onChange(e.target.value)} /> }));
// 保留真实 Form 字段、校验和提交；仅替换无关的侧栏控件。
vi.mock('./CreateRequirementSidebar', () => {
    const TemplateSelect = ({ value, onChange, options }: any) => (
        <select aria-label="需求类型" value={value ?? ''} onChange={onChange}>
            <option value="">选择需求类型</option>
            {options.map((option: any) => <option key={option.value} value={option.value}>{option.label}</option>)}
        </select>
    );
    return { CreateRequirementSidebar: ({ templateOptions, businessLineOptions, participantRoles, regional }: any) => {
        fixture.sidebar(businessLineOptions);
        fixture.participantRows(participantRoles);
        return <>
        <Form.Item name="templateId" rules={[{ required: true, message: '请选择需求类型' }]}>
            <TemplateSelect options={templateOptions} />
        </Form.Item>
        <Form.Item name="project"><input aria-label="项目" /></Form.Item>
        <Form.Item name="leadBusinessId"><input aria-label="主导业务线" /></Form.Item>
        <Form.Item name="collaborationBusinessIds"><input type="hidden" /></Form.Item>
        <Form.Item name={['participants', 'PD']}><input type="hidden" /></Form.Item>
        <Form.Item name={['participants', 'PMO']}><input type="hidden" /></Form.Item>
        {regional && <>
            <Form.Item name="regionalInfo"><input aria-label="分站信息" /></Form.Item>
            <Form.Item name="infoReviewSites"><input aria-label="所属站点" /></Form.Item>
        </>}
    </>; } };
});
vi.mock('@/store/useCurrentUserStore', () => ({
    useCurrentUserStore: Object.assign((selector: any) => selector({ user: fixture.user }), {
        getState: () => ({ user: fixture.user }),
    }),
}));
vi.mock('@/api/requirementApi', async importOriginal => ({
    ...await importOriginal<typeof import('@/api/requirementApi')>(),
    useRequirementTemplateOptionsQuery: () => ({ data: { ...fixture.templates, regularTemplateId: 'regular' }, isLoading: false }),
    useUsersQuery: () => ({ data: fixture.users }), useProjectsQuery: () => ({ data: fixture.projects }),
    useRecentRequirementSelectionQuery: () => ({}),
    useSearchRequirementsForRelatedQuery: () => ({ data: fixture.empty }),
}));
vi.mock('@/api/parentBusinessApi', async importOriginal => ({
    ...await importOriginal<typeof import('@/api/parentBusinessApi')>(),
    useBusinessTreeQuery: () => ({ data: fixture.tree }),
}));
vi.mock('@/api/spaceApi', () => ({ useSpacesQuery: () => ({ data: fixture.spaces }) }));
vi.mock('@/api/rolesApi', () => ({ useRolesQuery: () => ({ data: fixture.empty }) }));
vi.mock('@/api/iterationApi', () => ({ useIterationsQuery: () => ({}), formatIterationOptionLabel: () => '' }));
vi.mock('@/api/activityApi', () => ({ scheduleActivityTimelineRefresh: vi.fn() }));

const originalAdapter = request.defaults.adapter;
let client: QueryClient;
let adapter: ReturnType<typeof vi.fn<AxiosAdapter>>;
let globalError: MockInstance<typeof appMessage.error>;
beforeEach(() => {
    vi.clearAllMocks();
    window.localStorage.clear();
    window.sessionStorage.clear();
    Object.defineProperty(window, 'matchMedia', { configurable: true, value: (media: string) => ({
        media, matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {},
    }) });
    client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    adapter = vi.fn<AxiosAdapter>().mockImplementation(async config => ({
        config, status: 201, statusText: 'Created', headers: {},
        data: { code: 201, data: { id: 'created-requirement', title: '复制需求' } },
    }));
    request.defaults.adapter = adapter;
    globalError = vi.spyOn(appMessage, 'error').mockReturnValue('');
});
afterEach(async () => {
    cleanup();
    // Ant Design Form's useDebounce schedules a 10 ms update without unmount
    // cancellation. Let it finish while jsdom still owns window.
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 20)); });
    request.defaults.adapter = originalAdapter;
    globalError.mockRestore();
    client.clear();
    fixture.templates.list = [{ id: 'published-template', name: '已发布需求' }];
    fixture.tree.list = [{ id: 'space-1', name: '测试空间', status: 'ACTIVE', businesses: [{ id: 'business-1', name: '测试业务线', status: 'ACTIVE', children: [] }] }];
    fixture.spaces.list = [{ id: 'space-1', name: '测试空间' }];
});
async function openCopy(templateId: string, feedbackId?: string, options: { withHeader?: boolean; onSubmittingChange?: (busy: boolean) => void; onCancel?: () => void; collaborationBusinessIds?: string[]; pmo?: string[]; watcherIds?: string[] } = {}) {
    const onCreated = vi.fn();
    render(<QueryClientProvider client={client}><MemoryRouter>
        <CreateRequirementPage embedded spaceId="space-1" feedbackId={feedbackId} navigateAfterCreated={false} onCreated={onCreated} withHeader={options.withHeader} onSubmittingChange={options.onSubmittingChange} onCancel={options.onCancel}
            initialValues={{ title: '复制需求', description: '保留原需求描述', templateId,
                projectId: 'project-1', leadBusinessId: 'business-1', collaborationBusinessIds: options.collaborationBusinessIds, watcherIds: options.watcherIds, participants: { PD: ['user-1'], PMO: options.pmo ?? [] } }} />
    </MemoryRouter></QueryClientProvider>);
    await waitFor(() => expect((screen.getByLabelText('主导业务线') as HTMLInputElement).value).toBe('business-1'));
    return onCreated;
}
function submit() {
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
}
it('关联弹窗内保留完整新建需求表单，只由容器展示标题；提交期间锁定取消及重复提交', async () => {
    const notifyBusy = vi.fn();
    const cancel = vi.fn();
    let finish!: () => void;
    adapter.mockImplementationOnce(config => new Promise(resolve => { finish = () => resolve({ config, status: 201, statusText: 'Created', headers: {}, data: { code: 201, data: { id: 'created-requirement', title: '复制需求' } } }); }));
    const created = await openCopy('published-template', 'feedback-1', { withHeader: false, onSubmittingChange: notifyBusy, onCancel: cancel });
    expect(screen.queryByRole('heading', { name: '新建需求' })).toBeNull();
    expect(screen.queryByRole('button', { name: '关闭新建需求' })).toBeNull();
    const form = screen.getByRole('form', { name: '新建需求' });
    submit();
    // Capture locks the host before Ant Form's asynchronous validators settle.
    expect(notifyBusy).toHaveBeenCalledWith(true);
    expect(adapter).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(cancel).not.toHaveBeenCalled();
    fireEvent.submit(form);
    await waitFor(() => expect(adapter).toHaveBeenCalledOnce());
    expect(notifyBusy).toHaveBeenCalledWith(true);
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(cancel).not.toHaveBeenCalled();
    await act(async () => { fireEvent.submit(form); });
    expect(adapter).toHaveBeenCalledOnce();
    await act(async () => { finish(); });
    await waitFor(() => expect(created).toHaveBeenCalledOnce());
    expect(notifyBusy.mock.calls.map(call => call[0])).toEqual([true, false]);
    expect(JSON.parse(adapter.mock.calls[0][0].data)).toMatchObject({ feedbackId: 'feedback-1', title: '复制需求', templateId: 'published-template' });
});
it('表单校验失败会解除容器锁定，不创建需求，允许取消', async () => {
    const notifyBusy = vi.fn();
    const cancel = vi.fn();
    await openCopy('published-template', 'feedback-1', { withHeader: false, onSubmittingChange: notifyBusy, onCancel: cancel });
    fireEvent.change(screen.getByLabelText('需求描述'), { target: { value: '' } });
    submit();
    expect(notifyBusy).toHaveBeenCalledWith(true);
    await waitFor(() => expect(notifyBusy.mock.calls.map(call => call[0])).toEqual([true, false]));
    expect(adapter).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(cancel).toHaveBeenCalledOnce();
});

it.each([2, 3])('复制旧版分站需求到模板 v%s 时保留分站字段', async (version) => {
    const templateId = `regional-v${version}`;
    fixture.templates.list.push({ id: templateId, name: '分站需求', templateKey: 'regional_requirement', version });
    render(<QueryClientProvider client={client}><MemoryRouter>
        <CreateRequirementPage embedded spaceId="space-1" navigateAfterCreated={false}
            initialValues={{ title: '复制分站需求', description: '保留分站业务内容', templateId: 'regional-v1',
                projectId: 'project-1', leadBusinessId: 'business-1', regionalInfo: { publicity: '暂定' },
                infoReviewSites: ['AU'], participants: { PD: ['user-1'] } }} />
    </MemoryRouter></QueryClientProvider>);
    await waitFor(() => expect((screen.getByLabelText('需求类型') as HTMLSelectElement).value).toBe(templateId));
    await waitFor(() => expect((screen.getByLabelText('所属站点') as HTMLInputElement).value).toBe('AU'));
    submit();
    await waitFor(() => expect(adapter).toHaveBeenCalledOnce());
    const requestBody = JSON.parse(adapter.mock.calls[0][0].data);
    expect(requestBody).toMatchObject({
        templateId, description: '保留分站业务内容', projectId: 'project-1', leadBusinessId: 'business-1',
        regionalInfo: { publicity: '暂定' }, infoReviewSites: ['AU'],
    });
});
it('线上分站模板 V1 可以先创建，之后补项目、主导业务线和参与人', async () => {
    fixture.templates.list.push({ id: 'production-regional-v1', name: '分站需求', templateKey: 'ldt_request', version: 1 });
    render(<QueryClientProvider client={client}><MemoryRouter>
        <CreateRequirementPage embedded spaceId="space-1" navigateAfterCreated={false}
            initialValues={{ title: '先建后补测试', description: '轻量建单', templateId: 'production-regional-v1', participants: { PD: [] } }} />
    </MemoryRouter></QueryClientProvider>);
    await screen.findByLabelText('分站信息');
    submit();
    await waitFor(() => expect(adapter).toHaveBeenCalledOnce());
    const requestBody = JSON.parse(adapter.mock.calls[0][0].data);
    expect(requestBody).toMatchObject({
        templateId: 'production-regional-v1', projectId: '', regionalInfo: {}, infoReviewSites: [],
    });
    expect(requestBody.leadBusinessId).toBeUndefined();
    expect(requestBody.members.every((member: { users: string[] }) => member.users.length === 0)).toBe(true);
});
it('创建失败后解除容器锁定，保留表单并允许重新提交', async () => {
    const notifyBusy = vi.fn();
    adapter.mockImplementationOnce(async config => { throw new AxiosError('Network Error', 'ERR_NETWORK', config); });
    const created = await openCopy('published-template', 'feedback-1', { withHeader: false, onSubmittingChange: notifyBusy });
    submit();
    await waitFor(() => expect(notifyBusy.mock.calls.map(call => call[0])).toEqual([true, false]));
    expect((screen.getByPlaceholderText('请输入需求名称') as HTMLInputElement).value).toBe('复制需求');
    submit();
    await waitFor(() => expect(created).toHaveBeenCalledOnce());
    expect(notifyBusy.mock.calls.map(call => call[0])).toEqual([true, false, true, false]);
});
async function expectUnavailable() {
    await waitFor(() => expect(fixture.notify).toHaveBeenCalledWith({ type: 'error', message: '原需求类型已不可用，请重新选择' }));
    expect((screen.getByLabelText('需求类型') as HTMLSelectElement).value).toBe('');
    expect(await screen.findByText('请选择需求类型')).toBeTruthy();
    expect((screen.getByPlaceholderText('请输入需求名称') as HTMLInputElement).value).toBe('复制需求');
    expect((screen.getByLabelText('需求描述') as HTMLTextAreaElement).value).toBe('保留原需求描述');
    expect(globalError).not.toHaveBeenCalled();
}
it('复制失效模板时拦截请求，重新选择后使用新模板创建', async () => {
    const created = await openCopy('draft-template');
    submit();
    await expectUnavailable();
    expect(adapter).not.toHaveBeenCalled();
    expect(created).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText('需求类型'), { target: { value: 'published-template' } });
    submit();
    await waitFor(() => expect(created).toHaveBeenCalledOnce());
    expect(JSON.parse(adapter.mock.calls[0][0].data)).toMatchObject({ templateId: 'published-template', title: '复制需求' });
});
it('复制有效模板时保持原模板并正常创建', async () => {
    const created = await openCopy('published-template');
    submit();
    await waitFor(() => expect(created).toHaveBeenCalledOnce());
    expect(adapter).toHaveBeenCalledOnce();
    expect(JSON.parse(adapter.mock.calls[0][0].data).templateId).toBe('published-template');
    expect(JSON.parse(adapter.mock.calls[0][0].data)).not.toHaveProperty('feedbackId');
    expect(fixture.notify).not.toHaveBeenCalledWith(expect.objectContaining({ type: 'error' }));
});
it('反馈入口完整复用表单，原创建请求只增加 feedbackId', async () => {
    const created = await openCopy('published-template', 'feedback-1');
    submit();
    await waitFor(() => expect(created).toHaveBeenCalledOnce());
    const config = adapter.mock.calls[0][0];
    expect(config.url).toBe('/api/requirements');
    expect(JSON.parse(config.data)).toMatchObject({
        feedbackId: 'feedback-1', title: '复制需求', description: '保留原需求描述',
        templateId: 'published-template', projectId: 'project-1', leadBusinessId: 'business-1',
    });
    expect(JSON.parse(config.data)).not.toHaveProperty('expectedVersion');
    expect(JSON.parse(config.data)).not.toHaveProperty('requestId');
});
it('反馈创建网络结果未知后重试使用同一幂等键，修改内容后使用新键', async () => {
    adapter.mockImplementationOnce(async config => {
        throw new AxiosError('Network Error', 'ERR_NETWORK', config);
    });
    const created = await openCopy('published-template', 'feedback-1');
    submit();
    await waitFor(() => expect(fixture.notify).toHaveBeenCalled());
    const firstKey = adapter.mock.calls[0][0].headers.get('Idempotency-Key');
    adapter.mockImplementationOnce(async config => {
        throw new AxiosError('Network Error', 'ERR_NETWORK', config);
    });
    submit();
    await waitFor(() => expect(adapter).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(screen.getByRole('button', { name: '创建' }).hasAttribute('disabled')).toBe(false));
    expect(adapter.mock.calls[1][0].headers.get('Idempotency-Key')).toBe(firstKey);
    expect(created).not.toHaveBeenCalled();
    fireEvent.change(screen.getByPlaceholderText('请输入需求名称'), { target: { value: '修改后的需求' } });
    submit();
    await waitFor(() => expect(created).toHaveBeenCalledOnce());
    expect(adapter.mock.calls[2][0].headers.get('Idempotency-Key')).not.toBe(firstKey);
    expect(JSON.parse(adapter.mock.calls[2][0].data).feedbackId).toBe('feedback-1');
});
it('反馈草稿按反馈隔离，关联 ID 只能来自容器，成功不清除其他草稿', async () => {
    const ordinaryKey = buildFormDraftKey('requirement-create', ['space-1']);
    const firstKey = buildFormDraftKey('requirement-create', ['space-1', 'feedback-1']);
    const secondKey = buildFormDraftKey('requirement-create', ['space-1', 'feedback-2']);
    writeFormDraft(ordinaryKey, { values: { title: '普通入口草稿' } });
    writeFormDraft(secondKey, { values: { title: '另一个反馈草稿' } });
    writeFormDraft(firstKey, { values: {
        title: '当前反馈需求草稿', description: '当前需求描述', priority: 'P2',
        templateId: 'published-template', project: 'project-1', leadBusinessId: 'business-1',
        participants: { PD: ['user-1'] }, feedbackId: '伪造的草稿关联',
    } });
    const ordinaryDraft = window.localStorage.getItem(ordinaryKey);
    const secondDraft = window.localStorage.getItem(secondKey);
    const onCreated = vi.fn(() => view.unmount());
    const view = render(<QueryClientProvider client={client}><MemoryRouter>
        <CreateRequirementPage embedded spaceId="space-1" feedbackId="feedback-1"
            navigateAfterCreated={false} onCreated={onCreated} />
    </MemoryRouter></QueryClientProvider>);
    await waitFor(() => expect((screen.getByPlaceholderText('请输入需求名称') as HTMLInputElement).value).toBe('当前反馈需求草稿'));
    submit();
    await waitFor(() => expect(onCreated).toHaveBeenCalledOnce());
    expect(JSON.parse(adapter.mock.calls[0][0].data)).toMatchObject({
        feedbackId: 'feedback-1', title: '当前反馈需求草稿', description: '当前需求描述',
    });
    expect(window.localStorage.getItem(firstKey)).toBeNull();
    expect(window.localStorage.getItem(ordinaryKey)).toBe(ordinaryDraft);
    expect(window.localStorage.getItem(secondKey)).toBe(secondDraft);
});
it('反馈创建结果未知后重新打开表单，继续复用首次请求的幂等键', async () => {
    adapter.mockImplementationOnce(async config => {
        throw new AxiosError('Network Error', 'ERR_NETWORK', config);
    });
    await openCopy('published-template', 'feedback-1');
    submit();
    await waitFor(() => expect(fixture.notify).toHaveBeenCalled());
    const key = adapter.mock.calls[0][0].headers.get('Idempotency-Key');
    cleanup();
    const created = await openCopy('published-template', 'feedback-1');
    submit();
    await waitFor(() => expect(created).toHaveBeenCalledOnce());
    expect(adapter.mock.calls[1][0].headers.get('Idempotency-Key')).toBe(key);
    // A subsequent deliberate creation after known success is a new operation.
    cleanup();
    const nextCreated = await openCopy('published-template', 'feedback-1');
    submit();
    await waitFor(() => expect(nextCreated).toHaveBeenCalledOnce());
    expect(adapter.mock.calls[2][0].headers.get('Idempotency-Key')).not.toBe(key);
});
it('提交时模板刚失效，HTTP 400 仅显示中文提示并允许重选', async () => {
    adapter.mockImplementationOnce(async config => {
        throw new AxiosError('Request failed with status code 400', 'ERR_BAD_REQUEST', config, undefined, {
            config, status: 400, statusText: 'Bad Request', headers: {},
            data: { code: 400, message: 'requirement template not found' },
        });
    });
    const created = await openCopy('published-template');
    submit();
    await expectUnavailable();
    expect(adapter).toHaveBeenCalledOnce();
    expect(created).not.toHaveBeenCalled();
    expect(fixture.notify).toHaveBeenCalledTimes(1);
});
it('其他创建错误保留原提示与所选模板', async () => {
    adapter.mockImplementationOnce(async config => ({
        config, status: 200, statusText: 'OK', headers: {}, data: { code: 400, message: 'project not found' },
    }));
    const created = await openCopy('published-template');
    submit();
    await waitFor(() => expect(fixture.notify).toHaveBeenCalledExactlyOnceWith({ type: 'error', message: 'project not found' }));
    expect((screen.getByLabelText('需求类型') as HTMLSelectElement).value).toBe('published-template');
    expect(globalError).not.toHaveBeenCalled();
    expect(created).not.toHaveBeenCalled();
});

function addCrossSpaceBusinesses() {
    fixture.tree.list[0].businesses.push({ id: 'business-2', name: '同空间其他业务线', status: 'ACTIVE', children: [] });
    fixture.tree.list.push({ id: 'space-other', name: '其他空间', status: 'ACTIVE', businesses: [{ id: 'business-other', name: '外部业务线', status: 'ACTIVE', children: [] }] });
}
it('反馈关联新建仅展示当前空间业务线，允许同空间其他主导业务线', async () => {
    addCrossSpaceBusinesses();
    const created = await openCopy('published-template', 'feedback-1');
    const candidates = JSON.stringify(fixture.sidebar.mock.calls[fixture.sidebar.mock.calls.length - 1]?.[0]);
    expect(candidates).toContain('business-2');
    expect(candidates).not.toContain('business-other');
    fireEvent.change(screen.getByLabelText('主导业务线'), { target: { value: 'business-2' } });
    submit();
    await waitFor(() => expect(created).toHaveBeenCalledOnce());
    expect(JSON.parse(adapter.mock.calls[0][0].data)).toMatchObject({ spaceId: 'space-1', leadBusinessId: 'business-2', feedbackId: 'feedback-1' });
});
it('反馈旧草稿的跨空间业务线在提交前拦截，保留标题描述', async () => {
    addCrossSpaceBusinesses();
    await openCopy('published-template', 'feedback-1');
    fireEvent.change(screen.getByLabelText('主导业务线'), { target: { value: 'business-other' } });
    submit();
    await waitFor(() => expect(fixture.notify).toHaveBeenCalledWith(expect.objectContaining({ message: '请选择当前空间内的有效业务线' })));
    expect(adapter).not.toHaveBeenCalled();
    expect((screen.getByPlaceholderText('请输入需求名称') as HTMLInputElement).value).toBe('复制需求');
    expect((screen.getByLabelText('需求描述') as HTMLTextAreaElement).value).toBe('保留原需求描述');
});
it('普通需求新建保持原有跨空间业务线候选', async () => {
    addCrossSpaceBusinesses();
    await openCopy('published-template');
    expect(JSON.stringify(fixture.sidebar.mock.calls[fixture.sidebar.mock.calls.length - 1]?.[0])).toContain('business-other');
});
it('反馈固定空间不因空间清单未包含该项而退回其他空间', async () => {
    fixture.spaces.list = [{ id: 'space-other', name: '其他空间' }];
    const created = await openCopy('published-template', 'feedback-1');
    submit();
    await waitFor(() => expect(created).toHaveBeenCalledOnce());
    expect(JSON.parse(adapter.mock.calls[0][0].data).spaceId).toBe('space-1');
});
it('反馈需求创建服务端业务线校验显示中文字段提示并保留输入', async () => {
    adapter.mockImplementationOnce(async config => {
        throw new AxiosError('Request failed with status code 400', 'ERR_BAD_REQUEST', config, undefined, {
            config, status: 400, statusText: 'Bad Request', headers: {},
            data: { code: 400, errorCode: 'FIELD_VALIDATION_ERROR', message: '请检查填写内容', data: { fieldErrors: { leadBusinessId: '请选择当前空间内的有效业务线' } } },
        });
    });
    const created = await openCopy('published-template', 'feedback-1');
    submit();
    await waitFor(() => expect(fixture.notify).toHaveBeenCalledWith(expect.objectContaining({ message: '请选择当前空间内的有效业务线' })));
    expect(screen.getByText('请选择当前空间内的有效业务线')).toBeTruthy();
    expect(created).not.toHaveBeenCalled();
    expect((screen.getByPlaceholderText('请输入需求名称') as HTMLInputElement).value).toBe('复制需求');
    expect((screen.getByLabelText('需求描述') as HTMLTextAreaElement).value).toBe('保留原需求描述');
});

it('主导业务线与协作业务线重复时阻止请求并保留可重试表单', async () => {
    const created = await openCopy('published-template', 'feedback-1', { collaborationBusinessIds: ['business-1'] });
    submit();
    await waitFor(() => expect(fixture.notify).toHaveBeenCalledWith(expect.objectContaining({ message: '协作业务线不能包含主导业务线，请移除后重试' })));
    expect(adapter).not.toHaveBeenCalled();
    expect(created).not.toHaveBeenCalled();
    expect(screen.getByDisplayValue('复制需求')).toBeTruthy();
    expect((screen.getByRole('button', { name: '创建' }) as HTMLButtonElement).disabled).toBe(false);
});


it('新建需求参与人员按详情角色顺序展示，保留原角色与必填配置', async () => {
    const participantRoles = [
        { role: 'TS', required: false },
        { role: 'UI', required: false },
        { role: 'PD', required: true },
        { role: 'PMO', required: false },
        { role: 'QC', required: false },
        { role: 'DEV', required: false },
    ];
    render(<QueryClientProvider client={client}><MemoryRouter>
        <CreateRequirementPage embedded spaceId="space-1" initialValues={{
            title: '排序展示', templateId: 'published-template', participantRoles,
        }} />
    </MemoryRouter></QueryClientProvider>);
    await waitFor(() => {
        const displayed = fixture.participantRows.mock.lastCall?.[0];
        expect(displayed?.map((item: { role: string }) => item.role)).toEqual(['PMO', 'PD', 'DEV', 'QC', 'UI', 'TS']);
        expect(displayed?.find((item: { role: string }) => item.role === 'PD').required).toBe(true);
    });
    expect(participantRoles.map(({ role }) => role)).toEqual(['TS', 'UI', 'PD', 'PMO', 'QC', 'DEV']);
    expect(adapter).not.toHaveBeenCalled();
});


it('关联需求支持键盘展开、Esc 仅关闭菜单并返回焦点', () => {
    const outer = vi.fn();
    render(<div onKeyDown={outer}><RelatedRequirementSelect options={[]} onSearch={() => {}} /></div>);
    const trigger = screen.getByRole('combobox', { name: '选择关联需求' });
    fireEvent.keyDown(trigger, { key: 'Enter' }); expect(screen.getByRole('listbox')).not.toBeNull();
    fireEvent.keyDown(screen.getByLabelText('搜索关联需求'), { key: 'Escape' });
    expect(screen.queryByRole('listbox')).toBeNull(); expect(document.activeElement).toBe(trigger); expect(outer).not.toHaveBeenCalled();
});
it('关联 Tag 的键盘激活只移除该项，不展开菜单', () => {
    const change = vi.fn();
    render(<RelatedRequirementSelect selectedIds={['r1', 'r2']} options={[{ value: 'r1', label: '关联一' }, { value: 'r2', label: '关联二' }]} onSelectedIdsChange={change} onSearch={() => {}} />);
    // Native buttons dispatch click for keyboard activation; removal must not depend on mousedown.
    fireEvent.click(screen.getByRole('button', { name: '移除 关联一' }));
    expect(change).toHaveBeenCalledExactlyOnceWith(['r2']); expect(screen.queryByRole('listbox')).toBeNull();
});

it('关联需求多选关闭才回填创建草稿，未改关闭不回填', () => {
    const change = vi.fn();
    render(<RelatedRequirementSelect selectedIds={[]} options={[{ value: 'r1', label: '关联一' }]} onSearch={() => {}} onSelectedIdsChange={change} />);
    fireEvent.click(screen.getByRole('combobox', { name: '选择关联需求' }));
    fireEvent.keyDown(screen.getByLabelText('搜索关联需求'), { key: 'Escape' });
    expect(change).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('combobox'));
    fireEvent.click(screen.getByRole('button', { name: '关联一' }));
    expect(change).not.toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: '确定' })).toBeNull();
    fireEvent.keyDown(screen.getByLabelText('搜索关联需求'), { key: 'Escape' });
    expect(change).toHaveBeenCalledExactlyOnceWith(['r1']);
    expect(screen.queryByRole('listbox')).toBeNull();
});

it('submits the monitor source with the confirmed form fields', async () => {
    const created = vi.fn();
    render(<QueryClientProvider client={client}><MemoryRouter>
        <CreateRequirementPage embedded spaceId="space-1" navigateAfterCreated={false} onCreated={created}
            competitorMonitorSource={{ deliveryId: 'delivery-1', itemId: 'item-1' }}
            initialValues={{ title: '监控候选', description: '<p>待确认</p>', templateId: 'published-template', projectId: 'project-1', leadBusinessId: 'business-1', participants: { PD: ['user-1'], PMO: ['user-1'] } }} />
    </MemoryRouter></QueryClientProvider>);
    await waitFor(() => expect((screen.getByLabelText('主导业务线') as HTMLInputElement).value).toBe('business-1'));
    submit();
    await waitFor(() => expect(created).toHaveBeenCalled());
    const body = JSON.parse(adapter.mock.calls.find(([config]) => config.url === '/api/requirements')![0].data);
    expect(body).toMatchObject({ competitorMonitorSource: { deliveryId: 'delivery-1', itemId: 'item-1' }, title: '监控候选', spaceId: 'space-1' });
});

it('常规需求空 PMO 拦截创建，切换快速优化后可创建', async () => {
    fixture.templates.list = [{ id: 'regular', name: '新产品需求' }, { id: 'quick', name: '快速优化' }];
    const created = await openCopy('regular');
    submit();
    await waitFor(() => expect(fixture.notify).toHaveBeenCalledWith(expect.objectContaining({ message: '请选择PMO参与人' })));
    expect(adapter).not.toHaveBeenCalled();
    fireEvent.change(screen.getByLabelText('需求类型'), { target: { value: 'quick' } });
    await waitFor(() => expect(fixture.participantRows.mock.lastCall?.[0].find((role: any) => role.role === 'PMO').required).toBe(false));
    submit();
    await waitFor(() => expect(created).toHaveBeenCalledOnce());
    expect(JSON.parse(adapter.mock.calls[0][0].data).templateId).toBe('quick');
});
it.each([['one'], ['one', 'two']])('常规需求 PMO %j 原样提交并在类型切换后保留', async (...pmo) => {
    fixture.templates.list = [{ id: 'regular', name: '新产品需求' }, { id: 'quick', name: '快速优化' }];
    const created = await openCopy('regular', undefined, { pmo });
    fireEvent.change(screen.getByLabelText('需求类型'), { target: { value: 'quick' } });
    fireEvent.change(screen.getByLabelText('需求类型'), { target: { value: 'regular' } });
    submit();
    await waitFor(() => expect(created).toHaveBeenCalledOnce());
    expect(JSON.parse(adapter.mock.calls[0][0].data).members).toEqual(expect.arrayContaining([expect.objectContaining({ roleKey: 'PMO', users: pmo })]));
});

it('创建时在同一个请求保存关注人并去重', async () => {
    const created = await openCopy('published-template', undefined, { watcherIds: ['one', 'two', 'one'] });
    submit();
    await waitFor(() => expect(created).toHaveBeenCalled());
    expect(JSON.parse(adapter.mock.calls[0][0].data).members).toEqual(expect.arrayContaining([{ memberType: 'WATCHER', users: ['one', 'two'] }]));
});
