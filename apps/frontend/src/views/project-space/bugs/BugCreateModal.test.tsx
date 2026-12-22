import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import type { ChangeEvent, ReactNode } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';
import { Form } from 'antd';
import { BugCreateModal } from './BugCreateModal';
import { rememberFeedbackBugCreateAttempt } from '@/views/project-space/feedback/feedbackBugCreateAttempt';

const m = vi.hoisted(() => ({
    create: vi.fn(),
    notify: vi.fn(),
    feedbackCreate: vi.fn(),
    businessTree: vi.fn(),
    realBusinessTree: false,
    stubRelatedRequirementField: false,
    relatedSearch: vi.fn(),
    relatedFieldProps: vi.fn(),
}));

afterEach(async () => {
    cleanup();
    // Ant Design Form leaves a 10 ms useDebounce update after unmount.
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 20)); });
});

const ENUMS = {
    severity: [{ key: 'major', cnValue: '严重' }, { key: 'minor', cnValue: '一般' }],
    bugType: [{ key: 'functional', cnValue: '功能问题' }],
    clientType: [{ key: 'fe', cnValue: 'Web' }, { key: 'app', cnValue: 'App' }],
    discoveryMethod: [{ key: 'qc_test', cnValue: 'QC测试' }],
    discoveryPhase: [{ key: 'test', cnValue: '测试' }],
    autoSource: [],
};

