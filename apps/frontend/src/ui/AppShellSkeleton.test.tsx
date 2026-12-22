import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { AppContentSkeleton } from '@/components/AppShellSkeleton';
import frameStyles from '@/views/project-space/ProjectSpaceManagementRenewal.module.css';
import requirementStyles from '@/views/project-space/RequirementManagementPage.module.css';

describe('整页加载沿用真实页面外框', () => {
    it('消息中心使用双栏骨架并沿用用户分栏宽度，不显示可操作的假控件', () => {
        localStorage.setItem('codrive.notifications.list-width', '476');
        const { container } = render(<MemoryRouter initialEntries={['/notifications']}><AppContentSkeleton /></MemoryRouter>);
        expect(screen.getByRole('status', { name: '正在加载消息中心' })).toBeTruthy();
        expect(container.querySelector<HTMLElement>('.notification-center')?.style.getPropertyValue('--notification-list-width')).toBe('476px');
        expect(screen.queryByRole('button')).toBeNull();
        expect(screen.queryByRole('textbox')).toBeNull();
        localStorage.removeItem('codrive.notifications.list-width');
    });
    it('视图详情加载时使用标题占位，不先闪现通用标题', () => {
        render(<MemoryRouter initialEntries={['/project-space/view-management/view-id']}><AppContentSkeleton /></MemoryRouter>);
        expect(screen.getByRole('status', { name: '正在加载视图' })).toBeTruthy();
        expect(screen.queryByText('视图详情')).toBeNull();
        expect(screen.queryByRole('button', { name: '返回视图列表' })).toBeNull();
    });

    it.each([
        ['/project-space/requirements', '需求管理'],
        ['/project-space/requirements-v2', '需求管理'],
        ['/project-space/bugs', 'BUG管理'],
        ['/project-space/bugs/bug-id', 'BUG管理'],
        ['/project-space/projects', '项目管理'],
        ['/project-space/resource-calendar', '资源日历'],
        ['/project-space/sprints', '迭代管理'],
        ['/project-space/view-management', '视图管理'],
        ['/project-space/space-management', '空间配置'],
        ['/metrics', '数据与度量'],
        ['/metrics/tasks', '任务度量'],
        ['/release-dashboard', '发布看板'],
        ['/knowledge-bases', 'Nexus上下文引擎'],
        ['/admin/spaces', '空间管理'],
        ['/admin/role-management', '角色管理'],
        ['/agent-management', 'AgentHub'],
        ['/agent-mcp', 'MCP'],
        ['/webhooks', 'Webhook'],
    ])('%s 将标题与内容放在同一个正式页面容器中', (path, title) => {
        const { container } = render(<MemoryRouter initialEntries={[path]}><AppContentSkeleton /></MemoryRouter>);
        const styles = path.includes('requirements') || path === '/project-space/space-management' ? requirementStyles : frameStyles;
        const page = container.firstElementChild!;
        expect(page.classList.contains(styles.page)).toBe(true);
        const surface = page.firstElementChild!;
        expect(surface.classList.contains(styles.surface)).toBe(true);
        expect(surface.contains(screen.getByText(title))).toBe(true);
        expect(surface.firstElementChild!.classList.contains(styles.header)).toBe(true);
        expect(surface.lastElementChild!.classList.contains(styles.body)).toBe(true);
    });

    it('需求独立详情不套用列表外框', () => {
        const { container } = render(<MemoryRouter initialEntries={['/project-space/requirements/r1/work-items/t1']}><AppContentSkeleton /></MemoryRouter>);
        expect(container.firstElementChild!.classList.contains(requirementStyles.page)).toBe(false);
        expect(screen.queryByText('需求管理')).toBeNull();
    });
});
