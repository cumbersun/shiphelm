import { beforeEach, afterEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { ThemeProvider, showNotification } from '@gate/gate-ui';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { WorkItem } from '@/types/requirementWorkflow';
import type { StepDetail, TaskWorkflow } from './runtimeApi';
import { ManualWorkflow } from './ManualWorkflow';
import { request } from '@/utils/request';

const editorBehavior = vi.hoisted(() => ({ normalize: false }));
vi.mock('@gate/gate-ui', async importOriginal => ({ ...await importOriginal<typeof import('@gate/gate-ui')>(), showNotification: vi.fn() }));
vi.mock('@/components/RichTextEditor', async () => {
    const { forwardRef, useImperativeHandle, useEffect } = await import('react');
    return { RichTextEditor: forwardRef(({ value, onChange, disabled, onBlur }: { value: string; onChange: (html: string) => void; disabled: boolean; onBlur?: () => void }, ref) => {
        const html = editorBehavior.normalize && value && !value.startsWith('<') ? `<p>${value.replace(/\r\n|\r|\n/g, '<br>')}</p>` : value;
        useImperativeHandle(ref, () => ({ getHtmlAfterUploads: async () => html }));
        useEffect(() => { if (editorBehavior.normalize && html !== value) onChange(html); }, [value, html]);
        return <textarea aria-label="富文本编辑器" onBlur={onBlur} value={value} disabled={disabled} onChange={(e) => onChange(e.target.value)} />;
    }) };
});
vi.mock('../local-conversation/ExecutionWorkspace', () => ({ ExecutionWorkspace: () => <div>本地 CLI 会话</div> }));
vi.mock('../local-conversation/api', async original => ({ ...await original<typeof import('../local-conversation/api')>(), allPages: vi.fn().mockResolvedValue([]), get: vi.fn().mockResolvedValue({ pending: { running: 0, queued: 0 } }) }));
vi.mock('@/utils/request', () => ({ request: { get: vi.fn(), post: vi.fn(), patch: vi.fn() } }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (select: (v: unknown) => unknown) => select({ user: { userId: 'user' } }) }));
vi.mock('@/api/requirementApi', () => ({ useRequirementQuery: () => ({}), useProjectsQuery: () => ({}), useAllUsersQuery: () => ({}), invalidateRequirementCollectionQueries: vi.fn(), useUploadRequirementArtifactMutation: () => ({ mutateAsync: vi.fn(), isPending: false }) }));
vi.mock('@/api/activityApi', () => ({ scheduleActivityTimelineRefresh: vi.fn() }));
const task = { id: 'task', requirementId: 'requirement', assigneeUserId: 'user' } as WorkItem;
let started: boolean, initialized: boolean, confirmed: boolean, draftVersion: number, title: string;
let businessValues: Record<string, unknown>;
function mount(item = task, onCompleted = vi.fn(), entry = '/') {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    return { ...render(<QueryClientProvider client={client}><ThemeProvider><MemoryRouter initialEntries={[entry]}><ManualWorkflow workItem={item} onCompleted={onCompleted} /></MemoryRouter></ThemeProvider></QueryClientProvider>), client };
}
beforeEach(() => {
    editorBehavior.normalize = false;
    started = false; initialized = false; confirmed = false; draftVersion = 1; title = '原始标题'; businessValues = { title };
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} }));
    vi.mocked(request.get).mockImplementation(async (url) => ({ data: url?.endsWith('/workflow') ? {
        workItemId: 'task', publication: { id: 'publication', version: 3, graph: { nodes: [{ id: 'a', name: '核对信息' }] } },
        instance: started ? { id: 'instance', currentStepId: confirmed ? null : 'step', status: confirmed ? 'COMPLETED' : 'ACTIVE', stateVersion: confirmed ? 2 : 1, steps: [{ id: 'step', nodeKey: 'a', stepOrder: 1, status: confirmed ? 'CONFIRMED' : 'READY', inputRevision: 1, stateVersion: initialized ? 2 : 1 }] } : null,
    } : { instanceVersion: 1, step: { id: 'step', nodeKey: 'a', status: confirmed ? 'CONFIRMED' : 'READY', inputRevision: 1, stateVersion: initialized ? 2 : 1 }, initialized,
        config: { name: '核对信息', outputSchema: { title: '信息表单' }, stepGate: { actionLabel: '确认并继续' } },
        resolvedFormSchema: initialized ? [{ fieldKey: 'title', label: '需求名称', formType: 'TEXT', required: true }] : [], outputs: initialized ? [{ draftVersion, draftValues: { title }, baseValues: { ...businessValues }, sourceRunId: 'checked-run' }] : [],
    } }));
    vi.mocked(request.post).mockImplementation(async (url) => { if (url?.endsWith('/instances')) started = true; else if (url?.endsWith('/init')) initialized = true; else if (url?.endsWith('/confirm')) confirmed = true; else if (url?.endsWith('/form/save')) { const detail = (await request.get(url.replace('/form/save', ''))).data as StepDetail; businessValues = { ...detail.outputs[0].draftValues }; return { data: { draftVersion: ++draftVersion, draftValues: { ...businessValues }, baseValues: { ...businessValues } } }; } return { data: {} }; });
    vi.mocked(request.patch).mockImplementation(async (_url, body) => { title = (body as { changes: { value: string }[] }).changes[0].value; draftVersion++; return { data: { draftVersion } }; });
});
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.unstubAllGlobals(); });
function mockDirectAdoption(adopt: (body: { fieldKeys: string[]; expectedSuggestionVersion: number; expectedInputRevision: number }) => Promise<unknown>) {
    const normal = vi.mocked(request.post).getMockImplementation()!;
    vi.mocked(request.post).mockImplementation(async (...args) => args[0]?.endsWith('/form/adopt') ? adopt(args[1] as Parameters<typeof adopt>[0]) : normal(...args));
}
async function editField(label = '需求名称') { fireEvent.click(await screen.findByRole('button', { name: `编辑${label}` })); return screen.findByLabelText(label); }
async function openForm() { mount(); return editField(); }
async function saveAndConfirm() {
    const footer = screen.getByRole('button', { name: '刷新' }).closest('footer')!;
    const save = within(footer).queryByRole('button', { name: '保存' });
    if (save) {
        fireEvent.click(save);
        await waitFor(() => expect(within(footer).queryByRole('button', { name: '保存' })).toBeNull());
    }
    expect(confirmed).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
}
test('loads pinned publication and manually confirms the form through APIs', async () => {
    const field = await openForm();
    fireEvent.change(field, { target: { value: '新的需求名称' } });
    await saveAndConfirm();
    await screen.findByText('已确认，以下为本步骤保存的表单。');
    expect(title).toBe('新的需求名称');
    const confirmation = vi.mocked(request.post).mock.calls.find(([url]) => url?.endsWith('/confirm'))?.[1];
    expect(confirmation).toMatchObject({ expectedInstanceVersion: 1, expectedStepVersion: 2, expectedInputRevision: 1, draftVersion: 3 });
    expect(screen.queryByRole('button', { name: '确认并继续' })).toBeNull();
});
test('uncertain confirmation retries the same payload without another draft save', async () => {
    await openForm();
    const normal = vi.mocked(request.post).getMockImplementation()!;
    let failed = false;
    vi.mocked(request.post).mockImplementation(async (...args) => { if (args[0]?.endsWith('/confirm') && !failed) { failed = true; throw new Error('网络中断'); } return normal(...args); });
    fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
    fireEvent.click(await screen.findByRole('button', { name: '重试确认' }));
    await waitFor(() => expect(confirmed).toBe(true));
    const calls = vi.mocked(request.post).mock.calls.filter(([url]) => url?.endsWith('/confirm'));
    expect(calls).toHaveLength(2); expect(calls[1][1]).toEqual(calls[0][1]); expect(request.patch).not.toHaveBeenCalled();
});
test('non-assignee cannot start execution', async () => {
    mount({ ...task, assigneeUserId: 'other' });
    await screen.findByText('仅当前任务经办人可以访问 Workflow 工作台');
    expect(request.post).not.toHaveBeenCalled();
});