vi.mock('@/api/bugApi', () => ({
    useBugEnumsQuery: () => ({ data: ENUMS, isPending: false }),
    useCreateBugMutation: () => ({ mutateAsync: m.create }),
}));
vi.mock('@/api/feedbackApi', () => ({ createFeedbackBug: m.feedbackCreate }));
vi.mock('@/api/dashboardApi', () => ({ fetchDashboardRequirements: async () => ({ list: [], hasMore: false, page: 1 }) }));
vi.mock('@/api/parentBusinessApi', async () => {
    const actual = await vi.importActual<typeof import('@/api/parentBusinessApi')>('@/api/parentBusinessApi');
    return { ...actual, useBusinessTreeQuery: m.businessTree,
        getSelectableBusinessTreeCascaderOptions: (...args: Parameters<typeof actual.getSelectableBusinessTreeCascaderOptions>) => m.realBusinessTree ? actual.getSelectableBusinessTreeCascaderOptions(...args) : [],
        resolveBusinessLineOptionSelection: (options: Parameters<typeof actual.resolveBusinessLineOptionSelection>[0], value?: string) => m.realBusinessTree ? actual.resolveBusinessLineOptionSelection(options, value) : (value === 'biz-1' ? { value: 'biz-1', label: '交易业务线' } : undefined),
    };
});
vi.mock('@/api/requirementApi', () => ({
    useUsersQuery: () => ({ data: { list: [{ id: 'u1', username: 'Wick', userKey: 'wick' }] }, isLoading: false, isFetching: false }),
    useRequirementQuery: () => ({ data: undefined }),
    useSearchRequirementsForRelatedQuery: m.relatedSearch,
}));
vi.mock('@/api/attachmentApi', () => ({ createAttachment: vi.fn() }));
vi.mock('@/api/projectMaterialsApi', () => ({ uploadProjectMaterial: vi.fn() }));
vi.mock('@/store/useCurrentUserStore', () => ({
    useCurrentUserStore: (selector: (state: { user: { username: string; userId: string } }) => unknown) => selector({ user: { username: 'Me', userId: 'user-1' } }),
}));
vi.mock('@/components/rich-text-editor', () => ({
    RichTextEditor: ({ value, onChange }: { value?: string; onChange?: (next: string) => void }) => (
        <textarea aria-label="描述编辑器" value={value ?? ''} onChange={(event) => onChange?.(event.target.value)} />
    ),
}));
vi.mock('@/components/SidebarBusinessLineSelect', async () => {
    const actual = await vi.importActual<typeof import('@/components/SidebarBusinessLineSelect')>('@/components/SidebarBusinessLineSelect');
    return { ...actual, SidebarBusinessLineSelect: (props: Parameters<typeof actual.SidebarBusinessLineSelect>[0]) => m.realBusinessTree
        ? <actual.SidebarBusinessLineSelect {...props} />
        : <button type="button" onClick={() => props.onChange?.('biz-1')}>业务线 交易业务线</button> };
});
vi.mock('@/ui/RightDrawer', () => ({ RightDrawer: () => null }));
vi.mock('@/views/requirement-lifecycle/RelatedRequirementsSidebarField', async () => {
    const actual = await vi.importActual<typeof import('@/views/requirement-lifecycle/RelatedRequirementsSidebarField')>('@/views/requirement-lifecycle/RelatedRequirementsSidebarField');
    return {
        ...actual,
        RelatedRequirementsSidebarField: (props: Parameters<typeof actual.RelatedRequirementsSidebarField>[0]) => {
            m.relatedFieldProps(props);
            if (!m.stubRelatedRequirementField) return <actual.RelatedRequirementsSidebarField {...props} />;
            const { selectedRequirements, onChange, onChangeItems } = props;
            return (
                <div>
                    <span>关联需求</span>
                    <button type="button" onClick={() => {
                        const item = { id: 'req-1', title: 'REQ-1 登录需求' };
                        onChangeItems?.([item]);
                        void onChange?.([item.id]);
                    }}>选择 REQ-1</button>
                    <div data-testid="selected-requirement">{selectedRequirements[0]?.title ?? '未选择'}</div>
                    <div data-testid="selected-requirement-option" data-selected={String(selectedRequirements[0]?.id === 'req-1')} />
                </div>
            );
        },
    };
});
type StubOption = { value: string; label: string };
function OptionButtons({ data, onChange, prefix }: { data: StubOption[]; onChange: (value: string) => void; prefix: string }) {
    return (
        <div>
            {data.map((option) => (
                <button key={option.value} type="button" onClick={() => onChange(option.value)}>{`${prefix}${option.label}`}</button>
            ))}
        </div>
    );
}
vi.mock('@gate/gate-ui', async () => ({
    ...await vi.importActual<typeof import('@gate/gate-ui')>('@gate/gate-ui'),
    showNotification: m.notify,
    Tooltip: ({ children }: { children: ReactNode }) => children,
    Avatar: ({ name }: { name: string }) => <span role="img" aria-label={name}>{name}</span>,
    Button: ({ children, onClick, disabled, loading }: { children: ReactNode; onClick?: () => void; disabled?: boolean; loading?: boolean }) => (
        <button type="button" disabled={disabled || loading} onClick={onClick}>{children}</button>
    ),
    Checkbox: ({ checked, label, onChange }: { checked?: boolean; label?: ReactNode; onChange?: (event: { currentTarget: { checked: boolean } }) => void }) => (
        <label><input type="checkbox" checked={Boolean(checked)} onChange={(event) => onChange?.({ currentTarget: { checked: event.target.checked } })} />{label}</label>
    ),
    Input: ({ value, onChange, placeholder, maxLength, rightSection }: { value?: string; onChange?: (event: ChangeEvent<HTMLInputElement>) => void; placeholder?: string; maxLength?: number; rightSection?: ReactNode }) => (
        <span><input value={value ?? ''} onChange={onChange} placeholder={placeholder} maxLength={maxLength} />{rightSection}</span>
    ),
    Select: ({ data, onChange }: { data: StubOption[]; onChange: (value: string) => void }) => <OptionButtons data={data} onChange={onChange} prefix="选项 " />,
    SearchMultiSelect: ({ data, value, onChange }: { data: StubOption[]; value: string[]; onChange: (value: string[]) => void }) => (
        <OptionButtons data={data} onChange={(next) => onChange([...value, next])} prefix="多选 " />
    ),
}));
vi.mock('@/ui', async () => ({
    ...await vi.importActual<typeof import('@/ui')>('@/ui'),
    SidebarUserMultiSelect: ({ data, value, onChange, defaultDropdownOpened, onDropdownClose, targetComponent }: { targetComponent?: (props: { onClick: () => void; dropdownOpened: boolean }) => ReactNode; data: StubOption[]; value: string[]; onChange: (value: string[]) => void; defaultDropdownOpened?: boolean; onDropdownClose?: () => void }) => (
        <div>
            {targetComponent?.({ onClick: () => {}, dropdownOpened: true })}
            <button type="button" onClick={onDropdownClose}>关闭成员面板</button>
            {defaultDropdownOpened ? <OptionButtons data={data} onChange={id => onChange(value.includes(id) ? value.filter(item => item !== id) : [...value, id])} prefix="成员 " /> : null}
        </div>
    ),
}));

