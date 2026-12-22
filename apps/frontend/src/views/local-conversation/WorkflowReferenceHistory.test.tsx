import { afterEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { WorkflowReferenceHistory } from './WorkflowReferenceHistory';
import type { DocumentMaterial } from '../requirement-workflow/runtimeApi';
const preview = vi.hoisted(() => vi.fn());
const api = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock('@/utils/request', () => ({ request: api }));
vi.mock('../requirement-workflow/WorkflowDocumentPreview', () => ({ DocumentPreview: (props: unknown) => { preview(props); return <div>现有文档预览</div>; } }));
afterEach(() => { cleanup(); vi.clearAllMocks(); });
function mount(documents: DocumentMaterial[] = [], metadata: Partial<import('./TaskMaterialPicker').TaskMaterial> = {}) {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: false, media: query, addEventListener() {}, removeEventListener() {} }));
    return render(<QueryClientProvider client={new QueryClient()}><ThemeProvider><WorkflowReferenceHistory workItemID="task" stepID="step" documentURL="/api/workflow/step" documents={documents} messages={[1, 2].map(id => ({ id: String(id), role: 'user', content: '生成', content_meta: { materials: [{ id: 'doc', name: '业务规则', source: '上下文检索', ...metadata }] } }))} /></ThemeProvider></QueryClientProvider>);
}
test('reference history deduplicates files, searches and opens the existing document preview', async () => {
    const material: DocumentMaterial = { outputRecordId: 'output', materialId: 'doc', contentVersion: 'v1', sourceType: 'LOCAL_FILE', sourceRunId: 'run', outputId: 'rules', type: 'FILE', title: '业务规则', selected: false };
    mount([material]);
    const trigger = screen.getByRole('button', { name: '本对话引用过的文件' });
    expect(trigger.textContent).toBe('');
    expect(trigger.querySelector('svg')).toBeTruthy();
    fireEvent.click(trigger);
    expect(screen.getAllByRole('button', { name: '预览引用文档 业务规则' })).toHaveLength(1);
    fireEvent.change(screen.getByRole('textbox', { name: '搜索引用记录' }), { target: { value: '不存在' } });
    expect(screen.queryByRole('button', { name: '预览引用文档 业务规则' })).toBeNull();
    fireEvent.change(screen.getByRole('textbox', { name: '搜索引用记录' }), { target: { value: '' } });
    fireEvent.click(screen.getByRole('button', { name: '预览引用文档 业务规则' }));
    expect(await screen.findByText('现有文档预览')).toBeTruthy();
    expect(preview).toHaveBeenCalledWith({ url: '/api/workflow/step', material });
});
test('platform document reference reads content with the current workflow scope', async () => {
    api.get.mockResolvedValue({ data: { id: 'doc', name: '业务规则', content: '实际文档正文' } });
    mount();
    const trigger = screen.getByRole('button', { name: '本对话引用过的文件' });
    expect(trigger.textContent).toBe('');
    expect(trigger.querySelector('svg')).toBeTruthy();
    fireEvent.click(trigger);
    fireEvent.click(screen.getByRole('button', { name: '预览引用文档 业务规则' }));
    expect(await screen.findByText('实际文档正文')).toBeTruthy();
    expect(api.get.mock.calls[0][0]).toContain('workflow_step_id=step');
});

test('old reference snapshots recover Lark identity from Workflow material metadata', () => {
    mount([{ outputRecordId: 'out', materialId: 'doc', contentVersion: 'v1', sourceType: 'REQUIREMENT_ARTIFACT', sourceRunId: '', outputId: 'rules', type: 'MARKDOWN', title: '业务规则', selected: true, manualArtifact: { id: 'a', requirementId: 'req', kind: 'LINK', title: '业务规则', fileName: '', url: 'https://test.feishu.cn/docx/abc', version: 'v1' } }]);
    fireEvent.click(screen.getByRole('button', { name: '本对话引用过的文件' }));
    const row = screen.getByRole('button', { name: '预览引用文档 业务规则' });
    expect(row.querySelector('[data-document-icon="link"]')).toBeTruthy();
    expect(row.textContent).toContain('Lark 链接');
    expect(row.querySelector('[data-file-icon="markdown"]')).toBeNull();
    expect(api.get).not.toHaveBeenCalled();
});

test.each([
    { kind: 'LINK', format: 'MARKDOWN', selector: '[data-document-icon="link"]', link: true },
    { kind: 'FILE', fileName: 'rules.pdf', format: 'MARKDOWN', selector: '[data-file-icon="pdf"]', link: false },
    { format: 'MARKDOWN', selector: '[data-file-icon="markdown"]', link: false },
])('reference history uses saved type metadata: $selector', ({ selector, link, ...metadata }) => {
    mount([], metadata);
    fireEvent.click(screen.getByRole('button', { name: '本对话引用过的文件' }));
    const row = screen.getByRole('button', { name: '预览引用文档 业务规则' });
    expect(row.querySelector(selector)).toBeTruthy();
    expect(row.textContent?.includes('Lark 链接')).toBe(link);
});
