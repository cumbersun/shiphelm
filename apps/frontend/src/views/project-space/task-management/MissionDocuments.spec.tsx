import { render, screen, fireEvent, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { expect, test, vi } from 'vitest';
import { MissionDocuments } from './MissionDocuments';
const api = vi.hoisted(() => ({ list: vi.fn(), remove: vi.fn(), content: vi.fn(), patch: vi.fn(), create: vi.fn() }));
vi.mock('@/api/taskMissionArtifactApi', () => ({ getMissionArtifactContent: api.content, listMissionArtifacts: api.list, deleteMissionArtifact: api.remove, patchMissionArtifact: api.patch, createMissionArtifactLink: api.create }));
vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (select: any) => select({ user: { userId: 'me' } }) }));
vi.mock('@/ui', () => ({
    SectionLoading: () => <span>加载中</span>,
    DangerConfirmDialog: ({ open, onConfirm }: any) => open ? <div role="dialog" aria-label="删除文档"><button onClick={onConfirm}>确认删除</button></div> : null,
    PopupMenu: Object.assign(({ children }: any) => <div>{children}</div>, { Trigger: ({ children }: any) => children, Content: ({ menu }: any) => <div>{menu.map((item: any) => <button key={item.key} disabled={item.disabled} onClick={item.onClick}>{item.label}</button>)}</div> }),
}));
vi.mock('@/components/ArtifactPreviewModal', () => ({ ARTIFACT_PREVIEW_MODAL_ABOVE_DRAWER_Z_INDEX: 1700, ArtifactPreviewModal: ({ body, onSave, canEditContent }: any) => <div role="dialog" aria-label="文档预览">{body}{canEditContent && <button onClick={() => onSave('新版正文')}>保存正文</button>}</div> }));
function mount(editable = true) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    render(<QueryClientProvider client={client}><MissionDocuments missionId="mission" editable={editable} adding={false} onCloseLink={() => {}} /></QueryClientProvider>);
}
test('链接使用文档卡片、新窗口打开，删除先确认再调用 mission 接口', async () => {
    api.list.mockResolvedValue([{ id: 'link', name: '设计方案', artifact_kind: 'LINK', source_url: 'https://example.com/doc', producer: { username: '测试用户' }, createdAt: 1780000000 }]);
    api.remove.mockResolvedValue(undefined);
    const open = vi.spyOn(window, 'open').mockImplementation(() => null);
    mount();
    const card = await screen.findByRole('article', { name: '设计方案' });
    expect(card.className).toContain('requirement-document-card');
    fireEvent.click(screen.getByRole('link', { name: '打开 设计方案' }));
    expect(open).toHaveBeenCalledWith('https://example.com/doc', '_blank', 'noopener,noreferrer');
    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    expect(api.remove).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '确认删除' }));
    await waitFor(() => expect(api.remove).toHaveBeenCalledWith('mission', 'link'));
});
test('文件没有 source_url 也能加载正文预览和保存本人文档', async () => {
    api.list.mockResolvedValue([{ id: 'file', artifactId: 'file', name: '方案.md', fileName: '方案.md', format: 'markdown', producer: { id: 'me' } }]);
    api.content.mockResolvedValue('# 原正文');
    api.patch.mockResolvedValue({});
    mount();
    fireEvent.click(await screen.findByRole('button', { name: '编辑正文' }));
    await screen.findByText('# 原正文');
    expect(api.content).toHaveBeenCalledWith('file', undefined);
    fireEvent.click(screen.getByRole('button', { name: '保存正文' }));
    await waitFor(() => expect(api.patch).toHaveBeenCalledWith('mission', 'file', expect.objectContaining({ content: '新版正文', format: 'markdown' })));
});

test('只读任务允许预览，但禁止编辑和删除', async () => {
    api.list.mockResolvedValue([{ id: 'readonly', name: '只读.md', format: 'markdown', producer: { id: 'me' } }]);
    mount(false);
    await screen.findByRole('article', { name: '只读.md' });
    expect(screen.queryByRole('button', { name: '编辑正文' })).toBeNull();
    expect((screen.getByRole('button', { name: '删除' }) as HTMLButtonElement).disabled).toBe(true);
});
test('预览加载失败显示错误，可再次打开重试', async () => {
    api.list.mockResolvedValue([{ id: 'retry', name: '重试.md', format: 'markdown' }]);
    api.content.mockRejectedValueOnce(new Error('加载失败')).mockResolvedValueOnce('恢复正文');
    mount();
    fireEvent.click(await screen.findByRole('button', { name: '预览 重试.md' }));
    await screen.findByRole('alert');
    fireEvent.click(screen.getByRole('button', { name: '预览 重试.md' }));
    await screen.findByText('恢复正文');
});

test('添加链接失败保留输入，重试成功刷新列表并关闭弹窗', async () => {
    api.list.mockResolvedValue([]);
    api.create.mockRejectedValueOnce(new Error('上传失败')).mockResolvedValueOnce(undefined);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const onClose = vi.fn();
    render(<QueryClientProvider client={client}><MissionDocuments missionId="mission-a" editable adding onCloseLink={onClose} /></QueryClientProvider>);
    fireEvent.change(screen.getByLabelText('链接名称'), { target: { value: '测试文档' } });
    fireEvent.change(screen.getByLabelText('链接地址'), { target: { value: 'https://example.com/' } });
    fireEvent.click(screen.getByRole('button', { name: '添加' }));
    expect((await screen.findByRole('alert')).textContent).toContain('上传失败');
    expect(onClose).not.toHaveBeenCalled();
    api.list.mockResolvedValue([{ id: 'artifact', name: '测试文档', artifact_kind: 'LINK', source_url: 'https://example.com/' }]);
    fireEvent.click(screen.getByRole('button', { name: '添加' }));
    await screen.findByRole('article', { name: '测试文档' });
    expect(onClose).toHaveBeenCalledOnce();
    expect(api.create).toHaveBeenLastCalledWith('mission-a', '测试文档', 'https://example.com/');
});


test('验收任务预览携带任务归属，403 后不回退通用正文地址', async () => {
    api.list.mockResolvedValue([{ id: 'acceptance-doc', name: '复核.md', format: 'markdown' }]);
    api.content.mockReset().mockRejectedValue(new Error('无权读取'));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><MissionDocuments missionId="review-task" acceptance editable={false} adding={false} onCloseLink={() => {}} /></QueryClientProvider>);
    fireEvent.click(await screen.findByRole('button', { name: '预览 复核.md' }));
    expect((await screen.findByRole('alert')).textContent).toContain('无权读取');
    expect(api.content).toHaveBeenCalledExactlyOnceWith('acceptance-doc', 'review-task');
    expect(screen.queryByRole('dialog', { name: '文档预览' })).toBeNull();
});