// 侧栏每行是「标签 span + 值区」，按标签文字定位整行
function sidebarRow(sidebar: HTMLElement, label: string) {
    const labelNode = within(sidebar).getAllByText(label).find((node) => node.tagName === 'SPAN' && node.firstChild?.textContent === label);
    if (!labelNode?.parentElement) throw new Error(`未找到属性行：${label}`);
    return labelNode.parentElement;
}

function view(props: Partial<Parameters<typeof BugCreateModal>[0]> = {}) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <QueryClientProvider client={client}>
            <MemoryRouter>
                <BugCreateModal open spaceId="space-1" onClose={vi.fn()} {...props} />
            </MemoryRouter>
        </QueryClientProvider>,
    );
}

it.each([false, true])('shows required marks and empty defaults only for feedback entry: %s', (feedback) => {
    view(feedback ? { embedded: true, feedbackContext: { id: 'feedback-required', version: 3, onLinked: vi.fn() } } : {});
    const sidebar = screen.getByRole('complementary', { name: 'BUG 属性' });
    for (const [label, defaultLabel] of [['严重程度', '严重'], ['发现方式', 'QC测试'], ['发现阶段', '测试'], ['是否必现', '必现']]) {
        const row = sidebarRow(sidebar, label);
        expect(row.textContent?.includes('*')).toBe(feedback);
        if (feedback) expect(within(row).getByRole('button').textContent).toBe(`选择${label}`);
        else expect(within(row).getByRole('button').textContent).toContain(defaultLabel);
    }
    expect(sidebarRow(sidebar, '创建来源').textContent?.includes('*')).toBe(false);
});

