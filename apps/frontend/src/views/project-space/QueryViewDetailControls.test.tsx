/** @file QueryViewDetailControls.test.tsx @module query-views @description 详情控件交互回归。 @owner hankin */
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { cleanup } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { QueryViewFixedItemsDialog } from './QueryViewFixedItemsDialog';
import { defaultViewSettings } from '@/api/queryViewManagementDefaults';
import type { QueryViewSettings } from '@/api/queryViewManagementApi';
import { QueryViewQuickFilters } from './QueryViewQuickFilters';
import { QueryViewSaveAsDialog } from './QueryViewSaveAsDialog';
import { QueryViewColumnMenu } from './QueryViewColumnMenu';
import { QueryViewDataTableHeader } from './QueryViewDataTableHeader';
import { RequirementScheduleCell } from '@/components/advanced-entity/RequirementScheduleCell';
import { useState } from 'react';
import { QueryViewColumnConfigHeader } from './QueryViewColumnConfigHeader';
import { buildQueryEntitySearchRequest } from './requirementManagementQueryAdapter';
import type { EntityColumnConfig } from '@/components/advanced-entity/advancedEntityTypes';
import { QueryViewDescription } from './QueryViewDescription';
import { applySavedViewDescription } from './queryViewManagementModel';
import { patchQueryView, type QueryViewPatchPayload } from '@/api/queryPlatformApi';
vi.mock('@gate/gate-ui', async () => {
    const { MockModal } = await import('@/ui/test/gateUiMocks');
    const { forwardRef } = await import('react');
    return {
        Modal: MockModal,
        Divider: () => <hr />,
        Tooltip: ({ children }: { children: React.ReactNode }) => <>{children}</>,
        showNotification: vi.fn(),
        Checkbox: ({ label, size: _size, ...props }: React.InputHTMLAttributes<HTMLInputElement> & { label?: string }) => <label><input type="checkbox" {...props} />{label}</label>,
        Input: forwardRef<HTMLInputElement, React.InputHTMLAttributes<HTMLInputElement>>((props, ref) => <input ref={ref} {...props} />),
        NumberInput: ({ value, onChange }: { value: number; onChange: (value: number) => void }) => <input aria-label="列宽" type="number" value={value} onChange={(e) => onChange(Number(e.target.value))} />,
        Button: ({ children, htmlType, loading: _loading, radius: _radius, type: _type, ...props }: React.ButtonHTMLAttributes<HTMLButtonElement> & { htmlType?: 'submit'; loading?: boolean; radius?: number }) => <button {...props} type={htmlType ?? 'button'}>{children}</button>,
    };
});
vi.mock('@/ui', async () => ({ ...(await import('@/ui/PopupMenu')), DangerConfirmDialog: ({ open, onConfirm, loading }: { open: boolean; onConfirm: () => void; loading: boolean }) => open ? <button disabled={loading} onClick={onConfirm}>确认删除快捷筛选</button> : null, SectionLoading: () => <span>加载中</span>, ...(await import('@/ui/SearchInput')) }));
const quickApi = vi.hoisted(() => ({ patchView: vi.fn(), list: vi.fn(), search: vi.fn(), create: vi.fn(async () => ({ id: 'q1', name: '已完成' })), patch: vi.fn(), duplicate: vi.fn(), remove: vi.fn() }));
vi.mock('@/api/queryPlatformApi', () => ({ patchQueryView: quickApi.patchView, searchQueryPlatform: quickApi.search, fetchQueryViewQuickFilters: quickApi.list, createQueryViewQuickFilter: quickApi.create, deleteQueryViewQuickFilter: quickApi.remove, patchQueryViewQuickFilter: quickApi.patch, duplicateQueryViewQuickFilter: quickApi.duplicate }));
vi.mock('@/components/advanced-entity/AdvancedFilterBuilder', () => ({ AdvancedFilterBuilder: ({ onChange }: { onChange: (filter: unknown) => void }) => <><button onClick={() => onChange({ type: 'group', logic: 'and', children: [{ type: 'condition', field: 'status', op: 'eq', value: 'done' }] })}>选择已完成</button><button onClick={() => onChange({ type: 'group', logic: 'or', children: [{ type: 'condition', field: 'status', op: 'eq', value: 'done' }, { type: 'condition', field: 'status', op: 'eq', value: '' }] })}>添加未完成条件</button></> }));
afterEach(cleanup);
it('description saves on blur, Escape cancels, and failures retain the text for retry', async () => {
    const save = vi.fn<(value: string) => Promise<void>>().mockResolvedValue(undefined);
    function Harness() {
        const [value, setValue] = useState('原描述');
        return <QueryViewDescription value={value} editable saving={false} onSave={async next => { await save(next); setValue(next); }} />;
    }
    render(<Harness />);
    fireEvent.click(screen.getByRole('button', { name: '编辑视图描述' }));
    fireEvent.change(screen.getByRole('textbox', { name: '视图描述' }), { target: { value: '取消内容' } });
    fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Escape' });
    expect(save).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '编辑视图描述' }));
    fireEvent.change(screen.getByRole('textbox'), { target: { value: '新描述' } });
    fireEvent.blur(screen.getByRole('textbox'));
    await screen.findByRole('button', { name: '编辑视图描述' });
    expect(save).toHaveBeenCalledExactlyOnceWith('新描述');
    save.mockRejectedValueOnce(new Error('offline'));
    fireEvent.click(screen.getByRole('button', { name: '编辑视图描述' }));
    fireEvent.change(screen.getByRole('textbox'), { target: { value: '重试内容' } });
    fireEvent.blur(screen.getByRole('textbox'));
    await screen.findByRole('alert');
    expect((screen.getByRole('textbox') as HTMLInputElement).value).toBe('重试内容');
    fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Enter' });
    await screen.findByRole('button', { name: '编辑视图描述' });
    expect(save).toHaveBeenLastCalledWith('重试内容');
    fireEvent.click(screen.getByRole('button', { name: '编辑视图描述' }));
    fireEvent.change(screen.getByRole('textbox'), { target: { value: '' } });
    fireEvent.blur(screen.getByRole('textbox'));
    await screen.findByRole('button', { name: '编辑视图描述' });
    expect(save).toHaveBeenLastCalledWith('');
});
it('consecutive description saves use the returned revision and preserve unsaved appearance', async () => {
    let revision = 7;
    quickApi.patchView.mockReset();
    quickApi.patchView.mockImplementation(async (_id: string, payload: QueryViewPatchPayload) => {
        if (payload.management?.revision !== revision) throw new Error('视图已被其他人修改，请刷新后重试');
        revision += 1;
        return { management: { ...payload.management, revision } };
    });
    function Harness() {
        const [saved, setSaved] = useState({ ...defaultViewSettings(), description: '原描述', revision: 7 });
        const [draft, setDraft] = useState<QueryViewSettings>({ ...saved, color: 'priority', columnWidths: { title: 420 } });
        return <><QueryViewDescription value={draft.description} editable saving={false} onSave={async description => {
            const updated = await patchQueryView('view-a', { management: { ...saved, description } }, { skipErrorToast: true });
            setSaved(current => applySavedViewDescription(current, updated.management!));
            setDraft(current => applySavedViewDescription(current, updated.management!));
        }} /><output aria-label="本地配置">{JSON.stringify(draft)}</output></>;
    }
    render(<Harness />);
    for (const description of ['第一次', '第二次', '']) {
        fireEvent.click(screen.getByRole('button', { name: '编辑视图描述' }));
        fireEvent.change(screen.getByRole('textbox', { name: '视图描述' }), { target: { value: description } });
        fireEvent.blur(screen.getByRole('textbox'));
        await screen.findByRole('button', { name: '编辑视图描述' });
        expect(screen.queryByRole('alert')).toBeNull();
    }
    expect(quickApi.patchView.mock.calls.map(call => call[1].management.revision)).toEqual([7, 8, 9]);
    for (const call of quickApi.patchView.mock.calls) {
        expect(call[1].management).toMatchObject({ color: 'none', columnWidths: {} });
        expect(call[2]).toEqual({ skipErrorToast: true });
    }
    expect(JSON.parse(screen.getByLabelText('本地配置').textContent!)).toMatchObject({
        description: '', revision: 10, color: 'priority', columnWidths: { title: 420 },
    });
});
it('description cannot enter editing without permissions or during saving', () => {
    const onSave = vi.fn();
    const { rerender } = render(<QueryViewDescription value="原描述" editable={false} saving={false} onSave={onSave} />);
    fireEvent.click(screen.getByRole('button', { name: '原描述' }));
    expect(screen.queryByRole('textbox')).toBeNull();
    rerender(<QueryViewDescription value="原描述" editable saving onSave={onSave} />);
    fireEvent.click(screen.getByRole('button', { name: '原描述' }));
    expect(screen.queryByRole('textbox')).toBeNull();
    expect(onSave).not.toHaveBeenCalled();
});
it('renders all schedule nodes with the production layout and no inner scrolling viewport', () => {
    const schedules = [
        { requirementNodeId: 'design', nodeTitle: '需求方案设计', users: [] },
        { requirementNodeId: 'acceptance', nodeTitle: '需求验收', users: [] },
    ];
    const { container } = render(<RequirementScheduleCell schedules={schedules} />);
    expect(screen.queryByRole('region')).toBeNull();
    expect(screen.getByText('需求方案设计')).toBeTruthy();
    expect(screen.getByText('需求验收')).toBeTruthy();
    expect(container.querySelector('[style*="max-height"]')).toBeNull();
    expect(container.querySelectorAll('.grid')).toHaveLength(2);
});
it('save-as exposes only a name and prevents blank names or repeated submits', () => {
    const onSubmit = vi.fn();
    const props = { open: true, initialName: '当前视图 副本', submitting: false, onCancel: vi.fn(), onSubmit };
    const { rerender } = render(<QueryViewSaveAsDialog {...props} />);
    expect(screen.getAllByRole('textbox')).toHaveLength(1);
    const input = screen.getByRole('textbox', { name: '视图名称' });
    fireEvent.change(input, { target: { value: '  新副本  ' } });
    fireEvent.click(screen.getByRole('button', { name: '确定' }));
    expect(onSubmit).toHaveBeenCalledWith('新副本');
    fireEvent.change(input, { target: { value: '   ' } });
    expect(screen.getByRole('button', { name: '确定' }).hasAttribute('disabled')).toBe(true);
    rerender(<QueryViewSaveAsDialog {...props} submitting />);
    expect(screen.getByRole('button', { name: '取消' }).hasAttribute('disabled')).toBe(true);
});
it('restoring a column removes its overrides rather than hardcoding a width', async () => {
    const onCommand = vi.fn();
    render(<QueryViewColumnMenu columnKey="title" label="自定义名称" width={180} defaultWidth={340} config={{ order: ['title'], visible: ['title'], widths: { title: 180 } }} columns={[{ key: 'title', label: '需求' }]} grouped={false} required onCommand={onCommand} />);
    const trigger = screen.getByRole('button', { name: '自定义名称列菜单' });
    const menu = trigger.closest('[data-open]')!;
    expect(menu.getAttribute('data-open')).toBe('false');
    fireEvent.click(trigger);
    expect(menu.getAttribute('data-open')).toBe('true');
    fireEvent.click(await screen.findByRole('button', { name: '编辑列' }));
    expect(menu.getAttribute('data-open')).toBe('false');
    fireEvent.click(await screen.findByRole('button', { name: '恢复默认' }));
    expect(onCommand).toHaveBeenCalledWith({ type: 'reset', key: 'title' });
});
it('shows sorting and the freeze boundary in ordinary and nested headers', () => {
    const props = { label: '需求', columnKey: 'title', width: 340, sortDirection: 'asc' as const, frozen: true, onColumnResize: vi.fn() };
    const { rerender } = render(<QueryViewDataTableHeader {...props} />);
    expect(screen.getByLabelText('升序排序')).toBeTruthy();
    expect(screen.getByLabelText('已冻结至此列')).toBeTruthy();
    rerender(<QueryViewDataTableHeader {...props} nested sortDirection="desc" />);
    expect(screen.getByLabelText('降序排序')).toBeTruthy();
});

