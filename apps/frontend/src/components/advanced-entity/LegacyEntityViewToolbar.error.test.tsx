import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';
import { expect, it, vi } from 'vitest';
import { LegacyEntityViewToolbar } from './LegacyEntityViewToolbar';

const api = vi.hoisted(() => ({ metadata: vi.fn() }));
vi.mock('@/views/project-space/requirementManagementQueryAdapter', () => ({
    loadQueryEntityMetadata: api.metadata, createQueryEntityViewStore: () => ({}),
    searchQueryUsers: vi.fn(), resolveQueryUsers: vi.fn(), searchQueryViewCollaborators: vi.fn(),
}));
vi.mock('@gate/gate-ui', () => ({
    Button: ({ children, onClick, disabled }: any) => <button onClick={onClick} disabled={disabled}>{children}</button>,
    Alert: ({ title, children, rightSection }: any) => <div role="alert">{title}{children}{rightSection}</div>,
    showNotification: vi.fn(),
}));
vi.mock('./AdvancedFilterPopover', () => ({ AdvancedFilterPopover: () => null }));
vi.mock('./EntityDraftSortPopover', () => ({ EntityDraftSortPopover: () => null }));
vi.mock('./EntityDraftGroupPopover', () => ({ EntityDraftGroupPopover: () => null }));
vi.mock('./EntitySortPopover', () => ({ EntitySortPopover: () => null }));
vi.mock('./EntityGroupPopover', () => ({ EntityGroupPopover: () => null }));
vi.mock('./EntityViewTabs', () => ({ EntityViewTabs: () => <div>全部项目</div> }));
vi.mock('./SaveManagedEntityViewModal', () => ({ SaveManagedEntityViewModal: () => null }));
vi.mock('@/ui/ManagementSkeleton', () => ({ EntityViewToolbarSkeleton: () => <div>加载配置</div> }));

it('配置失败显示可重试错误，成功重试后才发布可用视图', async () => {
    localStorage.clear();
    const onChange = vi.fn();
    const onError = vi.fn();
    const metadata = {
        fields: [], schema: { entity: 'project', fieldGroups: [{ fields: [{
            key: 'name', label: '项目名称', capability: { columnable: true }, columnDisplay: { jsonPath: 'name' },
        }] }] },
    };
    api.metadata.mockRejectedValueOnce(new Error('网络异常')).mockResolvedValue(metadata);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><MemoryRouter>
        <LegacyEntityViewToolbar queryEntity="project" frontendEntity="projects"
            systemViews={[{ id: 'all', name: '全部', entity: 'projects', visibility: 'space', config: {} }]}
            defaultViewId="all" context={{ spaceId: 'test' }} variant="renewal"
            onChange={onChange} onRequestedViewErrorChange={onError} />
    </MemoryRouter></QueryClientProvider>);
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(onChange).not.toHaveBeenCalled();
    expect(onError).toHaveBeenLastCalledWith(true);
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    await waitFor(() => expect(onChange).toHaveBeenCalled());
    expect(onChange.mock.lastCall?.[0].columns[0].key).toBe('name');
    expect(onError).toHaveBeenLastCalledWith(false);
    expect(screen.queryByRole('alert')).toBeNull();
    expect(api.metadata).toHaveBeenCalledTimes(2);
});