test('footer switches from confirmation to save and back without advancing', async () => {
    const field = await openForm();
    const refresh = screen.getByRole('button', { name: '刷新' });
    const footer = refresh.closest('footer')!;
    expect(refresh.textContent).toBe('');
    expect(refresh.querySelector('svg')).toBeTruthy();
    expect(within(footer).getByRole('button', { name: '确认并继续' })).toBeTruthy();
    fireEvent.change(field, { target: { value: '直接保存' } });
    expect(within(footer).queryByRole('button', { name: '保存' })).toBeNull();
    fireEvent.blur(screen.getByLabelText('需求名称'));
    await screen.findByText('已保存到需求');
    expect(businessValues.title).toBe('直接保存');
    expect(confirmed).toBe(false);
    expect(within(footer).getByRole('button', { name: '确认并继续' })).toBeTruthy();
});

test.each(['保留草稿', '采用最新需求值'])('conflicts freeze edits until %s resolves the saved draft', async (choice) => {
    const field = await openForm() as HTMLInputElement;
    fireEvent.change(field, { target: { value: '我的草稿' } });
    const normal = vi.mocked(request.post).getMockImplementation()!;
    vi.mocked(request.post).mockImplementation(async (...args) => {
        if (!args[0]?.endsWith('/form/refresh')) return normal(...args);
        const body = args[1] as { resolutions: { value: string }[] };
        if (!body.resolutions.length) throw Object.assign(new Error('字段冲突'), { apiData: { data: { conflicts: [{ key: 'title', currentValue: '他人更新', draftValue: '我的草稿' }] } } });
        title = body.resolutions[0].value; draftVersion++;
        return { data: { draftVersion, draftValues: { title } } };
    });
    fireEvent.click(screen.getByRole('button', { name: '刷新' }));
    await screen.findByText('以下字段与最新需求值冲突，请先选择处理方式再继续编辑：');
    expect(field.disabled).toBe(true);
    expect((screen.getByRole('button', { name: '刷新' }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: choice }));
    await waitFor(() => expect(field.disabled).toBe(false));
    expect(field.value).toBe(choice === '保留草稿' ? '我的草稿' : '他人更新');
    fireEvent.change(field, { target: { value: '解决冲突后新修改' } });
    await saveAndConfirm();
    await waitFor(() => expect(confirmed).toBe(true));
    expect(title).toBe('解决冲突后新修改');
});

test.each(['cancelled', 'skipped'] as const)('%s task cannot edit even with an old ACTIVE instance response', async (status) => {
    started = true; initialized = true;
    mount({ ...task, status });
    const field = await screen.findByRole('button', { name: '查看需求名称' }) as HTMLButtonElement;
    expect(field.disabled).toBe(true);
    expect(field.textContent).toContain('原始标题');
    expect(screen.queryByRole('button', { name: '确认并继续' })).toBeNull();
    expect(request.patch).not.toHaveBeenCalled();
});


test('AI suggestion adoption writes real fields with one request and sends the suggestion version', async () => {
    started = true; initialized = true;
    let adopted = false;
    const normal = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        const response = await normal(...args) as { data: object };
        if (!args[0]?.endsWith('/workflow')) Object.assign(response.data as object, { aiAvailable: true, outputs: [{ fieldSources: adopted ? { title: { kind: 'AI', suggestionVersion: 8, value: 'AI 标题' } } : {}, draftVersion, draftValues: { title }, baseValues: { ...businessValues }, sourceRunId: "checked-run", suggestionVersion: 8, aiSuggestions: { title: { value: 'AI 标题', reason: '更准确' } } }] });
        return response;
    });
    mockDirectAdoption(async body => {
        expect(body).toEqual({ fieldKeys: ['title'], expectedSuggestionVersion: 8, expectedInputRevision: 1 });
        adopted = true; title = 'AI 标题'; businessValues.title = title;
        return { data: { draftVersion: ++draftVersion, draftValues: { title } } };
    });
    mount();
    const field = await editField() as HTMLInputElement;
    expect(field.value).toBe('原始标题');
    expect(screen.getByText('未采纳')).toBeTruthy();
    fireEvent.click(await screen.findByRole('button', { name: '采纳建议' }));
    await screen.findByText('已采纳');
    const suggestionToggle = screen.getByRole('button', { name: '需求名称已采纳建议' });
    expect(suggestionToggle.getAttribute('aria-expanded')).toBe('false');
    expect(screen.queryByText('更准确')).toBeNull();
    const writesAfterAdoption = vi.mocked(request.patch).mock.calls.length;
    fireEvent.click(suggestionToggle);
    expect(suggestionToggle.getAttribute('aria-expanded')).toBe('true');
    expect(screen.getByText('更准确')).toBeTruthy();
    fireEvent.click(suggestionToggle);
    expect(screen.queryByText('更准确')).toBeNull();
    expect(request.patch).toHaveBeenCalledTimes(writesAfterAdoption);
    expect(screen.queryByRole('button', { name: '采纳建议' })).toBeNull();
    expect(screen.queryByText('已采纳到草稿，确认后才写回需求')).toBeNull();
    expect(screen.getByText('已保存到需求').closest('footer')).toBeTruthy();
    expect(field.value).toBe('AI 标题');
    expect(confirmed).toBe(false);
    expect(request.patch).not.toHaveBeenCalled();
    expect(vi.mocked(request.post).mock.calls.some(([url]) => url?.endsWith('/form/save'))).toBe(false);
    expect(businessValues.title).toBe('AI 标题');
    expect(vi.mocked(request.post).mock.calls.some(([url]) => url?.endsWith('/confirm'))).toBe(false);
    fireEvent.change(field, { target: { value: '手动修改' } });
    expect(screen.getByText('未采纳')).toBeTruthy();
    expect(screen.getByText('更准确')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '需求名称已采纳建议' })).toBeNull();
});

test('late AI suggestions cannot be adopted after step confirmation', async () => {
    started = true; initialized = true; confirmed = true;
    const normal = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        const response = await normal(...args) as { data: object };
        if (!args[0]?.endsWith('/workflow')) Object.assign(response.data as object, { aiAvailable: true, outputs: [{ draftVersion, draftValues: { title }, baseValues: { ...businessValues }, sourceRunId: "checked-run", suggestionVersion: 9, aiSuggestions: { title: { value: '晚到建议' } } }] });
        return response;
    });
    mount();
    expect((await screen.findByRole('button', { name: '采纳建议' })).hasAttribute('disabled')).toBe(true);
    expect(screen.getByRole('button', { name: '查看需求名称' }).textContent).toContain('原始标题');
    expect(request.patch).not.toHaveBeenCalled();
});


test('suggestion refresh preserves unsaved manual input', async () => {
    started = true; initialized = true;
    let suggestionVersion = 1;
    const normal = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        const response = await normal(...args) as { data: object };
        if (!args[0]?.endsWith('/workflow')) Object.assign(response.data as object, { outputs: [{ draftVersion, draftValues: { title }, baseValues: { ...businessValues }, sourceRunId: "checked-run", suggestionVersion, aiSuggestions: { title: { value: `建议${suggestionVersion}` } } }] });
        return response;
    });
    const { client } = mount();
    const field = await editField() as HTMLInputElement;
    fireEvent.change(field, { target: { value: '尚未保存的输入' } });
    suggestionVersion++;
    await client.invalidateQueries({ queryKey: ['workflow-step'] });
    await screen.findByText('建议2');
    expect(field.value).toBe('尚未保存的输入');
    expect(request.patch).not.toHaveBeenCalled();
});

test('entry initializes the first form from business values without saving or confirming', async () => {
    const field = await openForm() as HTMLInputElement;
    expect(field.value).toBe('原始标题');
    expect(screen.queryByText('开始 Workflow')).toBeNull();
    expect(screen.queryByText('填写表单')).toBeNull();
    expect(request.patch).not.toHaveBeenCalled();
    expect(vi.mocked(request.post).mock.calls.map(([url]) => url)).toEqual(['/api/work-items/task/workflow/instances', '/api/workflow-instances/instance/steps/step/form/init']);
});