it('omits All and creates a quick filter from selected values without a custom name', async () => {
    Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', { configurable: true, value: vi.fn() });
    quickApi.list.mockResolvedValue([]);
    quickApi.create.mockImplementationOnce(async () => { const created = { id: 'q1', name: '已完成' }; quickApi.list.mockResolvedValue([created]); return created; });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const onSelectionChange = vi.fn();
    render(<QueryClientProvider client={client}><QueryViewQuickFilters viewId="test" canWrite fields={[{ key: 'status', label: '状态', type: 'enum', operators: ['eq'], options: [{ value: 'done', label: '已完成' }] }]} onSelectionChange={onSelectionChange} /></QueryClientProvider>);
    expect(screen.queryByRole('tab', { name: '全部' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '新建快捷筛选' }));
    const save = await screen.findByRole('button', { name: '保存快捷筛选' });
    expect(save.hasAttribute('disabled')).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '选择已完成' }));
    fireEvent.click(save);
    const tab = await screen.findByRole('button', { name: '已完成' });
    expect(tab.getAttribute('aria-pressed')).toBe('true');
    expect(quickApi.create).toHaveBeenCalledWith('test', expect.objectContaining({ name: '已完成' }));
    expect(screen.queryByRole('button', { name: '删除快捷筛选：已完成' })).toBeNull();
    expect(screen.getByRole('button', { name: '更多快捷筛选操作：已完成' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: /更多操作/ })).toBeNull();
    const renamed = { id: 'q1', name: '新名称' };
    quickApi.patch.mockImplementationOnce(async () => {
        quickApi.list.mockResolvedValue([renamed]);
        return renamed;
    });
    fireEvent.click(screen.getByRole('button', { name: '更多快捷筛选操作：已完成' }));
    fireEvent.click(await screen.findByRole('button', { name: '编辑' }));
    const name = screen.getByRole('textbox', { name: '快捷筛选名称' }) as HTMLInputElement;
    expect(name.value).toBe('已完成');
    fireEvent.change(name, { target: { value: renamed.name } });
    fireEvent.click(screen.getByRole('button', { name: '保存快捷筛选' }));
    expect((await screen.findByRole('button', { name: renamed.name })).getAttribute('aria-pressed')).toBe('true');
    expect(quickApi.patch).toHaveBeenCalledWith('test', 'q1', { name: renamed.name });
    expect(onSelectionChange).toHaveBeenLastCalledWith(renamed);
});

