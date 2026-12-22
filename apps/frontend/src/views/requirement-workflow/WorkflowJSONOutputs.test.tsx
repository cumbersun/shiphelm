import { beforeEach, afterEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { WorkflowJSONOutputs, hasVisibleJSONOutput } from './WorkflowJSONOutputs';
import type { JSONPresentation } from './jsonPresentation';
import type { DocumentMaterial, StepDetail } from './runtimeApi';
beforeEach(() => { vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} })); });
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });
const display: JSONPresentation = { mode: 'LIST', listField: 'entries', titleField: 'caption', linkField: 'destination', detailFields: [{ field: 'score', label: '评分' }, { field: 'enabled', label: '启用' }], notesField: 'notes', onlyLinked: true, showRaw: false, emptyText: '没有结果', filteredEmptyText: '没有可打开的结果' };
function mount(data?: Record<string, unknown>, config?: JSONPresentation, category = '', entryOptions?: { materials: DocumentMaterial[]; onToggleEntry: (material: DocumentMaterial) => Promise<void> }) {
    const detail: StepDetail = { instanceVersion: 1, initialized: true, step: { id: 's', nodeKey: 'n', stepOrder: 0, status: 'READY', inputRevision: 1, stateVersion: 1 }, config: { name: '上下文', outputSchema: { title: '' }, stepGate: {}, outputs: [{ id: 'result', name: '任意产物', type: 'JSON' }] }, resolvedFormSchema: [], outputs: [{ outputId: 'result', draftVersion: 1, draftValues: {}, structuredData: data ? { ...data, ...(config ? { display: config } : {}) } : undefined }] };
    detail.outputs[0].structuredMaterials = entryOptions?.materials;
    return render(<ThemeProvider><WorkflowJSONOutputs detail={detail} category={category} onToggleEntry={entryOptions?.onToggleEntry} /></ThemeProvider>);
}

test('each history row excludes and restores only its own material using original list indices', async () => {
    const onToggleEntry = vi.fn(async (_material: DocumentMaterial) => {});
    const first: DocumentMaterial = { outputRecordId: 'out', materialId: 'out:entry:run:1', contentVersion: 'run:run:result', entryIndex: 1, sourceType: 'RUN_INLINE', sourceRunId: 'run', outputId: 'result', type: 'TEXT', title: '需求甲', selected: true };
    const second: DocumentMaterial = { ...first, materialId: 'out:entry:run:2', entryIndex: 2, title: '需求乙', excludedFromNext: true };
    mount({ entries: [null, { caption: '需求甲', destination: 'https://example.com/a' }, { caption: '需求乙', destination: 'https://example.com/b' }] }, display, '', { materials: [first, second], onToggleEntry });
    const rowA = screen.getByRole('article', { name: '需求甲 · v1' });
    const rowB = screen.getByRole('article', { name: '需求乙 · v1' });
    expect(screen.getAllByRole('button', { name: '不相关' })).toHaveLength(1);
    fireEvent.click(rowA.querySelector('button')!);
    await vi.waitFor(() => expect(onToggleEntry).toHaveBeenCalledWith(first));
    await vi.waitFor(() => expect(screen.getByRole('button', { name: '相关' }).hasAttribute('disabled')).toBe(false));
    fireEvent.click(screen.getByRole('button', { name: '相关' }));
    expect(onToggleEntry).toHaveBeenLastCalledWith(second);
    expect(rowA.className).toBe(rowB.className);
    expect(rowB.getAttribute('data-excluded')).toBe('true');
    expect(screen.getAllByRole('link')).toHaveLength(2);
});
test('no config always renders generic JSON even with former business fields', () => {
    const view = mount({ requirements: [{ title: '历史需求', url: 'https://example.com' }], baseUrl: 'https://example.com', limitations: [] });
    expect(screen.queryByRole('link')).toBeNull();
    expect(view.container.querySelector('pre')?.textContent).toContain('"requirements"');
});
test('configured fields drive lists, details, notes, filtering and external navigation', () => {
    const view = mount({ entries: [{ caption: '有效项', destination: 'https://example.com/item', score: 0, enabled: false }, { caption: '隐藏项', score: 5 }], notes: ['读取范围有限'] }, display);
    const link = screen.getByRole('link', { name: '有效项' });
    expect(link.getAttribute('href')).toBe('https://example.com/item');
    expect(link.getAttribute('target')).toBe('_blank');
    expect(link.getAttribute('rel')).toBe('noopener noreferrer');
    expect(screen.getByText('评分：0')).toBeTruthy();
    expect(screen.getByText('启用：false')).toBeTruthy();
    expect(screen.getByText('读取范围有限')).toBeTruthy();
    expect(screen.queryByText('隐藏项')).toBeNull();
    expect(screen.getAllByRole('listitem')).toHaveLength(1);
    expect(view.container.querySelector('pre')).toBeNull();
    expect(screen.queryByText('查看完整 JSON')).toBeNull();
});
test.each(['javascript:alert(1)', 'data:text/html,hello', '/relative', 'https://user:password@example.com', ''])('invalid link %s is filtered', destination => {
    mount({ entries: [{ caption: '隐藏项', destination }] }, display);
    expect(screen.queryByRole('link')).toBeNull();
    expect(screen.queryByText('隐藏项')).toBeNull();
    expect(screen.getByText('没有可打开的结果')).toBeTruthy();
});
test('does not assemble URLs from any business fields', () => {
    mount({ baseUrl: 'https://example.com', entries: [{ caption: '无链接', requirementId: '358e9d98-d4e1-4d2e-a179-aa2989668fc9' }] }, display);
    expect(screen.queryByRole('link')).toBeNull();
    expect(screen.getByText('没有可打开的结果')).toBeTruthy();
});
test('plain items and raw JSON can be displayed by configuration', () => {
    const view = mount({ entries: [{ caption: '纯文字', destination: 'javascript:alert(1)' }] }, { ...display, onlyLinked: false, showRaw: true });
    expect(screen.getByText('纯文字')).toBeTruthy();
    expect(screen.queryByRole('link')).toBeNull();
    expect(screen.getByText('查看完整 JSON')).toBeTruthy();
    expect(view.container.querySelector('pre')?.textContent).toContain('"entries"');
});
test('raw disclosure is enabled by default for configured lists', () => {
    mount({ entries: [] }, { ...display, showRaw: undefined });
    expect(screen.getByText('查看完整 JSON')).toBeTruthy();
});
test('empty labels come from result and pending is hidden in all', () => {
    let view = mount(undefined, display);
    expect(screen.queryByRole('region')).toBeNull();
    view.unmount();
    view = mount(undefined, display, '任意产物');
    expect(screen.getByText('暂无任意产物')).toBeTruthy();
    view.unmount();
    mount({ entries: [] }, display);
    expect(screen.getByText('没有结果')).toBeTruthy();
    expect(screen.queryByRole('heading')).toBeNull();
});
test('unexpected data shape reports mismatch without business inference', () => {
    mount({ requirements: [] }, display);
    expect(screen.getByText('产物数据与列表展示描述不匹配')).toBeTruthy();
});