test('failed automatic initialization can be retried without a request loop', async () => {
    const normal = vi.mocked(request.post).getMockImplementation()!;
    vi.mocked(request.post).mockImplementationOnce(async () => { throw new Error('加载失败'); }).mockImplementation(normal);
    mount();
    await screen.findByText('加载失败');
    expect(request.post).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole('button', { name: '重新加载' }));
    expect((await screen.findByRole('button', { name: '编辑需求名称' })).textContent).toContain('原始标题');
});


test('configured AI fields hide suggestion placeholders before AI returns', async () => {
    const original = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        const result = await original(...args) as { data: StepDetail };
        if (!args[0]?.endsWith('/workflow')) result.data.step.inputSnapshot = { aiEnabled: { title: true } };
        return result;
    });
    await openForm();
    expect(screen.queryByLabelText('需求名称 AI 建议')).toBeNull();
    expect(screen.queryByText('AI 建议')).toBeNull();
    expect(screen.queryByText('暂无 AI 建议，处理后将在这里展示。')).toBeNull();
    expect(screen.queryByRole('button', { name: '采纳建议' })).toBeNull();
    expect(request.patch).not.toHaveBeenCalled();
});

test('description uses the shared rich editor and saves HTML only to the draft', async () => {
    started = initialized = true;
    const html = '<p><strong>背景</strong></p><p>原始描述</p>';
    const original = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        const result = await original(...args) as { data: StepDetail };
        if (!args[0]?.endsWith('/workflow')) {
            result.data.resolvedFormSchema = [{ fieldKey: 'description', label: '需求描述', formType: 'TEXTAREA', required: true }];
            result.data.outputs[0].draftValues = { description: html };
            result.data.outputs[0].aiSuggestions = { description: { value: '<p><strong>建议描述</strong></p>', reason: '补充背景' } };
        }
        return result;
    });
    mount();
    fireEvent.click(await screen.findByRole('button', { name: '编辑需求描述' }));
    const editor = await screen.findByLabelText('富文本编辑器') as HTMLTextAreaElement;
    await waitFor(() => expect(editor.value).toBe(html));
    expect(screen.getByText('建议描述').tagName).toBe('STRONG');
    fireEvent.change(editor, { target: { value: '<p>新的描述</p>' } });
    vi.mocked(request.post).mockImplementation(async () => ({ data: { draftVersion: 3, draftValues: { description: '<p>新的描述</p>' } } }));
    fireEvent.blur(screen.getByLabelText('富文本编辑器'));
    await waitFor(() => expect(screen.queryByLabelText('富文本编辑器')).toBeNull());
    fireEvent.click(screen.getByRole('button', { name: '刷新' }));
    await screen.findByText('已读取最新需求值，尚未写回');
    expect(vi.mocked(request.patch).mock.calls[0][1]).toMatchObject({ changes: [{ op: 'SET', key: 'description', value: '<p>新的描述</p>' }] });
    expect(confirmed).toBe(false);
});


test('confirmed form hides confirmation helper and schema description while preserving read-only values', async () => {
    started = initialized = confirmed = true;
    const original = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        const result = await original(...args) as { data: StepDetail };
        if (!args[0]?.endsWith('/workflow')) {
            result.data.aiAvailable = true;
            result.data.config.outputSchema.description = '信息审查说明';
        }
        return result;
    });
    mount();
    const field = await screen.findByRole('button', { name: '查看需求名称' }) as HTMLButtonElement;
    await waitFor(() => expect(field.textContent).toContain('原始标题'));
    expect(field.disabled).toBe(true);
    expect(screen.queryByText('信息审查说明')).toBeNull();
    expect(screen.queryByText(/已确认，晚到的 AI 建议/)).toBeNull();
    expect(screen.getByRole('heading', { name: '信息表单' })).toBeTruthy();
});


test('persisted adoption is restored and a newer suggestion is not marked adopted', async () => {
    started = initialized = true;
    title = 'AI 标题'; businessValues.title = title;
    let version = 8;
    const original = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        const result = await original(...args) as { data: StepDetail };
        if (!args[0]?.endsWith('/workflow')) Object.assign(result.data.outputs[0], {
            suggestionVersion: version, aiSuggestions: { title: { value: title } },
            fieldSources: { title: { kind: 'AI', suggestionVersion: 8, value: title } },
        });
        return result;
    });
    const { client } = mount();
    await screen.findByText('已采纳');
    version++;
    await client.invalidateQueries({ queryKey: ['workflow-step'] });
    await screen.findByText('未采纳');
    expect(screen.queryByText('已采纳')).toBeNull();
    expect(request.patch).not.toHaveBeenCalled();
});


test('human-check automatically initializes and confirms without a form draft or uploads', async () => {
    const original = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        const response = await original(...args) as { data: Record<string, unknown> };
        if (!args[0]?.endsWith('/workflow')) Object.assign(response.data, { isFinalStep: true, config: { type: 'human-check', name: '人工检查', checkInstruction: '审阅材料', outputType: 'TEXT' }, outputs: [], reviewDocuments: [], resolvedFormSchema: [] });
        return response;
    });
    mount();
    const button = await screen.findByRole('button', { name: '确认并完成任务' });
    expect(vi.mocked(request.post).mock.calls.some(([url]) => url?.endsWith('/documents/init'))).toBe(true);
    fireEvent.click(button);
    await waitFor(() => expect(vi.mocked(request.post).mock.calls.some(([url]) => url?.endsWith('/documents/confirm'))).toBe(true));
    expect(request.patch).not.toHaveBeenCalled();
    await waitFor(() => expect(screen.queryByRole('button', { name: '确认并完成任务' })).toBeNull());
});


test.each(['采纳建议', '一键采纳'])('multiline rich text preserves adoption via %s after save; real formatting edits invalidate it', async (action) => {
    started = initialized = true;
    editorBehavior.normalize = true;
    let description = '原始描述';
    let source = { kind: 'MANUAL', suggestionVersion: 0, value: '' };
    const suggestion = 'Workflow 三期需求：支持跳过功能。\n待确认：跳过的具体对象、适用条件及本期交付范围。';
    const original = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        const result = await original(...args) as { data: StepDetail };
        if (!args[0]?.endsWith('/workflow')) {
            result.data.resolvedFormSchema = [{ fieldKey: 'description', label: '需求描述', formType: 'TEXTAREA', required: true }];
            Object.assign(result.data.outputs[0], { draftVersion, draftValues: { description }, baseValues: { ...businessValues }, sourceRunId: "checked-run", suggestionVersion: 1,
                aiSuggestions: { description: { value: suggestion } }, fieldSources: { description: { ...source } } });
        }
        return result;
    });
    vi.mocked(request.patch).mockImplementation(async (_url, body) => {
        for (const change of (body as { changes: { op: string; value: string }[] }).changes) {
            if (change.op === 'ADOPT') { description = suggestion; source = { kind: 'AI', suggestionVersion: 1, value: suggestion }; }
            else { if (description !== change.value) source = { kind: 'MANUAL', suggestionVersion: 0, value: '' }; description = change.value; }
        }
        return { data: { draftVersion: ++draftVersion, draftValues: { description }, fieldSources: { description: source } } };
    });
    mockDirectAdoption(async () => {
        description = suggestion; source = { kind: 'AI', suggestionVersion: 1, value: suggestion };
        businessValues.description = description;
        return { data: { draftVersion: ++draftVersion, draftValues: { description } } };
    });
    const { unmount } = mount();
    fireEvent.click(await screen.findByRole('button', { name: action }));
    await screen.findByText('已采纳');
    fireEvent.click(await screen.findByRole('button', { name: '编辑需求描述' }));
    const editor = await screen.findByLabelText('富文本编辑器');
    fireEvent.change(editor, { target: { value: `<p><strong>${suggestion.replace(/\n/g, '<br>')}</strong></p>` } });
    await screen.findByText('未采纳');
    fireEvent.change(editor, { target: { value: suggestion } });
    await screen.findByText('已采纳');
    expect(screen.queryByRole('button', { name: '采纳建议' })).toBeNull();
    fireEvent.blur(screen.getByLabelText('富文本编辑器'));
    await waitFor(() => expect(screen.queryByLabelText('富文本编辑器')).toBeNull());
    await saveAndConfirm();
    await screen.findByText('已确认，以下为本步骤保存的表单。');
    expect(source.kind).toBe('AI');
    expect(description).toBe(suggestion);
    expect(screen.getByText('已采纳')).toBeTruthy();
    unmount();
    mount();
    await screen.findByText('已采纳');
});