it('creates two separate quick filters for the same view and restores both on reopening', async () => {
    Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', { configurable: true, value: vi.fn() });
    const first = { id: 'quick-first', name: '第一条' };
    const second = { id: 'quick-second', name: '第二条' };
    quickApi.list.mockResolvedValue([]);
    quickApi.create.mockClear();
    quickApi.create.mockImplementationOnce(async () => {
        quickApi.list.mockResolvedValue([first]);
        return first;
    }).mockImplementationOnce(async () => {
        quickApi.list.mockResolvedValue([first, second]);
        return second;
    });
    const onSelectionChange = vi.fn();
    const renderView = () => render(<QueryClientProvider client={new QueryClient()}>
        <QueryViewQuickFilters viewId="repeated-create" canWrite
            fields={[{ key: 'status', label: '状态', type: 'enum', operators: ['eq'] }]}
            onSelectionChange={onSelectionChange} />
    </QueryClientProvider>);
    const { unmount } = renderView();

    for (const item of [first, second]) {
        const create = screen.getByRole('button', { name: '新建快捷筛选' });
        expect(create.textContent).toBe('新建快捷筛选');
        fireEvent.click(create);
        const name = await screen.findByRole('textbox', { name: '快捷筛选名称' });
        const save = screen.getByRole('button', { name: '保存快捷筛选' });
        expect(name).toHaveProperty('value', '');
        expect(save.hasAttribute('disabled')).toBe(true);
        fireEvent.change(name, { target: { value: item.name } });
        fireEvent.click(screen.getByRole('button', { name: '选择已完成' }));
        fireEvent.click(save);
        await screen.findByRole('button', { name: item.name, pressed: true });
    }

    expect(quickApi.create).toHaveBeenCalledTimes(2);
    expect(quickApi.create).toHaveBeenNthCalledWith(1, 'repeated-create', expect.objectContaining({ name: first.name }));
    expect(quickApi.create).toHaveBeenNthCalledWith(2, 'repeated-create', expect.objectContaining({ name: second.name }));
    expect(screen.getByRole('button', { name: first.name, pressed: false })).toBeTruthy();
    expect(screen.getByRole('button', { name: second.name, pressed: true })).toBeTruthy();
    unmount();

    renderView();
    fireEvent.click(await screen.findByRole('button', { name: first.name, pressed: false }));
    fireEvent.click(screen.getByRole('button', { name: second.name, pressed: false }));
    expect(screen.getByRole('button', { name: first.name, pressed: false })).toBeTruthy();
    expect(onSelectionChange).toHaveBeenLastCalledWith(second);
});