beforeEach(() => {
    vi.clearAllMocks();
    m.stubRelatedRequirementField = false;
    m.relatedSearch.mockReturnValue({ data: [], isFetching: false });
    m.realBusinessTree = false;
    m.businessTree.mockReturnValue({ data: { list: [] } });
    // antd Form 的响应式布局在 jsdom 里需要 matchMedia
    vi.stubGlobal('matchMedia', () => ({ matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
    window.localStorage.clear();
    window.sessionStorage.clear();
    m.create.mockResolvedValue({ id: 'bug-1', projectId: 'p-1' });
});

it('limits feedback Bug creation to the current space while allowing its other business lines', async () => {
    m.realBusinessTree = true;
    m.businessTree.mockReturnValue({ data: { list: [
        { id: 'space-1', name: '当前空间', status: 'ACTIVE', businesses: [
            { id: 'biz-1', name: '反馈主导业务线', status: 'ACTIVE' },
            { id: 'biz-2', name: '同空间其他业务线', status: 'ACTIVE' },
        ] },
        { id: 'space-2', name: '外部空间', status: 'ACTIVE', businesses: [{ id: 'foreign', name: '外部业务线', status: 'ACTIVE' }] },
    ] } });
    view({ embedded: true, feedbackContext: { id: 'feedback-1', version: 3, onLinked: vi.fn() } });
    const sidebar = screen.getByRole('complementary', { name: 'BUG 属性' });
    fireEvent.click(within(sidebarRow(sidebar, '主导业务线')).getByRole('button'));
    fireEvent.change(screen.getByPlaceholderText('搜索业务线'), { target: { value: '业务线' } });
    // Searching displays matching business paths directly, without a parent navigation step.
    expect(await screen.findByRole('button', { name: /同空间其他业务线/ })).toBeTruthy();
    expect(screen.queryByRole('button', { name: /外部空间|外部业务线/ })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: /同空间其他业务线/ }));
    await waitFor(() => expect(within(sidebarRow(sidebar, '主导业务线')).getByText(/同空间其他业务线/)).toBeTruthy());
});

it('reuses the original Bug form and retries an unresolved feedback creation with the same body and key', async () => {
    const attempt = { key: 'stable-bug', input: { expectedVersion: 3, bug: { title: '反馈中的 BUG', description: '<p>原描述</p>', severity: 'major' as const, bugType: 'functional', clientType: ['fe'], discoveryMethod: 'qc_test', discoveryPhase: 'test', reproducible: 'consistent' as const, primaryBusinessId: 'biz-1', spaceId: 'space-1', assigneeUserIds: ['u1'] } } };
    rememberFeedbackBugCreateAttempt('user-1', 'feedback-1', attempt);
    m.feedbackCreate.mockRejectedValueOnce(new Error('网络中断')).mockResolvedValueOnce({ operationId: 'operation', bug: { id: 'bug-1', projectId: 'p-1' }, linkId: 'link-1', detail: { id: 'feedback-1', version: 4 } });
    const linked = vi.fn();
    const first = view({ feedbackContext: { id: 'feedback-1', version: 3, onLinked: linked } });
    await screen.findByText('上次创建结果尚未确认');
    fireEvent.click(screen.getByRole('button', { name: '重试创建' }));
    await waitFor(() => expect(m.feedbackCreate).toHaveBeenCalledTimes(1));
    expect(m.create).not.toHaveBeenCalled();
    first.unmount();
    view({ feedbackContext: { id: 'feedback-1', version: 3, onLinked: linked } });
    fireEvent.click(screen.getByRole('button', { name: '重试创建' }));
    await waitFor(() => expect(m.feedbackCreate).toHaveBeenCalledTimes(2));
    expect(m.feedbackCreate.mock.calls[0]).toEqual(['feedback-1', attempt.input, attempt.key]);
    expect(m.feedbackCreate.mock.calls[1]).toEqual(m.feedbackCreate.mock.calls[0]);
    await waitFor(() => expect(linked).toHaveBeenCalledWith({ id: 'feedback-1', version: 4 }));
    expect(window.sessionStorage.length).toBe(0);
});

it('shows the feedback business scope error in Chinese and unlocks the retained form for correction', async () => {
    const attempt = { key: 'invalid-business', input: { expectedVersion: 3, bug: { title: '待修正的 BUG', description: '<p>保留描述</p>', severity: 'major' as const, bugType: 'functional', clientType: ['fe'], discoveryMethod: 'qc_test', discoveryPhase: 'test', reproducible: 'consistent' as const, primaryBusinessId: 'biz-1', spaceId: 'space-1', assigneeUserIds: ['u1'] } } };
    rememberFeedbackBugCreateAttempt('user-1', 'feedback-1', attempt);
    m.feedbackCreate.mockRejectedValueOnce(Object.assign(new Error('请检查填写内容'), { status: 400, fieldErrors: { primaryBusinessId: '请选择当前空间内的有效业务线' } }));
    view({ feedbackContext: { id: 'feedback-1', version: 3, onLinked: vi.fn() } });
    fireEvent.click(await screen.findByRole('button', { name: '重试创建' }));
    await screen.findByText('请选择当前空间内的有效业务线');
    expect(m.notify).toHaveBeenCalledWith({ type: 'error', message: '请选择当前空间内的有效业务线' });
    expect(screen.queryByText('上次创建结果尚未确认')).toBeNull();
    expect((screen.getByPlaceholderText('一句话描述这个BUG') as HTMLInputElement).value).toBe('待修正的 BUG');
    expect(screen.getByRole('button', { name: '创建' }).hasAttribute('disabled')).toBe(false);
});

it('passes the selected unregistered requirementId to the BUG sidebar', async () => {
    m.stubRelatedRequirementField = true;
    view();
    const sidebar = screen.getByRole('complementary', { name: 'BUG 属性' });

    expect(within(sidebar).getByTestId('selected-requirement').textContent).toBe('未选择');
    fireEvent.click(within(sidebar).getByRole('button', { name: '选择 REQ-1' }));

    await waitFor(() => {
        expect(within(sidebar).getByTestId('selected-requirement').textContent).toBe('REQ-1 登录需求');
        expect(within(sidebar).getByTestId('selected-requirement-option').getAttribute('data-selected')).toBe('true');
    });
});

it('renders left main content and right property sidebar aligned with the requirement create page', () => {
    view();
    expect(screen.getByRole('heading', { name: '新建BUG' })).toBeTruthy();
    expect(screen.getByPlaceholderText('一句话描述这个BUG')).toBeTruthy();
    expect(screen.getByLabelText('描述编辑器')).toBeTruthy();
    // 上传说明统一收进 Tooltip，不再是常驻文字
    expect(screen.queryByText(/图片、MP4及常见视频/)).toBeNull();

    const sidebar = screen.getByRole('complementary', { name: 'BUG 属性' });
    const sections = within(sidebar).getAllByRole('heading', { level: 3 }).map((node) => node.textContent);
    expect(sections).toEqual(['属性', '归属关联', '参与人员']);
    const labels = ['严重程度', '类型', '所属端', '发现方式', '发现阶段', '是否必现', '创建来源', '主导业务线', '关联需求', '经办人', '创建人'];
    const text = sidebar.textContent ?? '';
    expect(labels.map((label) => text.indexOf(label))).toEqual([...labels.map((label) => text.indexOf(label))].sort((a, b) => a - b));
    // 属性行标签不带必填 *
    const starred = Array.from(sidebar.querySelectorAll('span')).filter((node) => node.textContent?.startsWith('*') && node.textContent.length > 1);
    expect(starred).toEqual([]);
    expect(within(sidebar).queryByText('状态')).toBeNull();
    expect(within(sidebar).queryByText('标签')).toBeNull();

    // 默认值：等级 / 手段 / 阶段 / 是否必现预填，类型与所属端留空
    for (const label of ['严重', 'QC测试', '测试', '必现']) {
        expect(within(sidebar).getByText(label), label).toBeTruthy();
    }
    // 未选择的字段使用统一的文本或人员空值，仍可进入原编辑器。
    for (const label of ['类型', '经办人']) {
        expect(within(sidebarRow(sidebar, label)).getByText(`选择${label}`), label).toBeTruthy();
    }
    expect(within(sidebar).getByRole('button', { name: '添加关联需求' })).toBeTruthy();
    expect(within(sidebarRow(sidebar, '所属端')).getByRole('button')).toBeTruthy();
    for (const label of ['类型', '所属端']) {
        // 部分图标把颜色放在外层 span 上（如类型），一并取用
        const icon = sidebarRow(sidebar, label).querySelector('svg');
        const colorClass = `${icon?.getAttribute('class') ?? ''} ${icon?.parentElement?.getAttribute('class') ?? ''}`;
        expect(colorClass, label).toContain('--color-text-text-tertiary');
    }
    // 创建来源无值：占位「请选择」，图标与占位文字同色
    const autoSourceIcon = sidebarRow(sidebar, '创建来源').querySelector('svg');
    expect(autoSourceIcon?.getAttribute('class')).toContain('--color-text-text-tertiary');
    expect(within(sidebar).getAllByText('Me').length).toBeGreaterThan(0);
    expect(screen.getByText('未选择关联需求，创建后不会关联')).toBeTruthy();
});

it('blocks creation until the assignee is selected, then submits sidebar values', async () => {
    view();
    fireEvent.change(screen.getByPlaceholderText('一句话描述这个BUG'), { target: { value: '登录失败' } });
    fireEvent.change(screen.getByLabelText('描述编辑器'), { target: { value: '<p>步骤</p>' } });
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    await waitFor(() => expect(screen.getByText('请选择经办人')).toBeTruthy());
    expect(m.create).not.toHaveBeenCalled();
    // 校验提示与输入框内的文字左对齐：标签列 72px + 值区 px-2
    const explainItem = screen.getByText('请选择经办人').closest('.ant-form-item');
    expect(explainItem?.className).toContain('[&_.ant-form-item-explain]:pl-20');

    const sidebar = screen.getByRole('complementary', { name: 'BUG 属性' });
    // 类型无默认值，必须显式选择
    fireEvent.click(within(sidebarRow(sidebar, '类型')).getByRole('button'));
    fireEvent.click(screen.getByRole('button', { name: '选项 功能问题' }));
    fireEvent.click(within(sidebarRow(sidebar, '所属端')).getByRole('button'));
    fireEvent.click(screen.getByRole('button', { name: '多选 Web' }));
    fireEvent.click(screen.getByRole('button', { name: '多选 App' }));
    // 主导业务线必填（master 2026-09-20 改回）
    fireEvent.click(within(sidebarRow(sidebar, '主导业务线')).getByRole('button'));
    fireEvent.click(screen.getByRole('button', { name: '业务线 交易业务线' }));
    fireEvent.click(within(sidebarRow(sidebar, '经办人')).getByRole('button'));
    fireEvent.click(screen.getByRole('button', { name: '成员 Wick (wick)' }));

    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    await waitFor(() => expect(m.create).toHaveBeenCalledTimes(1));
    expect(m.create).toHaveBeenCalledWith(expect.objectContaining({
        title: '登录失败',
        severity: 'major',
        bugType: 'functional',
        clientType: ['fe', 'app'],
        discoveryMethod: 'qc_test',
        discoveryPhase: 'test',
        reproducible: 'consistent',
        assigneeUserIds: ['u1'],
        primaryBusinessId: 'biz-1',
        spaceId: 'space-1',
    }));
});

it('keeps the linked requirement DEV candidates and requires a manual choice when multiple members match the client type', async () => {
    view({ fixedRequirement: {
        id: 'req-1',
        title: '登录改版',
        members: [{ roleKey: 'DEV', users: [
            { userId: 'u-wick', username: 'Wick-Codrive-FE-RDJ', userKey: 'wick-fe' },
            { userId: 'u-amy', username: 'Amy-fe', userKey: 'amy' },
            { userId: 'u-tom', username: 'Tom-App', userKey: 'tom' },
        ] }],
    } });
    const sidebar = screen.getByRole('complementary', { name: 'BUG 属性' });
    // 经办人下拉：关联需求的 DEV 排在全员列表之前
    fireEvent.click(within(sidebarRow(sidebar, '经办人')).getByRole('button'));
    const memberButtons = screen.getAllByRole('button', { name: /^成员 / }).map((node) => node.textContent);
    expect(memberButtons.slice(0, 3)).toEqual(['成员 Wick-Codrive-FE-RDJ (wick-fe)', '成员 Amy-fe (amy)', '成员 Tom-App (tom)']);
    expect(memberButtons).toContain('成员 Wick (wick)');
    fireEvent.click(within(sidebarRow(sidebar, '所属端')).getByRole('button'));
    fireEvent.click(screen.getByRole('button', { name: '多选 Web' }));
    // 两位 DEV 都匹配 Web，现有规则不会自动选人。
    expect(within(sidebarRow(sidebar, '经办人')).queryByRole('img')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '成员 Wick-Codrive-FE-RDJ (wick-fe)' }));
    fireEvent.click(screen.getByRole('button', { name: '成员 Amy-fe (amy)' }));
    await waitFor(() => expect(within(sidebarRow(sidebar, '经办人')).getByRole('img', { name: 'Wick-Codrive-FE-RDJ (wick-fe)' })).toBeTruthy());
    expect(within(sidebarRow(sidebar, '经办人')).getByRole('img', { name: 'Amy-fe (amy)' })).toBeTruthy();
    expect(within(sidebarRow(sidebar, '经办人')).queryByRole('img', { name: 'Tom-App (tom)' })).toBeNull();

    fireEvent.click(within(sidebarRow(sidebar, '类型')).getByRole('button'));
    fireEvent.click(screen.getByRole('button', { name: '选项 功能问题' }));
    fireEvent.click(within(sidebarRow(sidebar, '主导业务线')).getByRole('button'));
    fireEvent.click(screen.getByRole('button', { name: '业务线 交易业务线' }));
    fireEvent.change(screen.getByPlaceholderText('一句话描述这个BUG'), { target: { value: '登录失败' } });
    fireEvent.change(screen.getByLabelText('描述编辑器'), { target: { value: '<p>步骤</p>' } });
    fireEvent.click(screen.getByRole('button', { name: '创建' }));
    await waitFor(() => expect(m.create).toHaveBeenCalledTimes(1));
    expect(m.create).toHaveBeenCalledWith(expect.objectContaining({ requirementId: 'req-1', clientType: ['fe'], assigneeUserIds: ['u-wick', 'u-amy'] }));
});

