import type { ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { fireEvent, render, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { FeedbackCenterPage } from './FeedbackCenterPage';

vi.mock('@/store/useCurrentUserStore', () => ({
    useCurrentUserStore: (select: (state: object) => unknown) => select({ user: { userId: 'user-1', username: '测试用户' } }),
}));
vi.mock('@/ui', async () => ({
    CreateButton: (await import('@/ui/ListToolbarActions')).CreateButton,
    PageHeader: (await import('@/ui/PageHeader')).PageHeader,
    RightDrawer: ({ open, children }: { open: boolean; children: ReactNode }) => open ? createPortal(<div role="dialog">{children}</div>, document.body) : null,
}));
// 列表查询由相邻套件覆盖；这里只隔离子模块并验证页面入口与抽屉交互。
vi.mock('./FeedbackList', () => ({ FeedbackList: ({ primaryAction, onOpen }: { primaryAction: ReactNode; onOpen: (id: string) => void }) => <div data-testid="feedback-list">
    {primaryAction}<span>反馈列表</span><button onClick={() => onOpen('feedback-1')}>打开反馈</button>
    <input aria-label="搜索反馈" /><div data-testid="feedback-list-blank" />
    <table><thead><tr><th>反馈表头</th></tr></thead><tbody><tr data-row-id="feedback-2" onClick={() => onOpen('feedback-2')}><td><span>另一条反馈</span></td></tr></tbody></table>
</div> }));
vi.mock('./FeedbackDetailPanel', () => ({ FeedbackDetailPanel: ({ onClose, fullscreen, onToggleFullscreen }: { onClose: () => void; fullscreen: boolean; onToggleFullscreen: () => void }) => <div><div data-testid="feedback-detail-blank" /><input aria-label="详情输入" /><button onClick={onToggleFullscreen}>{fullscreen ? '取消全屏' : '全屏'}</button><button onClick={onClose}>关闭详情</button></div> }));
vi.mock('./FeedbackCreatePanel', () => ({
    FeedbackCreatePanel: ({ onClose }: { onClose: () => void }) => <button onClick={onClose}>取消创建</button>,
}));

it('offers feedback creation without a following menu or toggle', () => {
    render(<MemoryRouter initialEntries={['/project-space/feedbacks?spaceId=space-1']}><FeedbackCenterPage /></MemoryRouter>);

    expect(screen.queryByRole('button', { name: /我跟进|查看全部反馈/ })).toBeNull();
    expect(screen.queryByRole('menuitem', { name: /我跟进/ })).toBeNull();
    expect(screen.getByText('反馈列表')).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: '新建反馈' }));
    expect(screen.getByRole('dialog')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '取消创建' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(screen.getByRole('button', { name: '新建反馈' })).toBeTruthy();
});

function Location() { return <output aria-label="当前链接">{useLocation().search}</output>; }

it('keeps fullscreen in the URL and closes it together with the feedback ID', () => {
    render(<MemoryRouter initialEntries={['/project-space/feedbacks?spaceId=space-1&viewId=view-1']}><FeedbackCenterPage /><Location /></MemoryRouter>);
    fireEvent.click(screen.getByRole('button', { name: '打开反馈' }));
    fireEvent.click(screen.getByRole('button', { name: '全屏' }));
    expect(screen.getByLabelText('当前链接').textContent).toContain('feedbackFullscreen=1');
    expect(screen.getByRole('button', { name: '取消全屏' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '关闭详情' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(screen.getByLabelText('当前链接').textContent).toBe('?spaceId=space-1&viewId=view-1');
    fireEvent.click(screen.getByRole('button', { name: '打开反馈' }));
    expect(screen.getByRole('button', { name: '全屏' })).toBeTruthy();
});

it('closes the detail and fullscreen on list blank clicks while preserving view context', () => {
    render(<MemoryRouter initialEntries={['/project-space/feedbacks?spaceId=space-1&viewId=view-1&feedbackId=feedback-1&feedbackFullscreen=1']}><FeedbackCenterPage /><Location /></MemoryRouter>);
    fireEvent.click(screen.getByTestId('feedback-list-blank'));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(screen.getByLabelText('当前链接').textContent).toBe('?spaceId=space-1&viewId=view-1');
});

it('keeps detail Portal interactions and background controls open, and switches data rows normally', () => {
    render(<MemoryRouter initialEntries={['/project-space/feedbacks?spaceId=space-1&feedbackId=feedback-1']}><FeedbackCenterPage /><Location /></MemoryRouter>);
    fireEvent.click(screen.getByTestId('feedback-detail-blank'));
    fireEvent.click(screen.getByLabelText('详情输入'));
    fireEvent.click(screen.getByLabelText('搜索反馈'));
    fireEvent.click(screen.getByText('反馈表头'));
    expect(screen.getByRole('dialog')).toBeTruthy();
    fireEvent.click(screen.getByText('另一条反馈'));
    expect(screen.getByRole('dialog')).toBeTruthy();
    expect(screen.getByLabelText('当前链接').textContent).toContain('feedbackId=feedback-2');
});

it('does not close an existing detail from page blank clicks while creating feedback', () => {
    render(<MemoryRouter initialEntries={['/project-space/feedbacks?spaceId=space-1&feedbackId=feedback-1']}><FeedbackCenterPage /></MemoryRouter>);
    fireEvent.click(screen.getByRole('button', { name: '新建反馈' }));
    expect(screen.getAllByRole('dialog')).toHaveLength(2);
    fireEvent.click(screen.getByTestId('feedback-list-blank'));
    expect(screen.getAllByRole('dialog')).toHaveLength(2);
    fireEvent.click(screen.getByRole('button', { name: '取消创建' }));
    expect(screen.getByRole('dialog')).toBeTruthy();
});
