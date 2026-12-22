import { afterEach, expect, test, vi } from 'vitest';
import { cleanup, render, screen } from '@testing-library/react';
import { SourceFilePanel } from './SourceFilePanel';
import { localGet, type Workspace } from './api';
vi.mock('./api', () => ({ localGet: vi.fn() }));
afterEach(() => { cleanup(); vi.clearAllMocks(); });
const workspace = { workspace_ref: 'w', path: '/project', display_name: 'project' } as Workspace;

test('Workflow dialog renders Markdown body without the CLI tree or duplicate close controls', async () => {
    vi.mocked(localGet).mockResolvedValue({ content: '# 需求清单\n\n|需求|状态|\n|---|---|\n|示例|进行中|' });
    render(<SourceFilePanel documentPreview workspace={workspace} request={{ path: 'docs/list.md', requestID: 1 }} onClose={() => {}} />);
    expect(await screen.findByRole('heading', { name: '需求清单' })).toBeTruthy();
    expect(screen.getByRole('table')).toBeTruthy();
    expect(screen.queryByRole('navigation', { name: '工作目录文件' })).toBeNull();
    expect(screen.queryByRole('button', { name: '关闭文件面板' })).toBeNull();
    expect(screen.getByRole('complementary').classList.contains('cli-document-preview')).toBe(true);
    expect(localGet).toHaveBeenCalledTimes(1);
    expect(localGet).toHaveBeenCalledWith('/files/content?workspace_ref=w&path=docs%2Flist.md');
});
test('HTML in dialog stays inert source text', async () => {
    vi.mocked(localGet).mockResolvedValue({ content: '<script>window.bad = true</script>' });
    render(<SourceFilePanel documentPreview workspace={workspace} request={{ path: 'page.html', requestID: 1 }} onClose={() => {}} />);
    expect(await screen.findByRole('region', { name: 'page.html 源代码' })).toBeTruthy();
    expect(document.querySelector('script')).toBeNull();
});