it('updates the conditions of a historical filter without changing its position or combine logic', async () => {
    const historical = { id: 'legacy', name: '历史筛选', combineLogic: 'OR', filter: { logic: 'AND', children: [{ field: 'status', operator: 'equals', value: 'pending' }] } };
    const other = { ...historical, id: 'other', name: '另一筛选' };
    quickApi.list.mockResolvedValue([historical, other]);
    quickApi.patch.mockImplementationOnce(async (_viewId, _id, payload) => {
        const updated = { ...historical, ...payload };
        quickApi.list.mockResolvedValue([updated, other]);
        return updated;
    });
    const client = new QueryClient();
    const onSelectionChange = vi.fn();
    render(<QueryClientProvider client={client}><QueryViewQuickFilters viewId="legacy-view" canWrite fields={[{ key: 'status', label: '状态', type: 'enum', operators: ['eq'], options: [{ value: 'done', label: '已完成' }] }]} onSelectionChange={onSelectionChange} /></QueryClientProvider>);
    fireEvent.click(await screen.findByRole('button', { name: '更多快捷筛选操作：历史筛选' }));
    fireEvent.click(await screen.findByRole('button', { name: '编辑' }));
    fireEvent.click(screen.getByRole('button', { name: '选择已完成' }));
    fireEvent.click(screen.getByRole('button', { name: '保存快捷筛选' }));
    await waitFor(() => expect(screen.queryByRole('button', { name: '保存快捷筛选' })).toBeNull());
    expect(quickApi.patch).toHaveBeenCalledWith('legacy-view', 'legacy', expect.objectContaining({
        name: historical.name,
        combineLogic: 'OR',
        filter: { field: 'status', operator: 'equals', value: 'done' },
    }));
    expect(within(screen.getByRole('group', { name: '快捷筛选列表' })).getAllByRole('button', { pressed: false }).map(chip => chip.textContent)).toEqual(['历史筛选', '另一筛选']);
    expect(onSelectionChange).toHaveBeenLastCalledWith(undefined);
});