it('embeds the complete original form and reports creation progress to its association dialog', async () => {
    const attempt = { key: 'embedded-create', input: { expectedVersion: 3, bug: { title: '弹层新建 BUG', description: '<p>复用原描述</p>', severity: 'major' as const, bugType: 'functional', clientType: ['fe'], discoveryMethod: 'qc_test', discoveryPhase: 'test', reproducible: 'consistent' as const, primaryBusinessId: 'biz-1', spaceId: 'space-1', assigneeUserIds: ['u1'] } } };
    rememberFeedbackBugCreateAttempt('user-1', 'feedback-1', attempt);
    let finish!: (result: unknown) => void;
    m.feedbackCreate.mockReturnValueOnce(new Promise((resolve) => { finish = resolve; }));
    const progress = vi.fn();
    const linked = vi.fn();
    const close = vi.fn();
    view({ embedded: true, onSubmittingChange: progress, onClose: close, feedbackContext: { id: 'feedback-1', version: 3, onLinked: linked } });
    expect(screen.queryByRole('button', { name: '关闭新建 BUG' })).toBeNull();
    expect(screen.getByLabelText('描述编辑器')).toBeTruthy();
    expect(screen.getByRole('complementary', { name: 'BUG 属性' })).toBeTruthy();
    fireEvent.click(await screen.findByRole('button', { name: '重试创建' }));
    await waitFor(() => expect(progress).toHaveBeenLastCalledWith(true));
    expect(close).not.toHaveBeenCalled();
    expect(m.feedbackCreate).toHaveBeenCalledWith('feedback-1', attempt.input, attempt.key);
    finish({ operationId: 'created', bug: { id: 'bug-1', projectId: 'p-1' }, linkId: 'link-1', detail: { id: 'feedback-1', version: 4 } });
    await waitFor(() => expect(linked).toHaveBeenCalledWith({ id: 'feedback-1', version: 4 }));
    await waitFor(() => expect(progress).toHaveBeenLastCalledWith(false));
    expect(close).toHaveBeenCalledTimes(1);
    expect(m.create).not.toHaveBeenCalled();
});

