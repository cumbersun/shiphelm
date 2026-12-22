import { fitMiddlePath } from './MiddlePath';
import { beforeEach, afterEach, expect, test, vi } from 'vitest';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { ChangedFiles, WorkflowReplyDocumentsContext, mergeRunDocuments } from './ChangedFiles';
import type { DocumentMaterial } from '../requirement-workflow/runtimeApi';
import type { RunEvent } from './session';
beforeEach(() => { vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} }); });
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });
const material: DocumentMaterial = { materialId: 'm', outputRecordId: 'o', contentVersion: 'v', sourceRunId: 'r', sourceType: 'LOCAL_FILE', artifactId: 'a', outputId: 'doc', type: 'MARKDOWN', title: '方案', selected: false, filePath: '/workspace/docs/方案.md', localFileRef: { relativePath: 'docs/方案.md', evidence: { kind: 'reply_link' } } };
const event = (path: string): RunEvent => ({ run_id: 'r', seq: 1, name: 'tool_result.completed', data: { tool_name: 'fileChange', output: JSON.stringify([{ path, diff: '@@ -1 +1 @@\n-old\n+new' }]) } });

test('registered same-run files appear without tool events and open existing material preview without invented diff', () => {
    const open = vi.fn();
    render(<WorkflowReplyDocumentsContext.Provider value={[material]}><ChangedFiles events={[]} runID="r" onOpenFile={open} /></WorkflowReplyDocumentsContext.Provider>);
    fireEvent.click(screen.getByRole('button', { name: 'docs/方案.md' }));
    expect(open).toHaveBeenCalledWith('workflow-document:m', 'r');
    expect(screen.getByRole('region', { name: '本轮文件' }).querySelector('.cli-added')).toBeNull();
    expect(screen.queryByText('撤销')).toBeNull();
});
test.each(['./docs/方案.md', '/workspace/docs/方案.md', 'file:///workspace/docs/%E6%96%B9%E6%A1%88.md'])('deduplicates tool path %s and preserves real diff', (path) => {
    expect(mergeRunDocuments([event(path)], 'r', [material, material])).toEqual([{ path, added: 1, removed: 1, href: 'workflow-document:m' }]);
});
test('excludes other runs and unregistered candidates, keeps equal basenames in different directories', () => {
    const second = { ...material, materialId: 'm2', filePath: '/workspace/other/方案.md', localFileRef: { ...material.localFileRef!, relativePath: 'other/方案.md' } };
    const files = mergeRunDocuments([], 'r', [material, second, { ...material, materialId: 'other-run', sourceRunId: 'old' }, { ...material, materialId: 'pending', artifactId: undefined }]);
    expect(files.map((file) => file.href)).toEqual(['workflow-document:m', 'workflow-document:m2']);
});
test('late registration fills the list on rerender without changing reply content', () => {
    const view = (docs: DocumentMaterial[]) => <WorkflowReplyDocumentsContext.Provider value={docs}><ChangedFiles events={[]} runID="r" /></WorkflowReplyDocumentsContext.Provider>;
    const { rerender } = render(view([]));
    expect(screen.queryByRole('region')).toBeNull();
    rerender(view([material]));
    expect(screen.getByRole('button', { name: 'docs/方案.md' })).toBeTruthy();
});
test('ordinary CLI retains its existing tool change list', () => {
    render(<ChangedFiles events={[event('a.go')]} runID="r" />);
    expect(screen.getByText('已修改 1 个文件')).toBeTruthy();
    expect(screen.getByText('+1')).toBeTruthy();
});

test('long paths preserve the final directory and filename, and long filenames keep their suffix', () => {
    const measure = (text: string) => text.length;
    expect(fitMiddlePath('/workspace/project/deep/docs/方案.md', 20, measure)).toMatch(/…\/docs\/方案.md$/);
    const result = fitMiddlePath('outputs/Workflow-mock-20261022T115145-1425c325.md', 30, measure);
    expect(result).toContain('…');
    expect(result.endsWith('1425c325.md')).toBe(true);
    expect(result.length).toBeLessThanOrEqual(30);
    expect(fitMiddlePath('docs/a.md', 30, measure)).toBe('docs/a.md');
});