test('scenario multi-select uses labels, exclusive none, and retains adopted arrays after confirmation', async () => {
    let values = ['none'];
    let adopted = false;
    const normalGet = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        const response = await normalGet(...args) as { data: StepDetail };
        if (!args[0]?.endsWith('/workflow') && initialized) Object.assign(response.data, {
            resolvedFormSchema: [{ fieldKey: 'tsNotificationForms', label: 'TS 通知形式', formType: 'MULTI_SELECT', required: true, exclusiveOption: 'none', options: [{ value: 'none', displayName: '无需通知' }, { value: 'announcement', displayName: '公告' }, { value: 'group_message', displayName: '群消息' }] }],
            outputs: [{ draftVersion: confirmed ? draftVersion + 1 : draftVersion, draftValues: { tsNotificationForms: confirmed ? [...values].reverse() : [...values] }, baseValues: { ...businessValues }, sourceRunId: "checked-run", suggestionVersion: 2, aiSuggestions: { tsNotificationForms: { value: ['group_message', 'announcement'], reason: '通知客户' } }, fieldSources: adopted ? { tsNotificationForms: { kind: 'AI', suggestionVersion: 2, value: ['group_message', 'announcement'] } } : {} }],
        });
        return response;
    });
    vi.mocked(request.patch).mockImplementation(async (_url, body) => {
        for (const change of (body as { changes: { op: string; value?: string[] }[] }).changes) {
            if (change.op === 'ADOPT') { adopted = true; values = ['group_message', 'announcement']; }
            else { if (JSON.stringify(values) !== JSON.stringify(change.value)) adopted = false; values = change.value!; }
        }
        return { data: { draftVersion: ++draftVersion, draftValues: { tsNotificationForms: [...values] } } };
    });
    mockDirectAdoption(async () => {
        adopted = true; values = ['group_message', 'announcement']; businessValues.tsNotificationForms = [...values];
        return { data: { draftVersion: ++draftVersion, draftValues: { tsNotificationForms: [...values] } } };
    });
    mount();
    fireEvent.click(await screen.findByRole('button', { name: '编辑TS 通知形式' }));
    fireEvent.click(await screen.findByRole('option', { name: '群消息' }));
    expect(screen.getByRole('button', { name: '编辑TS 通知形式' }).textContent).toContain('群消息');
    expect(screen.getByRole('button', { name: '编辑TS 通知形式' }).textContent).not.toContain('无需通知');
    fireEvent.click(screen.getByRole('button', { name: '采纳建议' }));
    await screen.findByText('已采纳');
    expect(vi.mocked(request.post).mock.calls.some(([url]) => url?.endsWith('/form/adopt'))).toBe(true);
    expect(values).toEqual(['group_message', 'announcement']);
    expect(confirmed).toBe(false);
    await saveAndConfirm();
    await waitFor(() => expect(confirmed).toBe(true));
    expect(await screen.findByText('已采纳')).toBeTruthy();
    expect(screen.queryByText('未采纳')).toBeNull();
});

test('first load retains the three panel scaffold without showing a false empty state', async () => {
    vi.mocked(request.get).mockImplementation(() => new Promise(() => {}));
    mount();
    expect(screen.getByRole('status', { name: '正在加载流程步骤' })).toBeTruthy();
    expect(screen.getByRole('region', { name: 'Workflow 节点内容' })).toBeTruthy();
    expect(screen.queryByText('暂无关联 Workflow')).toBeNull();
    expect(request.post).not.toHaveBeenCalled();
});

test('read-only uninitialized form waits for the assignee instead of loading forever', async () => {
    started = true;
    mount({ ...task, status: 'completed' });
    await screen.findByText('尚未准备表单，等待经办人处理');
    expect(screen.queryByRole('status', { name: '正在准备表单' })).toBeNull();
    expect(request.post).not.toHaveBeenCalled();
});

test('initialization uses form skeleton and failures have retry rather than indefinite loading', async () => {
    started = true;
    let reject!: (reason: Error) => void;
    vi.mocked(request.post).mockImplementation(() => new Promise((_resolve, fail) => { reject = fail; }));
    mount();
    await screen.findByRole('status', { name: '正在准备表单' });
    reject(new Error('初始化失败'));
    await screen.findByRole('button', { name: '重新加载表单' });
    expect(screen.queryByRole('status', { name: '正在准备表单' })).toBeNull();
});

test('initialized schema with no fields explains missing configuration', async () => {
    started = true; initialized = true;
    const normal = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        const result = await normal(...args);
        if (!args[0]?.endsWith('/workflow')) (result as { data: StepDetail }).data.resolvedFormSchema = [];
        return result;
    });
    mount();
    await screen.findByText('未配置表单字段');
});

test('background step refresh failure keeps unsaved form and supports retry', async () => {
    const { client } = mount();
    const field = await editField() as HTMLInputElement;
    fireEvent.change(field, { target: { value: '保留我的编辑' } });
    const normal = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockRejectedValue(new Error('连接中断'));
    await client.invalidateQueries({ queryKey: ['workflow-step', 'instance', 'step'] });
    await screen.findByText(/刷新失败，已保留当前内容/);
    expect(screen.getByLabelText('需求名称')).toBe(field);
    expect(field.value).toBe('保留我的编辑');
    expect(screen.queryByRole('status', { name: '正在准备表单' })).toBeNull();
    vi.mocked(request.get).mockImplementation(normal);
    fireEvent.click(screen.getByRole('button', { name: '重试刷新' }));
    await waitFor(() => expect(screen.queryByText(/刷新失败，已保留当前内容/)).toBeNull());
    expect(field.value).toBe('保留我的编辑');
});


test('form defaults to property values; cancel restores the value without saving', async () => {
    mount();
    const trigger = await screen.findByRole('button', { name: '编辑需求名称' });
    expect(trigger.textContent).toContain('原始标题');
    expect(screen.queryByRole('textbox', { name: '需求名称' })).toBeNull();
    fireEvent.click(trigger);
    fireEvent.change(screen.getByLabelText('需求名称'), { target: { value: '未保存' } });
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(screen.getByRole('button', { name: '编辑需求名称' }).textContent).toContain('原始标题');
    expect(request.patch).not.toHaveBeenCalled();
});

test('field edits persist on Enter without a footer save', async () => {
    const field = await openForm();
    fireEvent.change(field, { target: { value: '新的名称' } });
    fireEvent.keyDown(field, { key: 'Enter' });
    await screen.findByRole('button', { name: '编辑需求名称' });
    expect(request.patch).toHaveBeenCalled();
    expect(businessValues.title).toBe('新的名称');
    await saveAndConfirm();
    await waitFor(() => expect(confirmed).toBe(true));
    expect(businessValues.title).toBe('新的名称');
});

test('Escape cancels field editing without reaching the surrounding drawer', async () => {
    const field = await openForm();
    fireEvent.change(field, { target: { value: '未保存' } });
    const escape = vi.fn();
    document.addEventListener('keydown', escape);
    fireEvent.keyDown(field, { key: 'Escape' });
    document.removeEventListener('keydown', escape);
    expect(escape).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: '编辑需求名称' }).textContent).toContain('原始标题');
    expect(request.patch).not.toHaveBeenCalled();
});

test.each([
    { name: 'first requirement form', existingInstance: false, outputSchema: { mode: 'ENTITY_FIELDS', targetType: 'REQUIREMENT', title: '信息表单', fields: [{ key: 'title' }] } },
    { name: 'collaboration form', existingInstance: true, outputSchema: { mode: 'SCENARIO_FIELDS', profile: 'ABEE_COLLABORATION', title: '角色协同' } },
])('$name accepts a null schema and finishes initialization', async ({ existingInstance, outputSchema }) => {
    started = existingInstance;
    const normalGet = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        const response = await normalGet(...args) as { data: Record<string, unknown> };
        if (!args[0]?.endsWith('/workflow') && !initialized) {
            Object.assign(response.data, { resolvedFormSchema: null, config: { name: outputSchema.title, outputSchema, stepGate: {} } });
        }
        return response;
    });
    const normalPost = vi.mocked(request.post).getMockImplementation()!;
    let finishInit!: () => void;
    const initReady = new Promise<void>((resolve) => { finishInit = resolve; });
    vi.mocked(request.post).mockImplementation(async (...args) => {
        if (args[0]?.endsWith('/init')) await initReady;
        return normalPost(...args);
    });
    mount();
    await screen.findByRole('status', { name: '正在准备表单' });
    finishInit();
    await screen.findByRole('button', { name: '编辑需求名称' });
    expect(initialized).toBe(true);
});


