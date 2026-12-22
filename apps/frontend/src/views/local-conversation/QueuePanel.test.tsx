import { afterEach, expect, test, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { useState } from 'react';
import { QueuePanel } from './QueuePanel';
import { TaskMaterialPicker, type TaskMaterial } from './TaskMaterialPicker';
import { RequestContextChips, selectionPayload } from './RequestContextPicker';
const api = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: api }));
afterEach(() => { cleanup(); vi.useRealTimers(); vi.clearAllMocks(); });
function mount(child: React.ReactNode) { vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addEventListener() {}, removeEventListener() {} })); return render(<ThemeProvider>{child}</ThemeProvider>); }
const runs = [3, 2, 1].map((i) => ({ id: `r${i}`, status: 'queued', persisted_through_seq: 0, state_version: 7, user_message_id: `m${i}`, created_at: `2026-10-13T00:00:0${i}Z` }));
const messages = [1, 2, 3].map((i) => ({ id: `m${i}`, role: 'user', content: `消息${i}`, content_meta: { materials: [{ id: `d${i}`, name: `资料${i}` }] } }));
test('queue displays FIFO, expands and pauses/resumes without cancelling a run', async () => {
    const pause = vi.fn().mockResolvedValue(undefined), cancel = vi.fn().mockResolvedValue(undefined);
    const { rerender } = mount(<QueuePanel workItemID="task" runs={runs} messages={messages} paused={false} onPause={pause} onCancel={cancel} onSave={vi.fn()} />);
    expect(screen.getByText('消息1')).toBeTruthy(); expect(screen.queryByText('消息3')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '展开全部 3 条' })); expect(screen.getByText('消息3')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '暂停队列' })); await waitFor(() => expect(pause).toHaveBeenCalledWith(true)); expect(cancel).not.toHaveBeenCalled();
    rerender(<ThemeProvider><QueuePanel workItemID="task" runs={runs} messages={messages} paused onPause={pause} onCancel={cancel} onSave={vi.fn()} /></ThemeProvider>);
    fireEvent.click(screen.getByRole('button', { name: '继续队列' })); await waitFor(() => expect(pause).toHaveBeenCalledWith(false));
    await waitFor(() => expect(screen.getByRole('button', { name: '取消第 1 条排队消息' }).hasAttribute('disabled')).toBe(false));
    fireEvent.click(screen.getByRole('button', { name: '取消第 1 条排队消息' })); await waitFor(() => expect(cancel).toHaveBeenCalledWith('r1'));
});
test('edit preserves version and materials; racing start retains the edited text', async () => {
    const save = vi.fn().mockRejectedValue(new Error('消息已开始执行，编辑内容已保留'));
    mount(<QueuePanel workItemID="task" runs={runs} messages={messages} paused onPause={vi.fn()} onCancel={vi.fn()} onSave={save} />);
    fireEvent.click(screen.getByRole('button', { name: '编辑第 1 条排队消息' }));
    fireEvent.change(await screen.findByRole('textbox', { name: '待发送消息内容' }), { target: { value: '修改后' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await screen.findByRole('alert'); expect(save).toHaveBeenCalledWith('r1', 7, '修改后', { material_ids: ['d1'], images: undefined });
    expect((screen.getByRole('textbox', { name: '待发送消息内容' }) as HTMLTextAreaElement).value).toBe('修改后');
});
test('task material search, preview, multiselect, unsupported state and ID-only payload', async () => {
    api.get.mockImplementation(async (url: string) => ({ data: url.includes('?id=') ? { id: 'task:t', name: '任务说明', content: '<script>原始参考内容</script>' } : { items: [{ id: 'task:t', name: '任务说明' }, { id: 'doc', name: '方案文档' }, { id: 'zip', name: '压缩附件', unavailable: '暂不支持' }] } }));
    function Harness() { const [value, setValue] = useState<TaskMaterial[]>([]); return <><TaskMaterialPicker workItemID="t" open onClose={vi.fn()} value={value} onChange={setValue} disabled={false} /><output>{JSON.stringify(selectionPayload({ skills: [], materials: value }))}</output></>; }
    mount(<Harness />);
    expect((await screen.findByRole('checkbox', { name: '选择 压缩附件' })).hasAttribute('disabled')).toBe(true);
    fireEvent.click(screen.getByRole('checkbox', { name: '选择 任务说明' })); fireEvent.click(screen.getByRole('checkbox', { name: '选择 方案文档' }));
    expect(screen.getByRole('status').textContent).toBe('{"material_ids":["task:t","doc"]}');
    expect(screen.getByText('已选 2/8').closest('.cli-resource-footer')).toBeTruthy();
    expect(screen.queryByText(/发送时保存正文快照/)).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '预览 任务说明' })); await screen.findByText('<script>原始参考内容</script>'); expect(document.querySelector('script')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '关闭预览' }));
    fireEvent.change(screen.getByRole('textbox', { name: '搜索任务资料' }), { target: { value: '方案' } }); expect(screen.queryByRole('checkbox', { name: '选择 任务说明' })).toBeNull();
});
test('task material skeleton transitions to an error and then selectable content on retry', async () => {
    let finish!: (value: unknown) => void;
    let fail!: (error: Error) => void;
    api.get.mockImplementation(() => new Promise((resolve, reject) => { finish = resolve; fail = reject; }));
    mount(<TaskMaterialPicker workItemID="t" open onClose={vi.fn()} value={[]} onChange={vi.fn()} disabled={false} />);
    expect(screen.getByRole('status', { name: '正在加载任务资料' }).querySelector('button')).toBeNull();
    expect(screen.queryByText('暂无可用资料')).toBeNull();
    await act(async () => { fail(new Error('offline')); });
    expect(screen.queryByRole('status', { name: '正在加载任务资料' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    expect(screen.getByRole('status', { name: '正在加载任务资料' })).toBeTruthy();
    await act(async () => { finish({ data: { items: [{ id: 'task:t', name: '任务说明' }] } }); });
    expect(screen.getByRole('checkbox', { name: '选择 任务说明' })).toBeTruthy();
    expect(screen.queryByRole('status', { name: '正在加载任务资料' })).toBeNull();
});
test('selected resources collapse after three and allow removal', () => {
    const onChange = vi.fn(); const materials = [1, 2, 3, 4].map((n) => ({ id: String(n), name: `资料${n}` }));
    mount(<RequestContextChips value={{ skills: [], materials }} disabled={false} onChange={onChange} />);
    expect(screen.queryByText('资料4')).toBeNull(); fireEvent.click(screen.getByRole('button', { name: '+1' }));
    fireEvent.click(screen.getByRole('button', { name: '移除资料 资料4' })); expect(onChange).toHaveBeenCalledWith({ skills: [], materials: materials.slice(0, 3) });
});


const queueActions = { workItemID: 'task', messages, onPause: vi.fn(), onCancel: vi.fn(), onSave: vi.fn() };
test('ordinary dispatch never flashes the queue, including after its reveal timer would expire', () => {
    vi.useFakeTimers();
    const { rerender } = mount(<QueuePanel {...queueActions} runs={[]} paused={false} />);
    rerender(<ThemeProvider><QueuePanel {...queueActions} runs={[runs[2]]} paused={false} /></ThemeProvider>);
    expect(screen.queryByRole('region', { name: '待发送消息' })).toBeNull();
    act(() => vi.advanceTimersByTime(1000));
    rerender(<ThemeProvider><QueuePanel {...queueActions} runs={[{ ...runs[2], status: 'running' }]} paused={false} /></ThemeProvider>);
    act(() => vi.advanceTimersByTime(2000));
    expect(screen.queryByRole('region', { name: '待发送消息' })).toBeNull();
});
test('a slow standalone dispatch remains manageable and disappears when started', () => {
    vi.useFakeTimers();
    const { rerender } = mount(<QueuePanel {...queueActions} runs={[runs[2]]} paused={false} />);
    act(() => vi.advanceTimersByTime(1499));
    expect(screen.queryByRole('region', { name: '待发送消息' })).toBeNull();
    act(() => vi.advanceTimersByTime(1));
    expect(screen.getByText('等待执行 · 1')).toBeTruthy();
    expect(screen.queryByText('当前执行结束后依次执行')).toBeNull();
    expect(screen.getByRole('button', { name: '取消第 1 条排队消息' })).toBeTruthy();
    rerender(<ThemeProvider><QueuePanel {...queueActions} runs={[{ ...runs[2], status: 'running' }]} paused={false} /></ThemeProvider>);
    expect(screen.queryByRole('region', { name: '待发送消息' })).toBeNull();
});
test('real backlog appears immediately and stays visible while its next run starts', () => {
    const active = { id: 'active', status: 'running', persisted_through_seq: 0 };
    const { rerender } = mount(<QueuePanel {...queueActions} runs={[active, runs[2]]} paused={false} />);
    expect(screen.getByText('待发送 · 1')).toBeTruthy();
    rerender(<ThemeProvider><QueuePanel {...queueActions} runs={[{ ...active, status: 'completed' }, runs[2]]} paused={false} /></ThemeProvider>);
    expect(screen.getByRole('region', { name: '待发送消息' })).toBeTruthy();
});
test('paused empty queue stays hidden and a new run gets its own grace period', () => {
    vi.useFakeTimers();
    const { rerender } = mount(<QueuePanel {...queueActions} runs={[]} paused />);
    expect(screen.queryByRole('region', { name: '待发送消息' })).toBeNull();
    rerender(<ThemeProvider><QueuePanel {...queueActions} runs={[runs[2]]} paused={false} /></ThemeProvider>);
    act(() => vi.advanceTimersByTime(1500));
    expect(screen.getByRole('region', { name: '待发送消息' })).toBeTruthy();
    rerender(<ThemeProvider><QueuePanel {...queueActions} runs={[runs[1]]} paused={false} /></ThemeProvider>);
    expect(screen.queryByRole('region', { name: '待发送消息' })).toBeNull();
});


test.each(['failed', 'stopped', 'interrupted'])('%s does not show an empty paused queue, but real successors remain paused', (status) => {
    const ended = { id: 'ended', status, persisted_through_seq: 0 };
    const pause = vi.fn();
    const { rerender } = mount(<QueuePanel {...queueActions} onPause={pause} runs={[ended]} paused />);
    expect(screen.queryByRole('region', { name: '待发送消息' })).toBeNull();
    expect(pause).not.toHaveBeenCalled();
    rerender(<ThemeProvider><QueuePanel {...queueActions} onPause={pause} runs={[ended, runs[2]]} paused /></ThemeProvider>);
    expect(screen.getByText('队列已暂停 · 1')).toBeTruthy();
    expect(screen.getByRole('button', { name: '继续队列' })).toBeTruthy();
    expect(pause).not.toHaveBeenCalled();
    rerender(<ThemeProvider><QueuePanel {...queueActions} onPause={pause} runs={[ended, { ...runs[2], status: 'cancelled' }]} paused /></ThemeProvider>);
    expect(screen.queryByRole('region', { name: '待发送消息' })).toBeNull();
});

test('material detail preserves search and selection, and ignores a closed pending preview', async () => {
    let resolvePreview!: (value: unknown) => void;
    api.get.mockImplementation(async (url: string) => url.includes('?id=') ? new Promise((resolve) => { resolvePreview = resolve; }) : { data: { items: [{ id: 'document:a', name: '方案', source: '设计 / 任务二' }] } });
    const selected = [{ id: 'document:a', name: '方案' }];
    mount(<TaskMaterialPicker workItemID="t" open onClose={vi.fn()} value={selected} onChange={vi.fn()} disabled={false} />);
    await screen.findByRole('checkbox', { name: '选择 方案' });
    fireEvent.change(screen.getByRole('textbox', { name: '搜索任务资料' }), { target: { value: '任务二' } });
    const list = screen.getByRole('checkbox', { name: '选择 方案' }).closest('.cli-material-list')!;
    list.scrollTop = 60;
    fireEvent.click(screen.getByRole('button', { name: '预览 方案' }));
    expect(screen.queryByRole('textbox', { name: '搜索任务资料' })).toBeNull();
    expect(screen.getByRole('region', { name: '资料预览' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '关闭预览' }));
    await act(async () => resolvePreview({ data: { id: 'document:a', name: '方案', content: '迟到的正文' } }));
    expect(screen.queryByRole('region', { name: '资料预览' })).toBeNull();
    expect(screen.queryByText('迟到的正文')).toBeNull();
    expect((screen.getByRole('textbox', { name: '搜索任务资料' }) as HTMLInputElement).value).toBe('任务二');
    expect((screen.getByRole('checkbox', { name: '选择 方案' }) as HTMLInputElement).checked).toBe(true);
    expect(list.scrollTop).toBe(60);
});

test('editing a positioned Skill restores the token and persists its UTF-16 position', async () => {
    const save = vi.fn().mockResolvedValue(undefined);
    const row = { id:'m1', role:'user', content:'前 后', content_meta:{ skills:[{id:'s',name:'检索'}],selection:{skill_ids:['s'],skill_mentions:[{skill_id:'s',offset:2}]} } };
    mount(<QueuePanel workItemID="task" runs={[runs[2]]} messages={[row]} paused onPause={vi.fn()} onCancel={vi.fn()} onSave={save}/>);
    fireEvent.click(screen.getByRole('button', {name:'编辑第 1 条排队消息'}));
    const editor = await screen.findByRole('textbox',{name:'待发送消息内容'});
    expect(editor.textContent).toBe('前 检索后');
    await act(async () => {
        editor.firstChild!.textContent = '补充：前 ';
        fireEvent.input(editor, { inputType: 'insertText', data: '补充：' });
        await new Promise((resolve) => setTimeout(resolve, 0));
    });
    expect(editor.textContent).toBe('补充：前 检索后');
    fireEvent.click(screen.getByRole('button',{name:'保存'}));
    await waitFor(() => expect(save).toHaveBeenCalledWith('r1',7,'补充：前 后',expect.objectContaining({skill_mentions:[{skill_id:'s',offset:5}]})));
});

test('queue editing preserves per-request Workflow resource exclusions', async () => {
    const save = vi.fn().mockResolvedValue(undefined);
    const row = { id: 'm1', role: 'user', content: '执行', content_meta: { selection: { excluded_workflow_agent_ids: ['a'], excluded_workflow_skill_ids: ['s'] } } };
    mount(<QueuePanel workItemID="task" runs={[runs[2]]} messages={[row]} paused onPause={vi.fn()} onCancel={vi.fn()} onSave={save} />);
    fireEvent.click(screen.getByRole('button', { name: '编辑第 1 条排队消息' }));
    fireEvent.change(await screen.findByRole('textbox', { name: '待发送消息内容' }), { target: { value: '修改文字' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(save).toHaveBeenCalledWith('r1', 7, '修改文字', expect.objectContaining({ excluded_workflow_agent_ids: ['a'], excluded_workflow_skill_ids: ['s'] })));
});


test('workflow references share the three-chip limit and picker selection without replacing manual choices', async () => {
    const { withWorkflowMaterials, withoutWorkflowMaterials } = await import('./workflowRequestContext');
    const documents: import('../requirement-workflow/runtimeApi').DocumentMaterial[] = Array.from({ length: 5 }, (_, index) => ({ outputRecordId: 'out', materialId: `upstream-${index}`, contentVersion: 'run:r:out', sourceType: 'RUN_INLINE', sourceRunId: 'r', outputId: 'out', type: 'TEXT', title: `引用${index}`, selected: true }));
    const manual = { id: 'manual', name: '手动资料' };
    const choice = withWorkflowMaterials({ skills: [], materials: [manual, { id: 'upstream-0', name: '重复' }] }, documents);
    expect(choice.materials).toHaveLength(6);
    expect(withoutWorkflowMaterials(choice).materials).toEqual([manual]);
    api.get.mockResolvedValue({ data: { items: [...documents.map(document => ({ id: document.materialId, name: document.title })), manual] } });
    mount(<><RequestContextChips workItemID="task" value={choice} disabled={false} onChange={vi.fn()} /><TaskMaterialPicker workItemID="task" open inline onClose={vi.fn()} value={choice.materials!} disabled={false} onChange={vi.fn()} /></>);
    expect(screen.getAllByRole('button', { name: /^查看已选资源/ })).toHaveLength(3);
    fireEvent.click(screen.getByRole('button', { name: '+3' }));
    expect(screen.getAllByRole('button', { name: /^查看已选资源/ })).toHaveLength(6);
    const inherited = await screen.findByRole('button', { name: '选择 引用0' });
    expect(inherited.getAttribute('aria-pressed')).toBe('true');
    expect(inherited.hasAttribute('disabled')).toBe(true);
    expect(screen.queryByRole('button', { name: '移除资料 引用0' })).toBeNull();
    expect(screen.getByRole('button', { name: '选择 手动资料' }).getAttribute('aria-pressed')).toBe('true');
});


test('excluding and restoring upstream references updates both chips and picker checks', async () => {
    const { withWorkflowMaterials } = await import('./workflowRequestContext');
    const document: import('../requirement-workflow/runtimeApi').DocumentMaterial = { outputRecordId: 'out', materialId: 'upstream', contentVersion: 'v1', sourceType: 'RUN_INLINE', sourceRunId: 'run', outputId: 'out', type: 'TEXT', title: '引用文档', selected: true };
    api.get.mockResolvedValue({ data: { items: [{ id: 'upstream', name: '引用文档' }] } });
    const initial = withWorkflowMaterials({ skills: [], materials: [{ id: 'manual', name: '手动资料' }] }, [document]);
    function Harness() {
        const [excluded, setExcluded] = useState(false);
        const value = withWorkflowMaterials(initial, excluded ? [] : [document]);
        return <><button onClick={() => setExcluded(!excluded)}>{excluded ? '相关' : '不相关'}</button><RequestContextChips workItemID="task" value={value} disabled={false} onChange={vi.fn()} /><TaskMaterialPicker workItemID="task" open inline onClose={vi.fn()} value={value.materials!} disabled={false} onChange={vi.fn()} /></>;
    }
    mount(<Harness />);
    expect((await screen.findByRole('button', { name: '选择 引用文档' })).getAttribute('aria-pressed')).toBe('true');
    expect(screen.getByRole('button', { name: '查看已选资源 引用文档' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '不相关' }));
    expect(screen.queryByRole('button', { name: '查看已选资源 引用文档' })).toBeNull();
    expect(screen.getByRole('button', { name: '选择 引用文档' }).getAttribute('aria-pressed')).toBe('false');
    expect(screen.getByRole('button', { name: '查看已选资源 手动资料' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '相关' }));
    expect(screen.getAllByRole('button', { name: '查看已选资源 引用文档' })).toHaveLength(1);
    expect(screen.getByRole('button', { name: '选择 引用文档' }).getAttribute('aria-pressed')).toBe('true');
});


test('generated local outputs stay pinned while manually added files can be selected and removed without returning', async () => {
    const { withWorkflowMaterials, withoutWorkflowMaterials, automaticWorkflowDocuments } = await import('./workflowRequestContext');
    const generated: import('../requirement-workflow/runtimeApi').DocumentMaterial = { outputRecordId: 'out', materialId: 'generated', contentVersion: 'v1', sourceType: 'LOCAL_FILE', sourceRunId: 'run', outputId: 'doc', type: 'FILE', title: 'AI 生成的本地文件', selected: true };
    const manual = { ...generated, materialId: 'manual', title: '用户上传的文件', sourceType: 'BROWSER_FILE' as const };
    const uploaded = { ...manual, materialId: 'uploaded', sourceType: 'REQUIREMENT_ARTIFACT' as const };
    const legacy = { ...generated, materialId: 'legacy', browserFile: { id: 'file', name: 'local.md', size: 1, sha256: 'hash' } };
    const old = { ...generated, materialId: 'old', supersededBy: 'generated' };
    const documents = [generated, manual, uploaded, legacy, old];
    expect(automaticWorkflowDocuments(documents)).toEqual([generated]);
    api.get.mockResolvedValue({ data: { items: [{ id: 'manual', name: manual.title }] } });
    function Harness() {
        const [choice, setChoice] = useState<import('./RequestContextPicker').RequestContextChoice>({ skills: [], materials: [{ id: 'manual', name: manual.title }], permissionMode: 'ask' });
        const value = withWorkflowMaterials(choice, documents);
        const change = (next: typeof choice) => setChoice(withoutWorkflowMaterials(next));
        return <><RequestContextChips value={value} disabled={false} onChange={change} /><TaskMaterialPicker workItemID="task" open inline onClose={vi.fn()} value={value.materials!} disabled={false} onChange={materials => change({ ...value, materials })} /><output aria-label="selection">{JSON.stringify(selectionPayload(choice))}</output></>;
    }
    mount(<Harness />);
    expect(screen.queryByRole('button', { name: `移除资料 ${generated.title}` })).toBeNull();
    expect(screen.getByRole('button', { name: `查看已选资源 ${generated.title}` }).getAttribute('title')).toContain('自动引用且不可取消');
    expect((await screen.findByRole('button', { name: `选择 ${generated.title}` })).hasAttribute('disabled')).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: `移除资料 ${manual.title}` }));
    expect(screen.queryByRole('button', { name: `查看已选资源 ${manual.title}` })).toBeNull();
    expect(screen.getByLabelText('selection').textContent).toBe('{"permission_mode":"ask"}');
    expect(screen.getByRole('button', { name: `选择 ${manual.title}` }).getAttribute('aria-pressed')).toBe('false');
    fireEvent.click(screen.getByRole('button', { name: `选择 ${manual.title}` }));
    expect(screen.getByRole('button', { name: `移除资料 ${manual.title}` })).toBeTruthy();
    expect(screen.getByLabelText('selection').textContent).toContain('"material_ids":["manual"]');
    fireEvent.click(screen.getByRole('button', { name: `选择 ${manual.title}` }));
    expect(screen.queryByRole('button', { name: `查看已选资源 ${manual.title}` })).toBeNull();
    expect(screen.getByRole('button', { name: `查看已选资源 ${generated.title}` })).toBeTruthy();
});


test('workflow queued edits pin generated files and retain removable manual choices on failed save', async () => {
    const document: import('../requirement-workflow/runtimeApi').DocumentMaterial = { outputRecordId: 'out', materialId: 'generated', contentVersion: 'v1', sourceType: 'LOCAL_FILE', sourceRunId: 'run', outputId: 'doc', type: 'FILE', title: '生成文件', selected: true };
    const save = vi.fn().mockRejectedValueOnce(new Error('网络异常，请重试')).mockResolvedValue(undefined);
    const message = { ...messages[0], content_meta: { selection: { material_ids: ['manual'] }, materials: [{ id: 'generated', name: '生成文件' }, { id: 'manual', name: '本地资料' }, { id: 'deleted', name: '已删除的旧产物' }] } };
    mount(<QueuePanel workItemID="task" workflowStepID="step" workflowDocuments={[document]} runs={[runs[2]]} messages={[message]} paused onPause={vi.fn()} onCancel={vi.fn()} onSave={save} />);
    fireEvent.click(screen.getByRole('button', { name: '编辑第 1 条排队消息' }));
    await screen.findByRole('textbox', { name: '待发送消息内容' });
    expect(screen.queryByRole('button', { name: '移除资料 生成文件' })).toBeNull();
    expect(screen.queryByRole('button', { name: '查看已选资源 已删除的旧产物' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '移除资料 本地资料' }));
    fireEvent.change(screen.getByRole('textbox', { name: '待发送消息内容' }), { target: { value: '修改后' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await screen.findByRole('alert');
    expect(save.mock.calls[0][3].material_ids).toBeUndefined();
    expect((screen.getByRole('textbox', { name: '待发送消息内容' }) as HTMLTextAreaElement).value).toBe('修改后');
    expect(screen.queryByRole('button', { name: '移除资料 本地资料' })).toBeNull();
    expect(screen.getByRole('button', { name: /生成文件/ })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(screen.queryByRole('textbox', { name: '待发送消息内容' })).toBeNull());
    expect(save).toHaveBeenCalledTimes(2);
});
