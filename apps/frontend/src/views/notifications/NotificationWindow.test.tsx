import { useState } from 'react';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { MemoryRouter, useLocation, useNavigate } from 'react-router-dom';
import { NotificationWindowHost, NotificationWindowProvider, useNotificationWindow } from './NotificationWindow';
import { SidebarNotifications } from '@/components/sidebar/SidebarNotifications';

vi.mock('@/store/useCurrentUserStore', () => ({ useCurrentUserStore: (select: (state: unknown) => unknown) => select({ user: { userId: 'user' } }) }));
vi.mock('@/api/notificationsApi', () => ({ useNotificationUnreadIndicator: () => ({ data: { hasUnread: true } }) }));
vi.mock('./NotificationSkeleton', () => ({ NotificationPageSkeleton: () => <div>加载消息中心</div> }));
vi.mock('./NotificationCenter', () => ({ NotificationCenter: ({ presentation, onTogglePresentation, onClose, detailCollapsed, onDetailCollapsedChange, openRequest }: { openRequest?: {id:string;sequence:number}; detailCollapsed?: boolean; onDetailCollapsedChange?: (collapsed: boolean) => void; presentation: string; onTogglePresentation: () => void; onClose?: () => void }) => {
    const [draft, setDraft] = useState('');
    return <div><output aria-label="定向消息">{openRequest?.id}</output><input aria-label="消息筛选" value={draft} onChange={e => setDraft(e.target.value)} />
        <button onClick={onTogglePresentation}>{presentation === 'page' ? '悬浮' : '全屏'}</button>
        {presentation === 'floating' && <button onClick={() => onDetailCollapsedChange?.(!detailCollapsed)}>{detailCollapsed ? '展开详情' : '收起详情'}</button>}
        {onClose && <button onClick={onClose}>关闭消息中心</button>}</div>;
} }));

function Shell() {
    const location = useLocation(); const navigate = useNavigate(); const window = useNotificationWindow();
    const [backgroundDraft, setBackgroundDraft] = useState('');
    return <><output aria-label="当前地址">{location.pathname}{location.search}</output>
        <button onClick={() => window?.openNotification('announcement:11111111-1111-4111-8111-111111111111')}>查看公告</button>
        <SidebarNotifications collapsed={false} selected={location.pathname === '/notifications'} />
        <button onClick={() => navigate('/project-space/requirements?view=mine')}>需求管理</button>
        <input aria-label="需求筛选" value={backgroundDraft} onChange={e => setBackgroundDraft(e.target.value)} />
        <NotificationWindowHost /></>;
}
function mount() { return render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }} initialEntries={['/project-space/requirements?view=mine']}><NotificationWindowProvider><Shell /></NotificationWindowProvider></MemoryRouter>); }
beforeEach(() => localStorage.clear());