test.each(['FORM_CHECK_REQUIRED', 'FORM_BASE_CONFLICT'])('refresh after AI check only clears the resolved check error: %s', async (code) => {
    started = true; initialized = true;
    let checked = false;
    const normalGet = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        const response = await normalGet(...args) as { data: StepDetail };
        if (!args[0]?.endsWith('/workflow')) {
            const detail = (response as { data: StepDetail }).data;
            detail.outputs[0].sourceRunId = checked ? 'completed-check' : undefined;
        }
        return response;
    });
    vi.mocked(request.post).mockRejectedValue(Object.assign(new Error('待处理操作错误'), { status: 422, executionCode: code }));
    const { client } = mount();
    fireEvent.click(await screen.findByRole('button', { name: '确认并继续' }));
    await screen.findByText('待处理操作错误');
    checked = true;
    await client.invalidateQueries({ queryKey: ['workflow-step', 'instance', 'step'] });
    await waitFor(() => expect(screen.queryByText('请先在对话中执行一次表单检查，再确认节点。')).toBeNull());
    expect(screen.queryByText('已完成 AI 检查，建议由你判断是否采纳。')).toBeNull();
    await waitFor(() => expect(Boolean(screen.queryByText('待处理操作错误'))).toBe(code !== 'FORM_CHECK_REQUIRED'));
    expect(confirmed).toBe(false);
    client.clear();
});

test('field save failure keeps the edited value available for retry without confirming', async () => {
    await openForm();
    fireEvent.change(screen.getByLabelText('需求名称'), { target: { value: '待保存修改' } });
    const normal = vi.mocked(request.post).getMockImplementation()!;
    let fail = true;
    vi.mocked(request.post).mockImplementation(async (...args) => {
        if (args[0]?.endsWith('/form/save') && fail) { fail = false; throw new Error('保存暂时失败'); }
        return normal(...args);
    });
    fireEvent.blur(screen.getByLabelText('需求名称'));
    await screen.findByText('保存失败，修改已保留，请重试');
    expect(confirmed).toBe(false);
    expect(businessValues.title).toBe('原始标题');
    expect(screen.getByRole('button', { name: '编辑需求名称' }).textContent).toContain('待保存修改');
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    await screen.findByText('已保存到需求');
    expect(businessValues.title).toBe('待保存修改');
    expect(confirmed).toBe(false);
});

test.each([false, true])('bulk adoption uses one version-checked request, keeps unrelated drafts and supports retry (fail first: %s)', async (failFirst) => {
    started = initialized = true;
    let values: Record<string, string> = { title: '原始标题', description: '旧描述', priority: 'P2', note: '我的补充' };
    const suggestions: Record<string, { value: string }> = { title: { value: '建议标题' }, description: { value: '<p>建议描述</p>' }, priority: { value: 'P2' }, hidden: { value: '不属于本表单' } };
    const sources: Record<string, { kind: string; value: string; suggestionVersion: number }> = { priority: { kind: 'AI', value: 'P2', suggestionVersion: 3 } };
    businessValues = { ...values };
    const original = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        const result = await original(...args) as { data: StepDetail };
        if (!args[0]?.endsWith('/workflow')) {
            result.data.resolvedFormSchema = [
                { fieldKey: 'title', label: '需求名称', formType: 'TEXT', required: true },
                { fieldKey: 'description', label: '需求描述', formType: 'RICH_TEXT', required: true },
                { fieldKey: 'priority', label: '优先级', formType: 'TEXT', required: false },
                { fieldKey: 'note', label: '备注', formType: 'TEXT', required: false },
            ];
            Object.assign(result.data.outputs[0], { draftVersion, draftValues: { ...values }, aiSuggestions: suggestions, suggestionVersion: 3, fieldSources: { ...sources } });
        }
        return result;
    });
    let fail = failFirst;
    mockDirectAdoption(async body => {
        expect(body.fieldKeys).toEqual(['title', 'description']);
        expect(body.expectedSuggestionVersion).toBe(3);
        if (fail) { fail = false; throw new Error('采纳失败，请重试'); }
        body.fieldKeys.forEach(key => {
            values[key] = suggestions[key].value;
            businessValues[key] = values[key];
            sources[key] = { kind: 'AI', value: values[key], suggestionVersion: 3 };
        });
        return { data: { draftVersion: ++draftVersion, draftValues: { ...values } } };
    });
    mount();
    const adopt = await screen.findByRole('button', { name: '一键采纳' });
    expect(adopt.closest('header')?.querySelector('h2')).toBeTruthy();
    await waitFor(() => expect(adopt.hasAttribute('disabled')).toBe(false));
    fireEvent.click(adopt);
    if (failFirst) {
        await screen.findByRole('alert');
        expect(screen.getAllByText('未采纳')).toHaveLength(2);
        expect(values.title).toBe('原始标题');
        fireEvent.click(adopt);
    }
    await waitFor(() => expect(screen.getAllByText('已采纳')).toHaveLength(3));
    expect(screen.queryByRole('button', { name: '一键采纳' })).toBeNull();
    expect(screen.queryByRole('button', { name: '采纳建议' })).toBeNull();
    expect(values).toEqual({ title: '建议标题', description: '<p>建议描述</p>', priority: 'P2', note: '我的补充' });
    expect(businessValues.title).toBe('建议标题');
    expect(confirmed).toBe(false);
    expect(vi.mocked(request.post).mock.calls.some(([url]) => url?.endsWith('/form/save'))).toBe(false);
    expect(vi.mocked(request.post).mock.calls.some(([url]) => url?.endsWith('/confirm'))).toBe(false);
});

test('reprocess is in the node menu and still requires explicit confirmation', async () => {
    started = initialized = confirmed = true;
    mount();
    const more = await screen.findByRole('button', { name: '核对信息的更多操作' });
    expect(more.closest('aside')?.getAttribute('aria-label')).toBe('Workflow 步骤面板');
    expect(screen.queryByLabelText('节点对话操作')).toBeNull();
    fireEvent.click(more);
    const button = await screen.findByRole('button', { name: '重新处理此节点' });
    fireEvent.click(button);
    const dialog = await screen.findByRole('dialog', { name: '重新处理节点' });
    expect(request.post).not.toHaveBeenCalled();
    fireEvent.click(within(dialog).getByRole('button', { name: '取消' }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '重新处理节点' })).toBeNull());
    expect(request.post).not.toHaveBeenCalled();
});

test('reprocess remains unavailable to a non-assignee', async () => {
    started = initialized = confirmed = true;
    mount({ ...task, assigneeUserId: 'other' });
    await screen.findByText('仅当前任务经办人可以访问 Workflow 工作台');
    expect(screen.queryByRole('button', { name: '重新处理此节点' })).toBeNull();
});

test('reprocess confirmation uses the requirement modal layer and only submits after confirmation', async () => {
    started = true; initialized = true; confirmed = true;
    mount();
    fireEvent.click(await screen.findByRole('button', { name: '核对信息的更多操作' }));
    fireEvent.click(await screen.findByRole('button', { name: '重新处理此节点' }));
    const dialog = await screen.findByRole('dialog', { name: '重新处理节点' });
    expect(dialog.closest('.mantine-Modal-root')?.getAttribute('style')).toContain('--gui-modal-zIndex: 1100');
    expect(request.post).not.toHaveBeenCalled();
    fireEvent.click(within(dialog).getByRole('button', { name: '取消' }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '重新处理节点' })).toBeNull());
    expect(request.post).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '核对信息的更多操作' }));
    fireEvent.click(screen.getByRole('button', { name: '重新处理此节点' }));
    fireEvent.click(within(await screen.findByRole('dialog', { name: '重新处理节点' })).getByRole('button', { name: '确认重新处理' }));
    await waitFor(() => expect(request.post).toHaveBeenCalledWith('/api/workflow-instances/instance/steps/step/reprocess', { expectedInstanceVersion: 1, expectedStepVersion: 2 }));
});

