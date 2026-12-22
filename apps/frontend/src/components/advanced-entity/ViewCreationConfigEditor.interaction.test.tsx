import { useState } from 'react';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { ThemeProvider } from '@gate/gate-ui';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { SaveEntityViewModal } from './SaveEntityViewModal';
import { ViewCreationConfigEditor } from './ViewCreationConfigEditor';
import { QueryViewToolbarActions } from '@/views/project-space/QueryViewToolbarActions';
import type { EntityKind, EntityViewConfig } from './advancedEntityTypes';

vi.unmock('@gate/popover');
vi.mock('@gate/gate-ui', async (original) => ({ ...await original<object>(), showNotification: vi.fn() }));
vi.mock('./AdvancedFilterPopover', () => ({ AdvancedFilterPopover: () => null }));
vi.mock('@/views/project-space/QueryViewAppearancePopover', () => ({ QueryViewAppearancePopover: () => null }));
vi.mock('@/views/project-space/QueryViewSharePopover', () => ({ QueryViewSharePopover: () => <button>分享</button> }));
vi.mock('@/views/project-space/requirementManagementQueryAdapter', () => ({
    loadViewQueryMetadata: async () => ({ fields: [
        { key: 'created_at', label: '创建时间', type: 'date', operators: [], sortable: true },
        { key: 'title', label: '需求名称', type: 'text', operators: [], sortable: true },
        { key: 'status', label: '需求状态', type: 'enum', operators: [], sortable: true, groupable: true },
        { key: 'view_bug__status', label: '状态', type: 'enum', operators: [], sortable: true, groupable: true },
    ] }), searchQueryUsers: vi.fn(), resolveQueryUsers: vi.fn(),
}));
const changed = vi.fn();
function Harness({ entity = 'requirements' }: { entity?: EntityKind }) {
    const [config, setConfig] = useState<EntityViewConfig>({ sort: [{ field: 'created_at', order: 'desc' }], groupBy: [] });
    return <ViewCreationConfigEditor entity={entity} spaceId="space" value={config} onChange={(next) => { changed(next); setConfig(next); }} />;
}
function mount(child: React.ReactNode) {
    return render(<ThemeProvider><QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{child}</QueryClientProvider></ThemeProvider>);
}
beforeEach(() => {
    changed.mockClear();
    HTMLElement.prototype.scrollIntoView = vi.fn();
    vi.stubGlobal('matchMedia', vi.fn((media: string) => ({ matches: false, media, addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn() })));
});
afterEach(() => vi.unstubAllGlobals());

it('reuses requirement sort drafts: unchanged apply closes, cancel discards, restore default requires apply', async () => {
    const user = userEvent.setup(); mount(<Harness />);
    await user.click(await screen.findByRole('button', { name: '排序 (1)' }));
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(changed).not.toHaveBeenCalled();
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await user.click(screen.getByRole('button', { name: '排序 (1)' }));
    await user.click(screen.getByRole('button', { name: '添加排序' }));
    expect(changed).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: '取消' }));
    await user.click(screen.getByRole('button', { name: '排序 (1)' }));
    expect(screen.getAllByRole('radiogroup')).toHaveLength(1);
    await user.click(screen.getByRole('radio', { name: '升序' }));
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(changed.mock.lastCall?.[0].sort).toEqual([{ field: 'created_at', order: 'asc' }]);
    await user.click(screen.getByRole('button', { name: '排序 (1)' }));
    await user.click(screen.getByRole('button', { name: '恢复默认' }));
    expect(changed).toHaveBeenCalledTimes(1);
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(changed.mock.lastCall?.[0].sort).toEqual([{ field: 'created_at', order: 'desc' }]);
});