it('fixed candidates keep source scope and add only selected items outside existing membership', async () => {
    const onAdd = vi.fn();
    quickApi.search.mockResolvedValue({ items: [{ id: 'old', title: '已添加需求', requirement_no: 'REQ-1' }, { id: 'new', summary: '', title: '待添加需求', requirement_no: 'REQ-2', status_text: '开发中' }], pagination: { total: 2, pageSize: 20, hasMore: false } });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><QueryViewFixedItemsDialog entity="requirement" spaceIds={['source-space']} settings={{ ...defaultViewSettings(), viewType: 'fixed', itemIds: ['old'] }} saving={false} onClose={vi.fn()} onAdd={onAdd} /></QueryClientProvider>);
    const candidate = await screen.findByRole('checkbox', { name: 'REQ-2 待添加需求' });
    expect(screen.queryByRole('checkbox', { name: /已添加需求/ })).toBeNull();
    expect(quickApi.search).toHaveBeenCalledWith(expect.objectContaining({ entity: 'requirement', spaceIds: ['source-space'] }));
    expect(screen.getByText('开发中')).toBeTruthy();
    expect(screen.getByText('待添加需求')).toBeTruthy();
    fireEvent.click(candidate);
    expect(screen.getByText('已选 1 项')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '添加' }));
    expect(onAdd).toHaveBeenCalledWith(['new']);
});

it('locks fixed-view candidate selection and submission while saving', async () => {
    quickApi.search.mockResolvedValue({ items: [{ id: 'pending', title: '保存中的需求', summary: '这是摘要', requirement_no: 'REQ-3', status: 'completed' }], pagination: { hasMore: false } });
    const onAdd = vi.fn();
    const onClose = vi.fn();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><QueryViewFixedItemsDialog entity="requirement" spaceIds={['source-space']} settings={defaultViewSettings()} saving onClose={onClose} onAdd={onAdd} /></QueryClientProvider>);
    const checkbox = await screen.findByRole('checkbox', { name: 'REQ-3 保存中的需求' });
    expect((checkbox as HTMLInputElement).disabled).toBe(true);
    expect(screen.queryByText('这是摘要')).toBeNull();
    expect(screen.getByText('已完成')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '添加' }));
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    fireEvent.click(screen.getByTestId('gate-modal-close'));
    expect(onAdd).not.toHaveBeenCalled();
    expect(onClose).not.toHaveBeenCalled();
});


it('quick-filter save blocks a partially completed OR group and cancel discards the draft', async () => {
    quickApi.list.mockResolvedValue([]);
    quickApi.create.mockClear();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const fields = [{ key: 'status', label: '状态', type: 'enum' as const, operators: ['eq' as const] }];
    render(<QueryClientProvider client={client}><QueryViewQuickFilters viewId="stage8" fields={fields} canWrite onSelectionChange={vi.fn()} /></QueryClientProvider>);
    fireEvent.click(screen.getByRole('button', { name: '新建快捷筛选' }));
    fireEvent.click(screen.getByRole('button', { name: '添加未完成条件' }));
    expect(screen.getByRole('button', { name: '保存快捷筛选' }).hasAttribute('disabled')).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '保存快捷筛选' }));
    expect(quickApi.create).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    fireEvent.click(screen.getByRole('button', { name: '新建快捷筛选' }));
    expect(screen.getByRole('button', { name: '保存快捷筛选' }).hasAttribute('disabled')).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '选择已完成' }));
    expect(screen.getByRole('button', { name: '保存快捷筛选' }).hasAttribute('disabled')).toBe(false);
});