test('reprocessing another node targets that node without switching the current conversation', async () => {
    started = initialized = confirmed = true;
    const original = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (url, ...args) => {
        const response = await original(url, ...args);
        if (url?.endsWith('/workflow')) {
            const { data } = response as { data: TaskWorkflow };
            return { data: { ...data, publication: { ...data.publication!, graph: { nodes: [{ id: 'a', name: '核对信息' }, { id: 'b', name: '生成方案' }] } }, instance: { ...data.instance!, currentStepId: 'next', status: 'ACTIVE', steps: [...data.instance!.steps, { id: 'next', nodeKey: 'b', status: 'READY', inputRevision: 1, stateVersion: 1 }] } } };
        }
        if (url?.endsWith('/steps/next')) {
            const { data } = response as { data: StepDetail };
            return { data: { ...data, step: { ...data.step, id: 'next', nodeKey: 'b', status: 'READY' }, config: { ...data.config, name: '生成方案' } } };
        }
        return response;
    });
    mount();
    fireEvent.click(await screen.findByRole('button', { name: '核对信息的更多操作' }));
    fireEvent.click(screen.getByRole('button', { name: '重新处理此节点' }));
    expect(screen.getByRole('button', { name: /待确认.*生成方案/ }).getAttribute('aria-current')).toBe('step');
    fireEvent.click(within(await screen.findByRole('dialog', { name: '重新处理节点' })).getByRole('button', { name: '确认重新处理' }));
    await waitFor(() => expect(request.post).toHaveBeenCalledWith('/api/workflow-instances/instance/steps/step/reprocess', { expectedInstanceVersion: 1, expectedStepVersion: 2 }));
    expect(vi.mocked(request.post).mock.calls.some(([url]) => url?.includes('/steps/next/reprocess'))).toBe(false);
});


test('form confirms saved required values without any AI run or suggestions', async () => {
    const get = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        const result = await get(...args);
        if (!args[0]?.endsWith('/workflow')) {
            const form = (result as { data: StepDetail }).data;
            form.aiAvailable = true;
            for (const output of form.outputs) { output.sourceRunId = undefined; output.aiSuggestions = {}; }
        }
        return result;
    });
    mount();
    fireEvent.click(await screen.findByRole('button', { name: '确认并继续' }));
    await waitFor(() => expect(confirmed).toBe(true));
    expect(vi.mocked(request.post).mock.calls.some(([url]) => url?.endsWith('/confirm'))).toBe(true);
    expect(vi.mocked(request.post).mock.calls.every(([url]) => /\/(instances|init|confirm)$/.test(url || ''))).toBe(true);
});

test('required values show field errors before save and clear after correcting the field', async () => {
    started = initialized = true;
    const original = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        const result = await original(...args) as { data: StepDetail };
        if (!args[0]?.endsWith('/workflow')) {
            result.data.resolvedFormSchema!.push({ fieldKey: 'info_review_complexity', label: '复杂度', formType: 'SINGLE_SELECT', required: true, options: [{ value: 'S', displayName: '简单' }] });
        }
        return result;
    });
    mount();
    fireEvent.change(await editField(), { target: { value: '修改标题' } });
    fireEvent.blur(screen.getByLabelText('需求名称'));
    await screen.findByText('已保存到需求');
    expect(businessValues.title).toBe('修改标题');
    fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
    const error = await screen.findByText('请选择复杂度');
    expect(error.closest('[aria-label="复杂度属性"]')?.getAttribute('aria-invalid')).toBe('true');
    expect(request.patch).toHaveBeenCalled();
    expect(confirmed).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: '编辑复杂度' }));
    fireEvent.click(await screen.findByRole('option', { name: '简单' }));
    await waitFor(() => expect(screen.queryByText('请选择复杂度')).toBeNull());
});

test('server FORM_INVALID is mapped to the field and requests suppress global toast', async () => {
    started = initialized = true;
    vi.mocked(request.post).mockRejectedValue(Object.assign(new Error('请检查需求名称的格式或必填值'), { executionCode: 'FORM_INVALID', httpStatus: 422 }));
    mount();
    fireEvent.change(await editField(), { target: { value: '服务器判定无效' } });
    fireEvent.blur(screen.getByLabelText('需求名称'));
    const error = await screen.findByText('请检查需求名称的格式或必填值');
    expect(error.closest('[aria-label="需求名称属性"]')).toBeTruthy();
    expect(request.post).toHaveBeenCalledWith(expect.stringContaining('/form/save'), expect.anything(), { skipErrorToast: true });
    expect(confirmed).toBe(false);
});

test('confirmation waits for a pending autosave before advancing', async () => {
    const field = await openForm();
    const original = vi.mocked(request.post).getMockImplementation()!;
    let release!: () => void;
    const gate = new Promise<void>(resolve => { release = resolve; });
    let saving = false;
    vi.mocked(request.post).mockImplementation(async (...args) => {
        if (args[0]?.endsWith('/form/save')) { saving = true; await gate; }
        return original(...args);
    });
    fireEvent.change(field, { target: { value: '等待保存' } });
    fireEvent.blur(field);
    await waitFor(() => expect(saving).toBe(true));
    fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
    expect(confirmed).toBe(false);
    release();
    await waitFor(() => expect(confirmed).toBe(true));
    expect(businessValues.title).toBe('等待保存');
});
test('a failed adopted write does not mark the suggestion saved or advance', async () => {
    started = initialized = true;
    let adopted = false;
    const normal = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        const result = await normal(...args) as { data: StepDetail };
        if (!args[0]?.endsWith('/workflow')) Object.assign(result.data.outputs[0], {
            suggestionVersion: 1, aiSuggestions: { title: { value: '建议标题' } },
            fieldSources: adopted ? { title: { kind: 'AI', suggestionVersion: 1, value: '建议标题' } } : {},
        });
        return result;
    });
    vi.mocked(request.post).mockRejectedValue(new Error('写回失败'));
    mount(); fireEvent.click(await screen.findByRole('button', { name: '采纳建议' }));
    await screen.findByText('写回失败');
    expect(screen.queryByText('已采纳')).toBeNull();
    expect(screen.getByText('未采纳')).toBeTruthy();
    expect(businessValues.title).toBe('原始标题');
    expect(confirmed).toBe(false);
});

test('slow autosave only locks its own field; other edits queue without overwriting either value', async () => {
    let priority = 'P2';
    const normalGet = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        const result = await normalGet(...args) as { data: StepDetail };
        if (!args[0]?.endsWith('/workflow') && initialized) {
            result.data.resolvedFormSchema!.push({ fieldKey: 'priority', label: '优先级', formType: 'TEXT', required: true });
            result.data.outputs[0].draftValues.priority = priority;
        }
        return result;
    });
    vi.mocked(request.patch).mockImplementation(async (_url, body) => {
        const input = body as { expectedDraftVersion: number; changes: { key: string; value: string }[] };
        expect(input.expectedDraftVersion).toBe(draftVersion);
        for (const c of input.changes) { if (c.key === 'title') title = c.value; else if (c.key === 'priority') priority = c.value; }
        return { data: { draftVersion: ++draftVersion } };
    });
    const originalPost = vi.mocked(request.post).getMockImplementation()!;
    let release!: () => void;
    let saves = 0;
    const gate = new Promise<void>(resolve => { release = resolve; });
    vi.mocked(request.post).mockImplementation(async (...args) => {
        if (args[0]?.endsWith('/form/save') && ++saves === 1) await gate;
        return originalPost(...args);
    });
    const field = await openForm();
    fireEvent.change(field, { target: { value: '后台保存标题' } });
    fireEvent.blur(field);
    await screen.findByRole('status', { name: '需求名称保存中' });
    expect(screen.queryByRole('textbox', { name: '需求名称' })).toBeNull();
    const priorityField = await editField('优先级');
    fireEvent.change(priorityField, { target: { value: 'P1' } });
    fireEvent.blur(priorityField);
    await screen.findByRole('status', { name: '优先级保存中' });
    expect(saves).toBe(1);
    release();
    await waitFor(() => expect(businessValues).toMatchObject({ title: '后台保存标题', priority: 'P1' }));
    await waitFor(() => expect(screen.queryByRole('status', { name: '优先级保存中' })).toBeNull());
    expect(screen.getByRole('button', { name: '编辑需求名称' }).textContent).toContain('后台保存标题');
    expect(screen.getByRole('button', { name: '编辑优先级' }).textContent).toContain('P1');
    expect(confirmed).toBe(false);
});