test.each([null, 'LIST', { mode: 'HTML', html: '<script>alert(1)</script>' }, { ...display, detailFields: 'not-an-array' }, { ...display, onlyLinked: 'true' }, { ...display, script: 'alert(1)' }])('malformed or unsupported descriptions fall back to escaped JSON: %j', description => {
    const view = mount({ display: description, entries: [{ caption: '<img src=x onerror=alert(1)>', destination: 'https://example.com' }] });
    expect(view.container.querySelector('pre')).toBeTruthy();
    expect(view.container.querySelector('script, img')).toBeNull();
    expect(screen.queryByRole('link')).toBeNull();
});
test('result labels and values render as plain text, not HTML', () => {
    const view = mount({ entries: [{ caption: '<script>alert(1)</script>', score: '<img src=x>' }] }, { ...display, onlyLinked: false, detailFields: [{ field: 'score', label: '<b>分数</b>' }] });
    expect(screen.getByText('<script>alert(1)</script>')).toBeTruthy();
    expect(screen.getByText('<b>分数</b>：<img src=x>')).toBeTruthy();
    expect(view.container.querySelector('script, img, b')).toBeNull();
});


test('link card includes the entire description and keeps other data hidden by the descriptor', () => {
    const view = mount({ entries: [{ caption: '关联需求', destination: 'https://example.com/req', relevance: '与当前流程相关', reference: '仅保留在数据中' }], notes: ['不展示的检索说明'] }, {
        ...display, detailFields: [{ field: 'relevance', label: '关联说明' }], notesField: undefined,
    });
    const link = screen.getByRole('link', { name: '关联需求' });
    expect(link.contains(screen.getByText('关联说明：与当前流程相关'))).toBe(true);
    expect(link.closest('article')?.classList.contains('workspace-artifact-card')).toBe(true);
    expect(link.querySelector('svg[aria-hidden="true"]')).toBeTruthy();
    expect(link.classList.contains('wf-material-preview')).toBe(true);
    expect(screen.queryByText('仅保留在数据中')).toBeNull();
    expect(screen.queryByText('不展示的检索说明')).toBeNull();
    expect(view.container.querySelector('pre, details')).toBeNull();
});

vi.mock('../requirement-lifecycle/RequirementDetailPreviewDrawer', () => ({ RequirementDetailPreviewDrawer: ({ requirementId, onOpenChange }: { requirementId: string; onOpenChange: (open: boolean) => void }) => <div role="dialog" aria-label={requirementId}><button onClick={() => onOpenChange(false)}>关闭预览</button></div> }));
test('platform requirement link opens a nested drawer and closes without navigating', async () => {
    const id = '358e9d98-d4e1-4d2e-a179-aa2989668fc9';
    mount({ entries: [{ caption: '历史需求', destination: `https://codrive.example/requirements/${id}` }] }, display);
    fireEvent.click(screen.getByRole('link', { name: '历史需求' }));
    expect(await screen.findByRole('dialog', { name: id })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '关闭预览' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(screen.getByRole('link', { name: '历史需求' })).toBeTruthy();
});

test('visibility uses generic configured fields and the same safe-link filter as rendering', () => {
    expect(hasVisibleJSONOutput(undefined)).toBe(false);
    expect(hasVisibleJSONOutput({ display, entries: [] })).toBe(false);
    expect(hasVisibleJSONOutput({ display, entries: [{ caption: '无链接', destination: 'javascript:alert(1)' }] })).toBe(false);
    expect(hasVisibleJSONOutput({ display, entries: [{ caption: '有效项', destination: 'https://example.com/item' }] })).toBe(true);
    expect(hasVisibleJSONOutput({ display: { ...display, onlyLinked: false }, entries: [{ caption: '文本产物' }] })).toBe(true);
    expect(hasVisibleJSONOutput({ answer: 0 })).toBe(true);
});
