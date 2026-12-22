import { render, screen, fireEvent } from '@testing-library/react';
import { ThemeProvider } from '@gate/gate-ui';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { expect, it, vi } from 'vitest';
import type { EntityView, EntityViewStore } from '@/components/advanced-entity/advancedEntityTypes';
import { EntityViewManagementPage } from '@/components/advanced-entity/EntityViewManagementPage';

vi.mock('@/api/spaceApi', () => ({ fetchSpaces: vi.fn().mockResolvedValue([]) }));

vi.mock('@gate/gate-ui', async (importOriginal) => {
    const Wrapper = ({ children }: any) => <div>{children}</div>;
    return {
        ...await importOriginal<typeof import('@gate/gate-ui')>(),
        Avatar: Wrapper, Tooltip: Wrapper, Empty: () => null,
        Tabs: Object.assign(Wrapper, { List: Wrapper, Tab: Wrapper }),
        Button: ({ children, onClick, 'aria-label': label }: any) => <button aria-label={label} onClick={onClick}>{children}</button>,
        showNotification: vi.fn(),
    };
});
vi.mock('@/ui', async () => ({
    ...(await import('@/ui/PageHeader')),
    ...(await import('@/ui/Pagination')),
    ...(await import('@/ui/ListActionButtons')),
    ...(await import('@/ui/ListToolbarActions')),
    ...(await import('@/ui/DangerConfirmDialog')),
    ...(await import('@/ui/PopupMenu')),
    InlineLoading: () => null,
    Tag: (await import('@/ui/Tag')).Tag,
    CreateButton: () => null, PageHeader: () => null, Pagination: () => null, SearchInput: () => null, DangerConfirmDialog: () => null,
    DataTable: ({ data, columns }: any) => <table><tbody>{data.map((view: EntityView) => <tr key={view.id}>{columns.map((column: any) => <td key={column.id}>{column.cell?.({ row: { original: view } })}</td>)}</tr>)}</tbody></table>,
}));
vi.mock('@/api/queryViewManagementApi', async (original) => ({ ...await original<object>(), fetchViewManagementCatalog: async () => ({ folders: [], favorites: [], businesses: [], canCreateRoot: true, canCreateSpaceView: true }) }));
vi.mock('@/components/sidebar/SidebarMenuItemIcon', () => ({ SidebarMenuItemIcon: () => null }));
vi.mock('@/ui/InlineLoading', () => ({ InlineLoading: () => null }));

it.each(['all', 'tasks'] as const)('renders personal task views and preserves open callback with legacy entity prop %s', async (entityFilter) => {
    localStorage.clear();
    const views: EntityView[] = (['projects', 'requirements', 'bugs', 'tasks'] as const).map((entity) => ({
        id: entity, entity, name: `${entity} view`, visibility: 'private', nav: { scope: 'space', pinned: false },
        ownerUserId: 'user-1', ownerName: '测试用户',
        config: {}, permissions: { canEdit: false, canDelete: false, canChangeVisibility: false },
    }));
    const onViewOpen = vi.fn();
    const fetch = vi.fn().mockResolvedValue(views);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<ThemeProvider><QueryClientProvider client={client}><EntityViewManagementPage
        viewStore={{ fetch } as unknown as EntityViewStore}
        context={{ spaceId: 'space-1', currentUserId: 'user-1' }}
        entityFilter={entityFilter}
        onEntityFilterChange={vi.fn()}
        onViewOpen={onViewOpen}
    /></QueryClientProvider></ThemeProvider>);
    fireEvent.click((await screen.findAllByRole('button', { name: '打开视图：tasks view' }))[0]);
    expect(onViewOpen).toHaveBeenCalledWith(views[3]);
    expect(fetch).toHaveBeenCalledWith(expect.objectContaining({ spaceId: 'space-1', currentUserId: 'user-1' }));
    const taskRow = screen.getByRole('button', { name: '打开视图：tasks view' }).closest('tr');
    expect(taskRow?.querySelector('.tabler-icon-clipboard-check')).toBeTruthy();
});