test.each([false, true])('single adoption loads independently and does not block another suggestion (first fails=%s)', async (failFirst) => {
    const values: Record<string, string> = { title: '原始标题', priority: 'P2' };
    const suggestions: Record<string, { value: string }> = { title: { value: '建议标题' }, priority: { value: 'P1' } };
    const sources: Record<string, { kind: string; suggestionVersion: number; value: string }> = {};
    const normalGet = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        const result = await normalGet(...args) as { data: StepDetail };
        if (!args[0]?.endsWith('/workflow') && initialized) {
            result.data.resolvedFormSchema!.push({ fieldKey: 'priority', label: '优先级', formType: 'TEXT', required: true });
            Object.assign(result.data.outputs[0], { draftValues: { ...values }, aiSuggestions: suggestions, suggestionVersion: 1, fieldSources: { ...sources } });
        }
        return result;
    });
    let release!: () => void;
    const gate = new Promise<void>(resolve => { release = resolve; });
    let first = true;
    mockDirectAdoption(async body => {
        expect(body.expectedSuggestionVersion).toBe(1);
        if (first) {
            first = false; await gate;
            if (failFirst) throw new Error('单项采纳失败');
        }
        for (const key of body.fieldKeys) {
            values[key] = suggestions[key].value;
            businessValues[key] = values[key];
            sources[key] = { kind: 'AI', suggestionVersion: 1, value: values[key] };
        }
        return { data: { draftVersion: ++draftVersion, draftValues: { ...values } } };
    });
    mount();
    const titleSuggestion = await screen.findByLabelText('需求名称 AI 建议');
    fireEvent.click(within(titleSuggestion).getByRole('button', { name: '采纳建议' }));
    await screen.findByRole('status', { name: '需求名称采纳中' });
    const prioritySuggestion = screen.getByLabelText('优先级 AI 建议');
    const next = within(prioritySuggestion).getByRole('button', { name: '采纳建议' });
    expect(next.hasAttribute('disabled')).toBe(false);
    fireEvent.click(next);
    await screen.findByRole('status', { name: '优先级采纳中' });
    release();
    await waitFor(() => expect(businessValues.priority).toBe('P1'));
    await waitFor(() => expect(screen.queryByRole('status', { name: '优先级采纳中' })).toBeNull());
    expect(screen.getByRole('button', { name: '编辑优先级' }).textContent).toContain('P1');
    if (failFirst) {
        expect(screen.getByText('单项采纳失败')).toBeTruthy();
        fireEvent.click(within(titleSuggestion).getByRole('button', { name: '采纳建议' }));
    }
    await waitFor(() => expect(businessValues.title).toBe('建议标题'));
    await waitFor(() => expect(screen.getAllByText('已采纳')).toHaveLength(2));
    expect(confirmed).toBe(false);
});

test('successful last confirmation returns to the requirement through the parent callback', async () => {
    const onCompleted = vi.fn(); mount(task, onCompleted);
    await screen.findByRole('button', { name: '确认并继续' });
    expect(onCompleted).not.toHaveBeenCalled();
    expect(showNotification).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '确认并继续' }));
    await waitFor(() => expect(onCompleted).toHaveBeenCalledOnce());
    expect(showNotification).toHaveBeenCalledExactlyOnceWith({ type: 'success', message: '任务已完成' });
    expect(vi.mocked(showNotification).mock.invocationCallOrder[0]).toBeLessThan(onCompleted.mock.invocationCallOrder[0]);
});

test('material selection refreshes cached downstream inputs on exclusion and restoration', async () => {
    started = true; initialized = true;
    let excluded = false;
    const normal = vi.mocked(request.get).getMockImplementation()!;
    const material = { outputRecordId: 'out', materialId: 'doc', contentVersion: 'v1', outputId: 'doc', sourceType: 'RUN_INLINE' as const, sourceRunId: 'run', type: 'TEXT', title: '引用资料', selected: true };
    vi.mocked(request.get).mockImplementation(async (...args) => {
        if (args[0]?.endsWith('/steps/next')) return { data: { upstreamDocuments: excluded ? [] : [material] } };
        if (args[0]?.endsWith('/steps/step')) return { data: {
            initialized: true, instanceVersion: 1, resolvedFormSchema: [],
            step: { id: 'step', nodeKey: 'a', stepOrder: 1, status: 'CONFIRMED', inputRevision: 1, stateVersion: 1 },
            config: { name: '检索上下文', outputSchema: { title: '' }, stepGate: {}, outputs: [{ id: 'doc', type: 'TEXT', name: '参考', usage: 'REFERENCE' }] },
            outputs: [{ id: 'out', outputId: 'doc', draftVersion: 1, materialVersion: 1, draftValues: {}, materials: [{ ...material, excludedFromNext: excluded }] }],
        } };
        return normal(...args);
    });
    vi.mocked(request.patch).mockImplementation(async (_url, body) => { excluded = !(body as { selected: boolean }).selected; return { data: {} }; });
    const { client } = mount();
    const key = ['workflow-step', 'instance', 'next'];
    await client.fetchQuery({ queryKey: key, queryFn: async () => (await request.get('/api/workflow-instances/instance/steps/next')).data, staleTime: Infinity });
    fireEvent.click(await screen.findByRole('button', { name: '不相关' }));
    await waitFor(() => expect(client.getQueryData(key)).toEqual({ upstreamDocuments: [] }));
    fireEvent.click(await screen.findByRole('button', { name: '相关' }));
    await waitFor(() => expect(client.getQueryData(key)).toEqual({ upstreamDocuments: [material] }));
});

test('a denied step refresh removes cached content and unmounts dependent polling', async () => {
    started = true; initialized = true;
    const view = mount(); await screen.findByRole('button', { name: '编辑需求名称' });
    const normal = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        if (args[0] === '/api/workflow-instances/instance/steps/step') throw Object.assign(new Error('仅当前任务经办人可以访问 Workflow 工作台'), { httpStatus: 403 });
        return normal(...args);
    });
    await view.client.refetchQueries({ queryKey: ['workflow-step', 'instance', 'step'] });
    await screen.findByText('仅当前任务经办人可以访问 Workflow 工作台');
    expect(screen.queryByRole('button', { name: '编辑需求名称' })).toBeNull();
    expect(screen.queryByText('本地 CLI 会话')).toBeNull();
    expect(view.client.getQueryCache().find({ queryKey: ['workflow-step', 'instance', 'step'] })?.getObserversCount()).toBe(0);
    expect(view.client.getQueryCache().findAll({ queryKey: ['workflow-conversations'] }).every(q => q.getObserversCount() === 0)).toBe(true);
    expect(request.get).toHaveBeenCalledWith('/api/workflow-instances/instance/steps/step', { skipErrorToast: true });
    view.unmount(); view.client.clear();
});

test('fresh server access enables workflow controls despite stale requirement assignee', async () => {
    const normal = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        const response = await normal(...args) as { data: TaskWorkflow };
        return args[0]?.endsWith('/workflow') ? { ...response, data: { ...response.data, access: { hasWorkflow: true, allowed: true, reason: '' } } } : response;
    });
    mount({ ...task, assigneeUserId: 'old-owner' });
    const field = await editField();
    expect((field as HTMLInputElement).disabled).toBe(false);
    expect(screen.queryByText('仅当前任务经办人可以访问 Workflow 工作台')).toBeNull();
    expect(request.post).toHaveBeenCalled();
});