it('column configuration preserves its DOM, focus and scroll during consecutive visibility changes', async () => {
    function Harness() {
        const [value, setValue] = useState<EntityColumnConfig>({ order: ['title', 'summary', 'status'], visible: ['title'], widths: {} });
        return <><table><thead><tr><th>需求</th><th><QueryViewColumnConfigHeader columns={[{ key: 'title', label: '需求名称' }, { key: 'summary', label: '摘要' }, { key: 'status', label: '需求状态' }]} value={value} onChange={setValue} /></th></tr></thead></table><output aria-label="已应用显示列">{value.visible.join(',')}</output></>;
    }
    render(<Harness />);
    const trigger = screen.getByRole('button', { name: '列配置' });
    const headers = screen.getAllByRole('columnheader');
    expect(trigger.closest('th')).toBe(headers[headers.length - 1]);
    expect(trigger.textContent).toBe('');
    expect(trigger.querySelector('.tabler-icon-plus')).toBeTruthy();
    fireEvent.click(trigger);
    const summary = await screen.findByRole('checkbox', { name: '摘要' }) as HTMLInputElement;
    const list = summary.closest('.requirement-column-list') as HTMLElement;
    list.scrollTop = 80;
    summary.focus();
    fireEvent.click(summary);
    expect(screen.getByRole('checkbox', { name: '摘要' })).toBe(summary);
    expect(summary.checked).toBe(true);
    expect(document.activeElement).toBe(summary);
    expect(list.scrollTop).toBe(80);
    fireEvent.click(screen.getByRole('checkbox', { name: '需求状态' }));
    expect(screen.getByRole('status', { name: '已应用显示列' }).textContent).toBe('title');
    fireEvent.click(screen.getByRole('checkbox', { name: '摘要' }));
    expect(screen.getByRole('status', { name: '已应用显示列' }).textContent).toBe('title');
    expect(screen.getByText('已选 2 / 3 列')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    expect(screen.getByRole('status', { name: '已应用显示列' }).textContent).toBe('title,status');
});

it('display column changes keep the row request and grouped reset identity unchanged', () => {
    const request = (columns: EntityColumnConfig) => buildQueryEntitySearchRequest('requirement', {
        config: { columns, groupBy: ['status'] },
        groupMode: 'combination', page: 3, pageSize: 20, spaceIds: ['s'],
    }, []).request;
    const before = request({ order: ['title', 'summary'], visible: ['title'], widths: {} });
    const after = request({ order: ['summary', 'title'], visible: ['title', 'summary'], widths: { summary: 200 } });
    expect(after).toEqual(before);
    expect(after.page).toBe(3);
    expect(JSON.stringify(['view', 'user', after, ['status']])).toBe(JSON.stringify(['view', 'user', before, ['status']]));
});

it('removes the quick filter row when a read-only view has no quick filters', async () => {
    quickApi.list.mockResolvedValue([]);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><QueryViewQuickFilters viewId="read-only-empty" canWrite={false} fields={[]} onSelectionChange={vi.fn()} /></QueryClientProvider>);
    expect(screen.getByRole('group', { name: '快捷筛选列表' })).toBeTruthy();
    await waitFor(() => expect(screen.queryByRole('group', { name: '快捷筛选列表' })).toBeNull());
    expect(screen.queryByRole('button', { name: '新建快捷筛选' })).toBeNull();
});

