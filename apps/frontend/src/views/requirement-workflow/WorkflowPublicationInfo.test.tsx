import { afterEach, beforeEach, expect, test, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { WorkflowPublicationInfo } from './WorkflowPublicationInfo';
import { request } from '@/utils/request';

vi.mock('@/utils/request', () => ({ request: { get: vi.fn() } }));
beforeEach(() => {
    vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
    vi.mocked(request.get).mockResolvedValue({ data: { name: '需求方案设计', description: '整理需求并编写 PRD', scene: '需求设计', owner: '产品团队', scopeType: 'ORGANIZATION', currentVersion: 'v99' } });
});
afterEach(() => { cleanup(); vi.clearAllMocks(); vi.unstubAllGlobals(); });
function mount(workflowId: string | undefined = 'workflow-1') {
    render(<QueryClientProvider client={new QueryClient()}><ThemeProvider><WorkflowPublicationInfo publication={{ id: 'publication-1', workflowId, version: 3, graph: { nodes: [] } }} /></ThemeProvider></QueryClientProvider>);
    return screen.getByRole('button', { name: '发布版本：v3' });
}
test('loads metadata on hover and shows pinned version instead of latest workflow version', async () => {
    const button = mount();
    expect(request.get).not.toHaveBeenCalled();
    fireEvent.mouseEnter(button);
    await screen.findByText('需求方案设计');
    expect(request.get).toHaveBeenCalledWith('/api/workflows/workflow-1', { skipErrorToast: true });
    for (const value of ['v3', '整理需求并编写 PRD', '需求设计', '产品团队', '组织']) expect(screen.getByText(value)).toBeTruthy();
    expect(screen.queryByText('v99')).toBeNull();
});
test('keyboard focus can read metadata and unavailable details preserve the used version', async () => {
    vi.mocked(request.get).mockRejectedValue(new Error('forbidden'));
    fireEvent.focus(mount());
    await screen.findByText('Workflow 详情暂不可用');
    expect(screen.getByText('v3')).toBeTruthy();
    await waitFor(() => expect(request.get).toHaveBeenCalledTimes(1));
});
test('missing metadata uses neutral placeholders', async () => {
    vi.mocked(request.get).mockResolvedValue({ data: { name: '测试流程', scopeType: 'PERSONAL' } });
    fireEvent.mouseEnter(mount());
    await screen.findByText('测试流程');
    for (const value of ['未设置', '未提供', '暂无描述', '个人']) expect(screen.getByText(value)).toBeTruthy();
});

test('history remains clickable when moving from the icon into its tooltip', async () => {
    const onOpenHistory = vi.fn();
    render(<QueryClientProvider client={new QueryClient()}><ThemeProvider><WorkflowPublicationInfo publication={{ id: 'p', version: 1, graph: { nodes: [] } }} onOpenHistory={onOpenHistory} /></ThemeProvider></QueryClientProvider>);
    const icon = screen.getByRole('button', { name: '发布版本：v1' });
    expect(screen.queryByRole('button', { name: '历史' })).toBeNull();
    fireEvent.mouseEnter(icon);
    const tooltip = await screen.findByRole('tooltip');
    fireEvent.mouseLeave(icon);
    fireEvent.mouseEnter(tooltip);
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 300)); });
    fireEvent.click(screen.getByRole('button', { name: '历史' }));
    expect(onOpenHistory).toHaveBeenCalledOnce();
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
});