it('remembers floating mode, opens without navigation, and preserves center state across fullscreen switches', async () => {
    mount();
    fireEvent.click(screen.getByRole('link', { name: /消息中心/ }));
    await screen.findByRole('button', { name: '悬浮' });
    expect(screen.getByLabelText('当前地址').textContent).toBe('/notifications');
    fireEvent.change(screen.getByLabelText('消息筛选'), { target: { value: '项目筛选' } });
    fireEvent.click(screen.getByRole('button', { name: '悬浮' }));
    expect(screen.getByRole('dialog', { name: '消息中心悬浮窗' })).toBeTruthy();
    expect(screen.getByLabelText('当前地址').textContent).toBe('/project-space/requirements?view=mine');
    expect((screen.getByLabelText('消息筛选') as HTMLInputElement).value).toBe('项目筛选');
    fireEvent.click(screen.getByRole('button', { name: '全屏' }));
    expect((screen.getByLabelText('消息筛选') as HTMLInputElement).value).toBe('项目筛选');
    fireEvent.click(screen.getByRole('button', { name: '悬浮' }));
    fireEvent.click(screen.getByRole('button', { name: '关闭消息中心' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    fireEvent.change(screen.getByLabelText('需求筛选'), { target: { value: '尚未提交' } });
    fireEvent.click(screen.getByRole('link', { name: /消息中心/ }));
    expect(screen.getByLabelText('当前地址').textContent).toBe('/project-space/requirements?view=mine');
    expect((screen.getByLabelText('需求筛选') as HTMLInputElement).value).toBe('尚未提交');
    fireEvent.keyDown(screen.getByLabelText('消息筛选'), { key: 'Escape' });
    expect(screen.queryByRole('dialog')).toBeNull();
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('link', { name: /消息中心/ })));
    expect(localStorage.getItem('notifications:presentation:user')).toBe('floating');
});

it('restores the saved mode and keeps modified clicks as ordinary links', async () => {
    localStorage.setItem('notifications:presentation:user', 'floating');
    mount();
    fireEvent.click(screen.getByRole('link', { name: /消息中心/ }), { ctrlKey: true });
    expect(screen.queryByRole('dialog')).toBeNull();
    fireEvent.click(screen.getByRole('link', { name: /消息中心/ }));
    await screen.findByRole('button', { name: '全屏' });
    expect(screen.getByLabelText('当前地址').textContent).toBe('/project-space/requirements?view=mine');
    fireEvent.click(screen.getByRole('link', { name: /消息中心/ }));
    expect(screen.queryByRole('dialog', { name: '消息中心悬浮窗' })).toBeNull();
    expect(screen.getByLabelText('当前地址').textContent).toBe('/project-space/requirements?view=mine');
    fireEvent.click(screen.getByRole('link', { name: /消息中心/ }));
    expect(screen.getByRole('dialog', { name: '消息中心悬浮窗' })).toBeTruthy();
});

it('restores independent expanded and list-only widths across resizing and fullscreen switches', async () => {
    localStorage.setItem('notifications:presentation:user', 'floating');
    localStorage.setItem('codrive:drawer-width:notification-center', '900');
    localStorage.setItem('codrive:drawer-width:notification-center-list', '440');
    mount(); fireEvent.click(screen.getByRole('link', { name: /消息中心/ }));
    await screen.findByRole('button', { name: '收起详情' });
    const panel = screen.getByRole('dialog', { name: '消息中心悬浮窗' });
    expect(panel.style.width).toBe('900px');
    fireEvent.change(screen.getByLabelText('消息筛选'), { target: { value: '保留筛选' } });
    fireEvent.click(screen.getByRole('button', { name: '收起详情' }));
    expect(panel.style.width).toBe('440px');
    fireEvent.keyDown(screen.getByRole('separator', { name: '调整消息中心宽度' }), { key: 'ArrowRight' });
    expect(panel.style.width).toBe('464px');
    fireEvent.click(screen.getByRole('button', { name: '展开详情' }));
    expect(panel.style.width).toBe('900px');
    fireEvent.click(screen.getByRole('button', { name: '收起详情' }));
    expect(panel.style.width).toBe('464px');
    fireEvent.click(screen.getByRole('button', { name: '全屏' }));
    expect(screen.queryByRole('button', { name: '展开详情' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '悬浮' }));
    expect(screen.getByRole('dialog', { name: '消息中心悬浮窗' }).style.width).toBe('464px');
    expect((screen.getByLabelText('消息筛选') as HTMLInputElement).value).toBe('保留筛选');
});

it('opens an out-of-list announcement in the preferred floating window and preserves the background URL', async () => {
 localStorage.setItem('notifications:presentation:user','floating'); mount();
 fireEvent.click(screen.getByRole('button',{name:'查看公告'}));
 await screen.findByRole('button',{name:'全屏'});
 expect(screen.getByLabelText('定向消息').textContent).toBe('11111111-1111-4111-8111-111111111111');
 expect(screen.getByLabelText('当前地址').textContent).toBe('/project-space/requirements?view=mine');
 fireEvent.click(screen.getByRole('button',{name:'全屏'}));
 expect(screen.getByLabelText('当前地址').textContent).toBe('/notifications?notificationId=11111111-1111-4111-8111-111111111111&kind=announcement');
});