it.each([false, true])('toggles quick filters off to restore all base results without an All tab (writable=%s)', async canWrite => {
    Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', { configurable: true, value: vi.fn() });
    const items = [{ id: 'quick-a', name: '进行中' }, { id: 'quick-b', name: '已完成' }];
    quickApi.list.mockResolvedValue(items);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const onSelectionChange = vi.fn();
    render(<QueryClientProvider client={client}><QueryViewQuickFilters viewId="toggle-test" canWrite={canWrite} fields={[]} onSelectionChange={onSelectionChange} /></QueryClientProvider>);
    const first = await screen.findByRole('button', { name: '进行中' });
    if (!canWrite) {
        expect(screen.queryByRole('button', { name: '新建快捷筛选' })).toBeNull();
        expect(screen.queryByRole('button', { name: /更多快捷筛选操作/ })).toBeNull();
    }
    if (canWrite) {
        const more = screen.getByRole('button', { name: '更多快捷筛选操作：进行中' });
        expect(more.querySelector('.tabler-icon-dots-vertical')).not.toBeNull();
        fireEvent.click(more);
        await screen.findByText('复制');
        expect(onSelectionChange).toHaveBeenLastCalledWith(undefined);
        fireEvent.keyDown(more, { key: 'Escape' });
    }
    const second = screen.getByRole('button', { name: '已完成' });
    expect(screen.queryByRole('tab', { name: '全部' })).toBeNull();
    expect(within(screen.getByRole('group', { name: '快捷筛选列表' })).getAllByRole('button', { pressed: false }).every(tab => tab.getAttribute('aria-pressed') === 'false')).toBe(true);
    fireEvent.click(first);
    expect(first.getAttribute('aria-pressed')).toBe('true');
    expect(first.parentElement?.getAttribute('data-active')).toBe('true');
    expect(first.querySelector('.tabler-icon-check')).not.toBeNull();
    expect(onSelectionChange).toHaveBeenLastCalledWith(items[0]);
    fireEvent.click(second);
    expect(first.getAttribute('aria-pressed')).toBe('false');
    expect(first.parentElement?.getAttribute('data-active')).toBe('false');
    expect(second.getAttribute('aria-pressed')).toBe('true');
    expect(onSelectionChange).toHaveBeenLastCalledWith(items[1]);
    fireEvent.click(second);
    expect(onSelectionChange).toHaveBeenLastCalledWith(undefined);
    expect(within(screen.getByRole('group', { name: '快捷筛选列表' })).getAllByRole('button', { pressed: false }).every(tab => tab.getAttribute('aria-pressed') === 'false')).toBe(true);
    fireEvent.click(first);
    expect(onSelectionChange).toHaveBeenLastCalledWith(items[0]);
});

it('preserves schedule widths above 480px and constrains edits to its own limits', async () => {
    const onCommand = vi.fn();
    render(<QueryViewColumnMenu columnKey="node_schedules" label="需求排期" width={560} defaultWidth={560} minWidth={560} maxWidth={960}
        config={{ order: ['node_schedules'], visible: ['node_schedules'], widths: {} }} columns={[{ key: 'node_schedules', label: '需求排期' }]}
        grouped={false} required={false} onCommand={onCommand} />);
    fireEvent.click(screen.getByRole('button', { name: '需求排期列菜单' }));
    fireEvent.click(await screen.findByRole('button', { name: '编辑列' }));
    expect(screen.getByText('列宽（560–960px）')).toBeTruthy();
    fireEvent.change(screen.getByRole('spinbutton', { name: '列宽' }), { target: { value: '720' } });
    fireEvent.click(screen.getByRole('button', { name: '确定' }));
    expect(onCommand).toHaveBeenLastCalledWith({ type: 'edit', key: 'node_schedules', name: '需求排期', width: 720 });
    fireEvent.click(screen.getByRole('button', { name: '需求排期列菜单' }));
    fireEvent.click(await screen.findByRole('button', { name: '编辑列' }));
    fireEvent.change(screen.getByRole('spinbutton', { name: '列宽' }), { target: { value: '1200' } });
    fireEvent.click(screen.getByRole('button', { name: '确定' }));
    expect(onCommand).toHaveBeenLastCalledWith({ type: 'edit', key: 'node_schedules', name: '需求排期', width: 960 });
});
it('save-as can anchor to the toolbar and retains the copy contract', () => {
    const onSubmit = vi.fn();
    render(<QueryViewSaveAsDialog open initialName="副本" submitting={false} onCancel={vi.fn()} onSubmit={onSubmit} trigger={<button>另存为</button>} />);
    expect(screen.getByRole('dialog', { name: '另存为新视图' }).className).toContain('save-view-panel');
    expect(screen.getAllByRole('textbox')).toHaveLength(1);
    fireEvent.click(screen.getByRole('button', { name: '确定' }));
    expect(onSubmit).toHaveBeenCalledWith('副本');
});