function enableLiveFormSync() {
    started = true; initialized = true;
    let base = { title: '原始标题', description: '原始描述' };
    let draft = { ...base };
    businessValues = { ...base };
    const normalGet = vi.mocked(request.get).getMockImplementation()!;
    const normalPost = vi.mocked(request.post).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        const response = await normalGet(...args) as { data: StepDetail };
        if (args[0] !== '/api/workflow-instances/instance/steps/step') return response;
        return { data: { ...(response.data as StepDetail),
            currentFormValues: confirmed ? null : { ...businessValues },
            resolvedFormSchema: [{ fieldKey: 'title', label: '需求名称', formType: 'TEXT' }, { fieldKey: 'description', label: '需求描述', formType: 'RICH_TEXT' }],
            outputs: [{ draftVersion, draftValues: { ...draft }, baseValues: { ...base } }],
        } };
    });
    vi.mocked(request.post).mockImplementation(async (...args) => {
        if (args[0]?.endsWith('/form/refresh') && (args[1] as { automatic?: boolean }).automatic) {
            const protectedFields = (args[1] as { protectedFields: string[] }).protectedFields;
            for (const key of ['title', 'description'] as const) {
                if (!protectedFields.includes(key) && draft[key] === base[key]) draft[key] = base[key] = businessValues[key] as string;
            }
            return { data: { draftVersion: ++draftVersion, draftValues: { ...draft }, baseValues: { ...base } } };
        }
        return normalPost(...args);
    });
    return { setServerDraft: (value: string) => { draft.title = value; draftVersion++; } };
}

test('polling syncs external title and description without writing the requirement', async () => {
    enableLiveFormSync(); const { client } = mount();
    await screen.findByRole('button', { name: '编辑需求名称' });
    businessValues = { title: '外部标题', description: '外部描述' };
    await client.refetchQueries({ queryKey: ['workflow-step', 'instance', 'step'] });
    await waitFor(() => expect(screen.getByRole('button', { name: '编辑需求名称' }).textContent).toContain('外部标题'));
    expect(screen.getByRole('button', { name: '编辑需求描述' }).textContent).toContain('外部描述');
    expect(request.patch).not.toHaveBeenCalled();
    expect(vi.mocked(request.post).mock.calls.every(([url]) => url?.endsWith('/form/refresh'))).toBe(true);
});

test.each([false, true])('external changes preserve an active title editor (dirty=%s), while syncing description', async dirty => {
    enableLiveFormSync(); const { client } = mount();
    const input = await editField();
    if (dirty) fireEvent.change(input, { target: { value: '我的未保存标题' } });
    businessValues = { title: '外部标题', description: '外部描述' };
    await client.refetchQueries({ queryKey: ['workflow-step', 'instance', 'step'] });
    await waitFor(() => expect(screen.getByRole('button', { name: '编辑需求描述' }).textContent).toContain('外部描述'));
    expect((screen.getByLabelText('需求名称') as HTMLInputElement).value).toBe(dirty ? '我的未保存标题' : '原始标题');
    expect(screen.getByText(/正在编辑或未保存的内容已保留/)).toBeTruthy();
    fireEvent.keyDown(input, { key: 'Escape' });
    await waitFor(() => expect(screen.getByRole('button', { name: '编辑需求名称' }).textContent).toContain('外部标题'));
});

test('external changes preserve an unsaved server draft and a failed local save', async () => {
    const fixture = enableLiveFormSync(); fixture.setServerDraft('未保存草稿');
    const { client } = mount();
    await screen.findByRole('button', { name: '编辑需求名称' });
    businessValues = { title: '外部标题', description: '外部描述' };
    await client.refetchQueries({ queryKey: ['workflow-step', 'instance', 'step'] });
    await waitFor(() => expect(screen.getByRole('button', { name: '编辑需求描述' }).textContent).toContain('外部描述'));
    expect(screen.getByRole('button', { name: '编辑需求名称' }).textContent).toContain('未保存草稿');
    const input = await editField(); fireEvent.change(input, { target: { value: '失败后保留' } });
    vi.mocked(request.patch).mockRejectedValueOnce(new Error('保存失败'));
    fireEvent.keyDown(input, { key: 'Enter' });
    await screen.findByRole('button', { name: '重试' });
    businessValues.description = '再次外部描述';
    await client.refetchQueries({ queryKey: ['workflow-step', 'instance', 'step'] });
    await waitFor(() => expect(screen.getByRole('button', { name: '编辑需求描述' }).textContent).toContain('再次外部描述'));
    expect(screen.getByRole('button', { name: '编辑需求名称' }).textContent).toContain('失败后保留');
});

test('confirmed forms keep their snapshot after external changes', async () => {
    enableLiveFormSync(); confirmed = true; const { client } = mount();
    await screen.findByRole('button', { name: '查看需求名称' });
    businessValues.title = '外部标题';
    await client.refetchQueries({ queryKey: ['workflow-step', 'instance', 'step'] });
    expect(screen.getByRole('button', { name: '查看需求名称' }).textContent).toContain('原始标题');
    expect(request.post).not.toHaveBeenCalled();
});


test('a description editor keeps unsaved rich text while another field syncs', async () => {
    enableLiveFormSync(); const { client } = mount();
    fireEvent.click(await screen.findByRole('button', { name: '编辑需求描述' }));
    const editor = await screen.findByRole('textbox', { name: '富文本编辑器' });
    fireEvent.change(editor, { target: { value: '<p>我的描述</p>' } });
    businessValues = { title: '外部标题', description: '<p>外部描述</p>' };
    await client.refetchQueries({ queryKey: ['workflow-step', 'instance', 'step'] });
    await waitFor(() => expect(screen.getByRole('button', { name: '编辑需求名称' }).textContent).toContain('外部标题'));
    expect((editor as HTMLTextAreaElement).value).toBe('<p>我的描述</p>');
    fireEvent.click(within(screen.getByRole('dialog', { name: '编辑需求描述' })).getByRole('button', { name: '取消' }));
    await waitFor(() => expect(screen.getByRole('button', { name: '编辑需求描述' }).textContent).toContain('外部描述'));
});

test.each(['completed', 'cancelled', 'skipped'])('%s task can reprocess a node and use refreshed task status', async (status) => {
    started = initialized = confirmed = true;
    let reopened = false;
    const normalGet = vi.mocked(request.get).getMockImplementation()!;
    const normalPost = vi.mocked(request.post).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        const result = await normalGet(...args) as { data: Record<string, unknown> };
        if (args[0]?.endsWith('/workflow')) return { ...result, data: { ...result.data, taskStatus: reopened ? 'in_progress' : status } };
        return result;
    });
    vi.mocked(request.post).mockImplementation(async (...args) => {
        if (args[0]?.endsWith('/reprocess')) { reopened = true; confirmed = false; return { data: {} }; }
        return normalPost(...args);
    });
    mount({ ...task, status });
    fireEvent.click(await screen.findByRole('button', { name: '核对信息的更多操作' }));
    fireEvent.click(await screen.findByRole('button', { name: '重新处理此节点' }));
    fireEvent.click(await screen.findByRole('button', { name: '确认重新处理' }));
    await waitFor(() => expect(reopened).toBe(true));
    const edit = await screen.findByRole('button', { name: '编辑需求名称' });
    fireEvent.click(edit);
    expect(await screen.findByLabelText('需求名称')).toBeTruthy();
});

test('opens the linked workflow step without changing task state', async () => {
    started = true;
    const normal = vi.mocked(request.get).getMockImplementation()!;
    vi.mocked(request.get).mockImplementation(async (...args) => {
        const result = await normal(...args);
        if (args[0]?.endsWith('/workflow')) {
            const workflow = (result as { data: TaskWorkflow }).data;
            workflow.instance!.steps.push({ ...workflow.instance!.steps[0], id: 'linked-step', nodeKey: 'linked' });
            workflow.publication!.graph.nodes.push({ ...workflow.publication!.graph.nodes[0], id: 'linked', name: '竞品调研' });
        }
        return result;
    });
    mount(task, vi.fn(), '/?workflow_instance=instance&workflow_step=linked-step');
    await waitFor(() => expect(vi.mocked(request.get).mock.calls.some(([url]) => url?.includes('/steps/linked-step'))).toBe(true));
    expect(request.patch).not.toHaveBeenCalled();
});