it('reuses grouping field categories while retaining view source restrictions and apply semantics', async () => {
    const user = userEvent.setup(); mount(<Harness />);
    await user.click(await screen.findByRole('button', { name: '分组' }));
    await user.click(screen.getByRole('button', { name: '添加分组' }));
    await user.click(screen.getByRole('textbox', { name: '第 1 级分组字段' }));
    expect(await screen.findByRole('option', { name: '需求状态' })).toBeTruthy();
    expect(screen.queryByRole('option', { name: '状态' })).toBeNull();
    expect(screen.getByRole('tab', { name: '选择' })).toBeTruthy();
    await user.click(screen.getByRole('option', { name: '需求状态' }));
    expect(changed).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(changed.mock.lastCall?.[0].groupBy).toEqual(['status']);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    await user.click(screen.getByRole('button', { name: '分组 (1)' }));
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(changed).toHaveBeenCalledTimes(1);
});

it('places the single column configuration immediately before More', () => {
    mount(<QueryViewToolbarActions viewId="view" spaceId="space" visibility="personal" spaces="空间" dirty canWrite saving={false} refreshing={false} deleting={false}
        onRefresh={vi.fn()} onSaveAs={vi.fn()} onSave={vi.fn()} onReset={vi.fn()} menu={[]} columns={<button>列配置</button>} />);
    const actions = within(screen.getByLabelText('视图操作')).getAllByRole('button');
    expect(actions[actions.length - 2]?.textContent).toBe('列配置');
    expect(actions[actions.length - 1]?.getAttribute('aria-label')).toBe('更多视图操作');
    expect(screen.getAllByRole('button', { name: '列配置' })).toHaveLength(1);
});


it('closes nested grouping portals one level at a time without dismissing the new-view draft', async () => {
    const user = userEvent.setup();
    const cancel = vi.fn();
    mount(<SaveEntityViewModal open title="新建视图" initialName="保留草稿" onCancel={cancel} onSubmit={vi.fn()} collaboratorOptions={[]} dataConfiguration={<Harness />} />);
    await user.click(await screen.findByRole('button', { name: '分组' }));
    await user.click(screen.getByRole('button', { name: '添加分组' }));
    await user.click(screen.getByRole('textbox', { name: '第 1 级分组字段' }));
    expect(await screen.findByRole('option', { name: '需求状态' })).toBeTruthy();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('option', { name: '需求状态' })).toBeNull());
    expect(screen.getByRole('dialog', { name: '设置分组' })).toBeTruthy();
    expect(cancel).not.toHaveBeenCalled();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '设置分组' })).toBeNull());
    expect(cancel).not.toHaveBeenCalled();
    expect((screen.getByRole('textbox', { name: '视图名称' }) as HTMLInputElement).value).toBe('保留草稿');
});


it.each(['projects', 'bugs', 'tasks'] as const)('uses the same explicit draft flow for %s view creation', async (entity) => {
    const user = userEvent.setup(); mount(<Harness entity={entity} />);
    await user.click(await screen.findByRole('button', { name: '排序 (1)' }));
    await user.click(screen.getByRole('radio', { name: '升序' }));
    expect(changed).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: '取消' }));
    await user.click(screen.getByRole('button', { name: '排序 (1)' }));
    expect(screen.getByRole('radio', { name: '降序' }).getAttribute('aria-checked')).toBe('true');
    await user.click(screen.getByRole('button', { name: '恢复默认' }));
    expect(changed).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(changed.mock.lastCall?.[0].sort).toEqual([]);
    await user.click(screen.getByRole('button', { name: '分组' }));
    await user.click(screen.getByRole('button', { name: '添加分组' }));
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(screen.getByText('请选择分组字段')).toBeTruthy();
    expect(changed).toHaveBeenCalledTimes(1);
    await user.click(screen.getByRole('textbox', { name: '第 1 级分组字段' }));
    expect(await screen.findByRole('option', { name: '需求状态' })).toBeTruthy();
    expect(screen.queryByRole('option', { name: '状态' })).toBeNull();
    await user.keyboard('{Escape}');
    expect(screen.getByRole('dialog', { name: '设置分组' })).toBeTruthy();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '设置分组' })).toBeNull());
    expect(changed).toHaveBeenCalledTimes(1);
});