it('quick-filter edit preserves OR combination, updates the active selection, and supports copying', async () => {
    Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', { configurable: true, value: vi.fn() });
    const original = { id: 'q-edit', name: '原快捷筛选', combineLogic: 'OR', filter: { logic: 'AND', children: [{ field: 'status', operator: 'equals', value: 'done' }] } };
    quickApi.list.mockResolvedValue([original]);
    quickApi.patch.mockImplementationOnce(async (_view, _id, payload) => {
        const updated = { ...original, ...payload }; quickApi.list.mockResolvedValue([updated]); return updated;
    });
    quickApi.duplicate.mockImplementationOnce(async () => {
        const copy = { ...original, id: 'q-copy', name: '原快捷筛选 副本' };
        quickApi.list.mockResolvedValue([{ ...original, name: '改名' }, copy]); return copy;
    });
    const onSelectionChange = vi.fn();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><QueryViewQuickFilters viewId="edit-view" canWrite
        fields={[{ key: 'status', label: '状态', type: 'enum', operators: ['eq'] }]} onSelectionChange={onSelectionChange} /></QueryClientProvider>);
    fireEvent.click(await screen.findByRole('button', { name: '原快捷筛选' }));
    fireEvent.click(screen.getByRole('button', { name: '更多快捷筛选操作：原快捷筛选' }));
    fireEvent.click(await screen.findByRole('button', { name: '编辑' }));
    fireEvent.change(screen.getByRole('textbox', { name: '快捷筛选名称' }), { target: { value: '改名' } });
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('textbox', { name: '快捷筛选名称' })));
    fireEvent.click(screen.getByRole('button', { name: '保存快捷筛选' }));
    await screen.findByRole('button', { name: '改名' });
    expect(quickApi.patch).toHaveBeenCalledWith('edit-view', 'q-edit', { name: '改名' });
    expect(onSelectionChange).toHaveBeenLastCalledWith(expect.objectContaining({ name: '改名', id: 'q-edit' }));
    fireEvent.click(screen.getByRole('button', { name: '更多快捷筛选操作：改名' }));
    fireEvent.click(await screen.findByRole('button', { name: '复制' }));
    await screen.findByRole('button', { name: '原快捷筛选 副本' });
    expect(quickApi.duplicate).toHaveBeenCalledWith('edit-view', 'q-edit');
});

it('failed quick-filter saves preserve the name and conditions; confirmed deletion clears active selection', async () => {
    const item = { id: 'delete-q', name: '待处理', combineLogic: 'AND', filter: { logic: 'AND', children: [{ field: 'status', operator: 'equals', value: 'done' }] } };
    quickApi.list.mockResolvedValue([item]);
    quickApi.patch.mockRejectedValueOnce(new Error('模拟保存失败'));
    quickApi.remove.mockImplementationOnce(async () => { quickApi.list.mockResolvedValue([]); });
    const onSelectionChange = vi.fn();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><QueryViewQuickFilters viewId="failure-view" canWrite
        fields={[{ key: 'status', label: '状态', type: 'enum', operators: ['eq'] }]} onSelectionChange={onSelectionChange} /></QueryClientProvider>);
    fireEvent.click(await screen.findByRole('button', { name: '待处理' }));
    fireEvent.click(screen.getByRole('button', { name: '更多快捷筛选操作：待处理' }));
    fireEvent.click(await screen.findByRole('button', { name: '编辑' }));
    fireEvent.change(screen.getByRole('textbox', { name: '快捷筛选名称' }), { target: { value: '保留输入' } });
    fireEvent.click(screen.getByRole('button', { name: '选择已完成' }));
    fireEvent.click(screen.getByRole('button', { name: '保存快捷筛选' }));
    await waitFor(() => expect(quickApi.patch).toHaveBeenCalledWith('failure-view', 'delete-q', expect.objectContaining({ name: '保留输入' })));
    await waitFor(() => expect(screen.getByRole('button', { name: '保存快捷筛选' }).hasAttribute('disabled')).toBe(false));
    expect(screen.getByRole('textbox', { name: '快捷筛选名称' })).toHaveProperty('value', '保留输入');
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    fireEvent.click(screen.getByRole('button', { name: '更多快捷筛选操作：待处理' }));
    fireEvent.click(await screen.findByRole('button', { name: '删除' }));
    expect(quickApi.remove).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '确认删除快捷筛选' }));
    await waitFor(() => expect(screen.queryByRole('button', { name: '待处理' })).toBeNull());
    expect(quickApi.remove).toHaveBeenCalledWith('failure-view', 'delete-q');
    expect(onSelectionChange).toHaveBeenLastCalledWith(undefined);
});