it('locks the association dialog while asynchronous form validation is pending and unlocks after invalid input', async () => {
    let rejectValidation!: (failure: unknown) => void;
    const validating = new Promise<never>((_resolve, reject) => { rejectValidation = reject; });
    const useForm = Form.useForm;
    const spy = vi.spyOn(Form, 'useForm').mockImplementation((...args) => {
        const forms = useForm(...args);
        forms[0].validateFields = vi.fn(() => validating);
        return forms;
    });
    try {
        const progress = vi.fn();
        view({ embedded: true, onSubmittingChange: progress, feedbackContext: { id: 'feedback-1', version: 3, onLinked: vi.fn() } });
        fireEvent.click(screen.getByRole('button', { name: '创建' }));
        await waitFor(() => expect(progress).toHaveBeenLastCalledWith(true));
        expect(screen.getByRole('button', { name: '取消' }).hasAttribute('disabled')).toBe(true);
        expect(m.feedbackCreate).not.toHaveBeenCalled();
        expect(m.create).not.toHaveBeenCalled();
        act(() => { rejectValidation({ errorFields: [] }); });
        await waitFor(() => expect(progress).toHaveBeenLastCalledWith(false));
        expect(screen.getByRole('button', { name: '取消' }).hasAttribute('disabled')).toBe(false);
        expect(m.feedbackCreate).not.toHaveBeenCalled();
    } finally { spy.mockRestore(); }
});

it('reopens the assignee panel on the first click after it was closed', () => {
    view();
    const sidebar = screen.getByRole('complementary', { name: 'BUG 属性' });
    fireEvent.click(within(sidebarRow(sidebar, '经办人')).getByRole('button'));
    expect(screen.getByRole('button', { name: '成员 Wick (wick)' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '关闭成员面板' }));
    expect(screen.queryByRole('button', { name: /^成员 / })).toBeNull();
    // 第二次进入编辑态：面板必须立即展开，不能再点一次
    fireEvent.click(within(sidebarRow(sidebar, '经办人')).getByRole('button'));
    expect(screen.getByRole('button', { name: '成员 Wick (wick)' })).toBeTruthy();
});

it.each([true, false])('scopes related requirement search only for feedback creation (%s)', async (feedback) => {
    m.stubRelatedRequirementField = true;
    view({ feedbackContext: feedback ? { id: 'feedback-1', version: 3, onLinked: vi.fn() } : undefined });
    await waitFor(() => expect(m.relatedFieldProps).toHaveBeenLastCalledWith(expect.objectContaining({ spaceId: feedback ? 'space-1' : undefined })));
});
