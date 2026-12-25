import { FieldTypeSelect } from './FieldTypeSelect';
import { EntitySortPopover } from './EntitySortPopover';
/** @file viewManagementLatest.test.tsx @module query-views @description 新版目录层级与三级字段分组交互。 @owner hankin */
import { useState, type ReactNode } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { ViewCreationConfigEditor } from './ViewCreationConfigEditor';
import { useQueryViewTitle } from '@/views/project-space/useQueryViewTitle';
import { fireEvent, render, renderHook, screen, within, waitFor } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import userEvent from '@testing-library/user-event';
import { ViewFolderDialog } from './ViewFolderDialog';
import { QueryViewAppearancePopover } from '@/views/project-space/QueryViewAppearancePopover';
import type { QueryViewSettings } from '@/api/queryViewManagementApi';
import { EntityGroupPopover } from './EntityGroupPopover';
import { ViewFieldPicker, ViewFieldPickerContext } from './ViewFieldPicker';
import { AdvancedFilterBuilder } from './AdvancedFilterBuilder';
import { AdvancedFilterPopover } from './AdvancedFilterPopover';
import type { EntityFieldDef, FilterGroup } from './advancedEntityTypes';
import type { ViewManagementCatalog } from '@/api/queryViewManagementApi';
vi.mock('@/ui/DatePicker', () => {
    function Picker({ value, onChange, inputFormat }: { value?: Date | null; onChange: (value: Date | null) => void; inputFormat: string }) {
        return <input aria-label="筛选日期" data-format={inputFormat} value={value?.toISOString() ?? ''} onChange={(event) => onChange(event.target.value ? new Date(event.target.value) : null)} />;
    }
    function RangePicker({ value = [null, null], onChange, inputFormat }: { value?: [Date | null, Date | null]; onChange: (value: [Date | null, Date | null]) => void; inputFormat: string }) {
        return <div>{(['开始日期', '结束日期'] as const).map((name, index) => <input key={name} aria-label={name} data-format={inputFormat} value={value[index]?.toISOString() ?? ''} onChange={(event) => {
            const next = event.target.value ? new Date(event.target.value) : null;
            onChange(index === 0 ? [next, value[1]] : [value[0], next]);
        }} />)}</div>;
    }
    return { DatePickerDesktop: Picker, DateTimePickerDesktop: Picker, DateRangePickerDesktop: RangePicker, DateTimeRangePickerDesktop: RangePicker };
});
vi.mock('@/ui/Popover', () => ({ Popover: ({ opened, onOpenChange, content, children }: { opened: boolean; onOpenChange: (open: boolean) => void; content: ReactNode; children: ReactNode }) => <div><div onClick={() => onOpenChange(!opened)}>{children}</div>{opened ? content : null}</div> }));
vi.mock('@/ui', async () => ({ ...(await import('@/ui/PopupMenu')), ...(await import('@/ui/SearchInput')), UserSelect: ({ withinPortal, zIndex, dropdownPosition }: { withinPortal?: boolean; zIndex?: number; dropdownPosition?: string }) => <div data-testid="folder-user-select" data-portal={withinPortal} data-z-index={zIndex} data-position={dropdownPosition} /> }));
const parent = { id: 'root', spaceId: 's', businessId: 'business', parentId: '', name: '平台', canMaintain: true, canCreateChild: true };
const catalog: ViewManagementCatalog = { folders: [parent], businesses: [{ id: 'business', name: '平台' }, { id: 'available', name: '新业务线' }], favorites: [], canCreateRoot: true };
function renderFolder(ui: ReactNode) {
    return render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>);
}
it('new root ownership follows the page and can switch before submitting', () => {
    const onCreate = vi.fn();
    renderFolder(<ViewFolderDialog catalog={catalog} scope="space" submitting={false} onClose={vi.fn()} onCreate={onCreate} />);
    const ownership = screen.getByRole('combobox', { name: '文件夹归属' });
    expect((ownership as HTMLSelectElement).value).toBe('space');
    fireEvent.click(screen.getByRole('combobox', { name: '业务线' }));
    fireEvent.click(screen.getByRole('button', { name: '新业务线' }));
    fireEvent.change(ownership, { target: { value: 'personal' } });
    expect(screen.queryByRole('button', { name: '可访问人员说明' })).toBeNull();
    fireEvent.change(screen.getByRole('textbox', { name: '文件夹名称' }), { target: { value: '个人目录' } });
    fireEvent.click(screen.getByRole('button', { name: '确定' }));
    expect(onCreate).toHaveBeenCalledWith('', '个人目录', undefined, { scope: 'personal', readUserIds: [], writeUserIds: [] });
});
it('personal page defaults to personal and can create a space root when authorized', () => {
    const onCreate = vi.fn();
    renderFolder(<ViewFolderDialog catalog={catalog} scope="personal" submitting={false} onClose={vi.fn()} onCreate={onCreate} />);
    const ownership = screen.getByRole('combobox', { name: '文件夹归属' });
    expect((ownership as HTMLSelectElement).value).toBe('personal');
    fireEvent.change(ownership, { target: { value: 'space' } });
    expect(screen.queryByRole('button', { name: '可访问人员说明' })).toBeNull();
    fireEvent.click(screen.getByRole('combobox', { name: '业务线' }));
    fireEvent.click(screen.getByRole('button', { name: '新业务线' }));
    fireEvent.click(screen.getByRole('button', { name: '确定' }));
    expect(onCreate).toHaveBeenCalledWith('available', '新业务线', undefined, { scope: 'space' });
});
it('ordinary members only see personal ownership and admins see both for child folders', () => {
    const { unmount } = renderFolder(<ViewFolderDialog catalog={{ ...catalog, canCreateRoot: false }} scope="personal" submitting={false} onClose={vi.fn()} onCreate={vi.fn()} />);
    const ownership = screen.getByRole('combobox', { name: '文件夹归属' });
    expect(within(ownership).queryByRole('option', { name: '空间' })).toBeNull();
    expect((ownership as HTMLSelectElement).value).toBe('personal');
    unmount();
    renderFolder(<ViewFolderDialog catalog={catalog} parent={parent} submitting={false} onClose={vi.fn()} onCreate={vi.fn()} />);
    expect(within(screen.getByRole('combobox', { name: '文件夹归属' })).getAllByRole('option').map(option => option.textContent).filter(Boolean)).toEqual(['空间', '个人']);
});
it('space roots select one unused business and use its name', () => {
    const onCreate = vi.fn();
    renderFolder(<ViewFolderDialog catalog={catalog} submitting={false} onClose={vi.fn()} onCreate={onCreate} />);
    expect(screen.queryByRole('textbox', { name: '文件夹名称' })).toBeNull();
    expect(screen.getByRole('button', { name: '确定' }).hasAttribute('disabled')).toBe(true);
    expect(within(screen.getByRole('combobox', { name: '业务线' })).queryByRole('option', { name: '平台' })).toBeNull();
    fireEvent.click(screen.getByRole('combobox', { name: '业务线' }));
    fireEvent.click(screen.getByRole('button', { name: '新业务线' }));
    fireEvent.click(screen.getByRole('button', { name: '确定' }));
    expect(onCreate).toHaveBeenCalledWith('available', '新业务线', undefined, { scope: 'space' });
});
it('subfolders inherit their root permissions and never show separate grants', () => {
    const onCreate = vi.fn();
    renderFolder(<ViewFolderDialog catalog={catalog} parent={parent} submitting={false} onClose={vi.fn()} onCreate={onCreate} />);
    expect(screen.queryByRole('radio')).toBeNull();
    fireEvent.mouseEnter(screen.getByRole('button', { name: '上级文件夹说明' }));
    expect(screen.getByRole('tooltip').textContent).toBe('目录可见范围和管理权限继承一级文件夹「平台」，不能单独授权。');
    fireEvent.change(screen.getByRole('textbox', { name: '文件夹名称' }), { target: { value: '  晨会  ' } });
    fireEvent.click(screen.getByRole('button', { name: '确定' }));
    expect(onCreate).toHaveBeenCalledWith('business', '晨会', 'root', { scope: 'space' });
});
it('ordinary users can create a private personal root with no business', () => {
    const onCreate = vi.fn();
    renderFolder(<ViewFolderDialog catalog={{ ...catalog, canCreateRoot: false }} scope="personal" submitting={false} onClose={vi.fn()} onCreate={onCreate} />);
    expect(screen.queryByRole('button', { name: '可访问人员说明' })).toBeNull();
    fireEvent.change(screen.getByRole('textbox', { name: '文件夹名称' }), { target: { value: '我的目录' } });
    fireEvent.click(screen.getByRole('button', { name: '确定' }));
    expect(onCreate).toHaveBeenCalledWith('', '我的目录', undefined, { scope: 'personal', readUserIds: [], writeUserIds: [] });
});
it('blocks blank folder names and freezes fields and actions during submission', () => {
    const onCreate = vi.fn();
    const onClose = vi.fn();
    const { rerender } = renderFolder(<ViewFolderDialog catalog={catalog} parent={parent} submitting={false} onClose={onClose} onCreate={onCreate} />);
    fireEvent.change(screen.getByRole('textbox', { name: '文件夹名称' }), { target: { value: '   ' } });
    expect(screen.getByRole('button', { name: '确定' }).hasAttribute('disabled')).toBe(true);
    fireEvent.submit(screen.getByRole('textbox', { name: '文件夹名称' }).closest('form')!);
    expect(onCreate).not.toHaveBeenCalled();
    rerender(<QueryClientProvider client={new QueryClient()}><ViewFolderDialog catalog={catalog} parent={parent} submitting onClose={onClose} onCreate={onCreate} /></QueryClientProvider>);
    expect(screen.getByRole('textbox', { name: '文件夹名称' }).hasAttribute('disabled')).toBe(true);
    expect(screen.getByRole('button', { name: '确定' }).hasAttribute('disabled')).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(onClose).not.toHaveBeenCalled();
});
it('row color rules use radios and switch matching legends without closing the popover', () => {
    function Harness() {
        const [color, setColor] = useState<QueryViewSettings['color']>('status');
        return <QueryViewAppearancePopover color={color} onChange={setColor} />;
    }
    render(<Harness />);
    fireEvent.click(screen.getByRole('button', { name: '颜色：按状态' }));
    expect(screen.getByText('设置行颜色')).toBeTruthy();
    expect(screen.getAllByRole('radio')).toHaveLength(4);
    expect((screen.getByRole('radio', { name: '按状态' }) as HTMLInputElement).checked).toBe(true);
    for (const label of ['待评审', '设计中', '排期中', '开发中', '测试中', '发布中', '已完成', '已终止']) expect(screen.getByText(label)).toBeTruthy();
    fireEvent.click(screen.getByRole('radio', { name: '按优先级' }));
    expect(screen.getByText('P0')).toBeTruthy();
    expect(screen.queryByText('待评审')).toBeNull();
    fireEvent.click(screen.getByRole('radio', { name: '按工作项类型' }));
    expect(screen.getByText('BUG')).toBeTruthy();
    fireEvent.click(screen.getByRole('radio', { name: '不设置' }));
    expect(screen.queryByLabelText('颜色图例')).toBeNull();
    expect(screen.getByText('设置行颜色')).toBeTruthy();
});
const fields: EntityFieldDef[] = [
    { key: 'priority', label: '优先级', type: 'enum', operators: ['eq'], groupable: true },
    { key: 'view_task__status', label: '状态', type: 'enum', operators: [], groupable: true, groupOnly: true },
    { key: 'view_bug__severity', label: '严重程度', type: 'enum', operators: [], groupable: true, groupOnly: true },
    { key: 'view_project__status', label: '项目状态', type: 'enum', operators: [], groupable: true, groupOnly: true },
];
it('shows exactly four rich-text choices and hides the target input for empty checks', () => {
    const field: EntityFieldDef = { key: 'description', label: '需求描述', type: 'text', operators: ['contains', 'notContains', 'empty', 'notEmpty'] };
    function Harness() {
        const [value, setValue] = useState<FilterGroup>({ type: 'group', logic: 'and', children: [{ type: 'condition', field: 'description', op: 'contains', value: '理财' }] });
        return <AdvancedFilterBuilder fields={[field]} value={value} onChange={setValue} />;
    }
    render(<Harness />);
    const operator = screen.getAllByRole('combobox')[1];
    expect(Array.from(operator.querySelectorAll('option')).filter((option) => option.value).map((option) => option.textContent)).toEqual(['包含', '不包含', '为空', '不为空']);
    fireEvent.change(operator, { target: { value: 'notContains' } });
    expect(screen.getByPlaceholderText('请输入目标值')).toBeTruthy();
    for (const op of ['empty', 'notEmpty']) {
        fireEvent.change(operator, { target: { value: op } });
        expect(screen.queryByPlaceholderText('请输入目标值')).toBeNull();
        expect(screen.getByText('无需填写目标值')).toBeTruthy();
    }
});
it.each(['filter', 'sort', 'group'] as const)('%s picker categorizes source fields without restoring cross-entity tabs', async (mode) => {
    const onChange = vi.fn();
    const availableFields: EntityFieldDef[] = [...fields,
        { key: 'name', label: '项目名称', type: 'text', operators: ['contains'], groupable: true },
        { key: 'task_count', label: '任务数量', type: 'number', operators: ['eq'], groupable: true },
    ];
    render(<ViewFieldPickerContext.Provider value={{ entityLabel: '项目' }}><ViewFieldPicker mode={mode} fields={availableFields} value="name" disabledKeys={['priority']} onChange={onChange} /></ViewFieldPickerContext.Provider>);
    fireEvent.click(screen.getByRole('button', { name: '项目名称' }));
    expect(screen.getByRole('tab', { name: '全部' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '状态' })).toBeNull();
    expect(screen.queryByRole('button', { name: '严重程度' })).toBeNull();
    expect(screen.queryByRole('button', { name: '项目状态' })).toBeNull();
    expect(screen.getByRole('button', { name: '优先级' }).hasAttribute('disabled')).toBe(true);
    expect(screen.getByRole('button', { name: '任务数量' })).toBeTruthy();
    fireEvent.click(screen.getByRole('tab', { name: '数字' }));
    expect(screen.queryByRole('button', { name: '优先级' })).toBeNull();
    expect(screen.getByRole('button', { name: '任务数量' })).toBeTruthy();
    expect(onChange).not.toHaveBeenCalled();
    fireEvent.change(screen.getByPlaceholderText('搜索字段'), { target: { value: '项目名称' } });
    expect(screen.queryByRole('button', { name: '任务数量' })).toBeNull();
    fireEvent.click(screen.getAllByRole('button', { name: '项目名称' })[1]);
    expect(onChange).toHaveBeenCalledWith('name');
    expect(screen.queryByPlaceholderText('搜索字段')).toBeNull();
});
it('keeps saved linked group labels visible while offering only source fields for replacement', () => {
    const onChange = vi.fn();
    render(<ViewFieldPickerContext.Provider value={{ entityLabel: '需求' }}><ViewFieldPicker mode="group" fields={fields} value="view_task__status" onChange={onChange} /></ViewFieldPickerContext.Provider>);
    fireEvent.click(screen.getByRole('button', { name: '状态/任务' }));
    expect(screen.getByRole('tab', { name: '全部' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '严重程度' })).toBeNull();
    expect(onChange).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '优先级' }));
    expect(onChange).toHaveBeenCalledWith('priority');
});
it('three levels are available and the fourth is blocked', async () => {
    function Harness() {
        const [value, setValue] = useState(['priority', 'view_task__status', 'view_bug__severity']);
        return <ViewFieldPickerContext.Provider value={{ entityLabel: '需求' }}><EntityGroupPopover fields={fields} value={value} onChange={setValue} open /></ViewFieldPickerContext.Provider>;
    }
    render(<Harness />);
    expect(await screen.findByRole('button', { name: '删除第 3 级分组' })).toBeTruthy();
    expect(screen.getByRole('button', { name: '添加分组' }).hasAttribute('disabled')).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '删除第 2 级分组' }));
    expect(screen.getByRole('button', { name: '添加分组' }).hasAttribute('disabled')).toBe(false);
});

it('browser title follows view names and returns to management on leave', () => {
    const { rerender, unmount } = renderHook(({ name }) => useQueryViewTitle(name), { initialProps: { name: '当前视图' } });
    expect(document.title).toBe('【本地】当前视图');
    rerender({ name: '重命名视图' });
    expect(document.title).toBe('【本地】重命名视图');
    unmount();
    expect(document.title).toBe('【本地】视图管理');
});

it('edits a child name and moves it to another maintainable space root', () => {
    const onCreate = vi.fn();
    const target = { ...parent, id: 'target', name: '目标目录', businessId: 'available' };
    renderFolder(<ViewFolderDialog catalog={{ ...catalog, folders: [parent, target] }} folder={{ ...parent, id: 'child', parentId: parent.id, name: '晨会' }} submitting={false} onClose={vi.fn()} onCreate={onCreate} />);
    fireEvent.change(screen.getByRole('combobox', { name: '上级文件夹' }), { target: { value: target.id } });
    fireEvent.change(screen.getByRole('textbox', { name: '文件夹名称' }), { target: { value: '更新晨会' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    expect(onCreate).toHaveBeenCalledWith('available', '更新晨会', 'target', { scope: 'space' });
});
it('editing a space root uses the selected business name', () => {
    const onCreate = vi.fn();
    renderFolder(<ViewFolderDialog catalog={catalog} folder={parent} submitting={false} onClose={vi.fn()} onCreate={onCreate} />);
    fireEvent.click(screen.getByRole('combobox', { name: '业务线' }));
    fireEvent.click(screen.getByRole('button', { name: '新业务线' }));
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    expect(onCreate).toHaveBeenCalledWith('available', '新业务线', undefined, { scope: 'space' });
});
it('renders six text operators and removes the value input for empty checks', () => {
    const field: EntityFieldDef = { key: 'name', label: '项目名称', type: 'text', operators: ['contains', 'notContains', 'eq', 'neq', 'empty', 'notEmpty'] };
    const changed = vi.fn();
    function Harness() {
        const [value, setValue] = useState<FilterGroup>({ type: 'group', logic: 'and', children: [{ type: 'condition', field: 'name', op: 'contains', value: '理财' }] });
        return <ViewFieldPickerContext.Provider value={{ entityLabel: '项目' }}><AdvancedFilterBuilder fields={[field]} value={value} onChange={(next) => { changed(next); setValue(next); }} /></ViewFieldPickerContext.Provider>;
    }
    render(<Harness />);
    const select = screen.getAllByRole('combobox')[1];
    expect(Array.from(select.querySelectorAll('option')).filter((option) => option.value).map((option) => option.textContent)).toEqual(['包含', '不包含', '等于', '不等于', '为空', '不为空']);
    fireEvent.change(select, { target: { value: 'notContains' } });
    expect(screen.getByPlaceholderText('请输入目标值')).toBeTruthy();
    fireEvent.change(screen.getByPlaceholderText('请输入目标值'), { target: { value: '测试' } });
    expect(changed).toHaveBeenLastCalledWith(expect.objectContaining({ children: [expect.objectContaining({ op: 'notContains', value: '测试' })] }));
    fireEvent.change(select, { target: { value: 'empty' } });
    expect(screen.queryByPlaceholderText('请输入目标值')).toBeNull();
    expect(screen.getByText('无需填写目标值')).toBeTruthy();
    fireEvent.change(select, { target: { value: 'notEmpty' } });
    expect(screen.queryByPlaceholderText('请输入目标值')).toBeNull();
    fireEvent.change(select, { target: { value: 'eq' } });
    expect(screen.getByPlaceholderText('请输入目标值')).toBeTruthy();
});

vi.mock('@/views/project-space/requirementManagementQueryAdapter', () => ({
    loadViewQueryMetadata: vi.fn(async () => ({ schema: {}, fields: [{ key: 'name', label: '项目名称', type: 'text', operators: ['contains', 'notContains', 'eq', 'neq', 'empty', 'notEmpty'] }] })),
    searchQueryUsers: async () => [], resolveQueryUsers: async () => [],
}));
it('uses requirement-style filter controls and cancel/apply in view creation and editing', async () => {
    const changed = vi.fn();
    const filter: FilterGroup = { type: 'group', logic: 'and', children: [{ type: 'condition', field: 'name', op: 'contains', value: '原名称' }] };
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><ViewCreationConfigEditor entity="projects" spaceId="s" value={{ filter }} onChange={changed} /></QueryClientProvider>);
    fireEvent.click(await screen.findByRole('button', { name: '筛选 (1)' }));
    expect(screen.getByRole('button', { name: '应用' })).toBeTruthy();
    expect(screen.queryByText('条件即改即生效，保存后更新视图配置')).toBeNull();
    expect(screen.getAllByRole('combobox')).toHaveLength(2);
    fireEvent.change(screen.getByPlaceholderText('请输入目标值'), { target: { value: '未应用' } });
    expect(changed).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(changed).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '筛选 (1)' }));
    expect((screen.getByPlaceholderText('请输入目标值') as HTMLInputElement).value).toBe('原名称');
    fireEvent.change(screen.getByPlaceholderText('请输入目标值'), { target: { value: '新名称' } });
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    expect(changed).toHaveBeenCalledWith(expect.objectContaining({ filter: expect.objectContaining({ children: [expect.objectContaining({ value: '新名称' })] }) }));
    expect(screen.queryByRole('button', { name: '应用' })).toBeNull();
});

it('edits numeric bounds independently, blocks invalid ranges and resets values on operator changes', () => {
    const applied = vi.fn();
    const field: EntityFieldDef = { key: 'cycle', label: '项目周期（天）', type: 'number', operators: ['eq', 'neq', 'gt', 'gte', 'lt', 'lte', 'between', 'empty', 'notEmpty'] };
    function Harness() {
        const [value, setValue] = useState<FilterGroup>({ type: 'group', logic: 'and', children: [{ type: 'condition', field: 'cycle', op: 'between' }] });
        return <AdvancedFilterPopover fields={[field]} value={value} onChange={setValue} open onOpenChange={vi.fn()} onClear={vi.fn()} onCancel={vi.fn()} onApply={() => applied(value)} />;
    }
    render(<Harness />);
    const apply = screen.getByRole('button', { name: '应用' });
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
    expect(screen.queryByText('请填写最小值和最大值')).toBeNull();
    fireEvent.change(screen.getByRole('spinbutton', { name: '最小值' }), { target: { value: '-2.5' } });
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
    fireEvent.change(screen.getByRole('spinbutton', { name: '最大值' }), { target: { value: '0' } });
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(false);
    fireEvent.click(apply);
    expect(applied).toHaveBeenLastCalledWith(expect.objectContaining({ children: [expect.objectContaining({ value: ['-2.5', '0'] })] }));
    fireEvent.change(screen.getByRole('spinbutton', { name: '最小值' }), { target: { value: '10' } });
    expect(screen.getByRole('alert').textContent).toBe('最小值不能大于最大值');
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
    fireEvent.change(screen.getByRole('spinbutton', { name: '最大值' }), { target: { value: '10' } });
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(false);
    fireEvent.change(screen.getByRole('spinbutton', { name: '最小值' }), { target: { value: '' } });
    expect(screen.queryByRole('alert')).toBeNull();
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
    const operator = screen.getAllByRole('combobox')[1];
    expect(Array.from(operator.querySelectorAll('option')).filter((option) => option.value).map((option) => option.textContent)).toEqual(['等于', '不等于', '大于', '大于等于', '小于', '小于等于', '介于', '为空', '不为空']);
    fireEvent.change(operator, { target: { value: 'eq' } });
    expect(screen.queryByPlaceholderText('最小值')).toBeNull();
    expect((screen.getByPlaceholderText('请输入目标值') as HTMLInputElement).value).toBe('');
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
    fireEvent.change(screen.getByPlaceholderText('请输入目标值'), { target: { value: '0' } });
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(false);
    fireEvent.change(screen.getByPlaceholderText('请输入目标值'), { target: { value: '' } });
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
    fireEvent.change(operator, { target: { value: 'empty' } });
    expect(screen.queryByRole('spinbutton')).toBeNull();
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(false);
    fireEvent.change(operator, { target: { value: 'between' } });
    expect((screen.getByPlaceholderText('最大值') as HTMLInputElement).value).toBe('');
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
});

it.each(['date', 'timestamptz'] as const)('uses day precision for %s, blocks half-selected ranges and clears stale bounds', (dateType) => {
    const applied = vi.fn();
    const field: EntityFieldDef = { key: 'time', label: '时间', type: 'date', dateType, operators: ['gte', 'lt', 'between', 'empty'] };
    function Harness() {
        const [value, setValue] = useState<FilterGroup>({ type: 'group', logic: 'and', children: [{ type: 'condition', field: 'time', op: 'between', value: ['2026-10-23', '2026-10-24'] }] });
        return <AdvancedFilterPopover fields={[field]} value={value} onChange={setValue} open onOpenChange={vi.fn()} onClear={vi.fn()} onCancel={vi.fn()} onApply={() => applied(value)} />;
    }
    render(<Harness />);
    const apply = screen.getByRole('button', { name: '应用' });
    const operator = screen.getAllByRole('combobox')[1];
    expect(Array.from(operator.querySelectorAll('option')).filter((option) => option.value).map((option) => option.textContent)).toEqual(['大于等于', '小于', '为空', '在区间']);
    expect(screen.queryByText('时间可精确到秒')).toBeNull();
    expect(screen.getByRole('textbox', { name: '开始日期' }).getAttribute('data-format')).toBe('YYYY/MM/DD');
    fireEvent.change(screen.getByRole('textbox', { name: '结束日期' }), { target: { value: '' } });
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
    fireEvent.change(screen.getByRole('textbox', { name: '结束日期' }), { target: { value: '2026-10-22T04:05:06Z' } });
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
    fireEvent.change(screen.getByRole('textbox', { name: '开始日期' }), { target: { value: '2026-10-23T04:05:06Z' } });
    fireEvent.change(screen.getByRole('textbox', { name: '结束日期' }), { target: { value: '2026-10-23T04:05:06Z' } });
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(false);
    fireEvent.click(apply);
    expect(applied).toHaveBeenLastCalledWith(expect.objectContaining({ children: [expect.objectContaining({ value: dateType === 'date' ? ['2026-10-23', '2026-10-23'] : ['2026-10-23T00:00:00+08:00', '2026-10-23T23:59:59+08:00'] })] }));
    fireEvent.change(operator, { target: { value: 'gte' } });
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
    fireEvent.change(screen.getByRole('textbox', { name: '筛选日期' }), { target: { value: '2026-10-23T04:05:06Z' } });
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(false);
    expect(screen.getByRole('textbox', { name: '筛选日期' }).getAttribute('data-format')).toBe('YYYY/MM/DD');
    fireEvent.click(apply);
    expect(applied).toHaveBeenLastCalledWith(expect.objectContaining({ children: [expect.objectContaining({ value: '2026-10-23' })] }));
    fireEvent.change(operator, { target: { value: 'empty' } });
    expect(screen.queryByRole('textbox', { name: '筛选日期' })).toBeNull();
    expect(screen.getByText('无需填写目标值')).toBeTruthy();
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(false);
});


it.each(['enum', 'user', 'relation'] as const)('edits %s selections, clears values and switches scalar/list/empty controls', (type) => {
    const applied = vi.fn();
    const field: EntityFieldDef = { key: 'choice', label: '选项', type, options: [{ value: 'id1', label: '甲' }, { value: 'id2', label: '乙' }], operators: ['eq', 'neq', 'in', 'notIn', 'empty', 'notEmpty'] };
    function Harness() {
        const [value, setValue] = useState<FilterGroup>({ type: 'group', logic: 'and', children: [{ type: 'condition', field: field.key, op: 'eq' }] });
        return <AdvancedFilterPopover fields={[field]} value={value} onChange={setValue} open onOpenChange={vi.fn()} onClear={vi.fn()} onCancel={vi.fn()} onApply={() => applied(value)} />;
    }
    render(<Harness />);
    const apply = screen.getByRole('button', { name: '应用' });
    const operator = screen.getAllByRole('combobox')[1];
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
    fireEvent.change(screen.getAllByRole('combobox')[2], { target: { value: 'id1' } });
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(false);
    fireEvent.click(apply);
    expect(applied).toHaveBeenLastCalledWith(expect.objectContaining({ children: [expect.objectContaining({ value: 'id1', dicts: { id1: '甲' } })] }));
    fireEvent.click(screen.getByRole('button', { name: '清空目标值' }));
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
    fireEvent.change(operator, { target: { value: 'in' } });
    const multi = screen.getByRole('listbox') as HTMLSelectElement;
    for (const option of Array.from(multi.options)) option.selected = true;
    fireEvent.change(multi);
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(false);
    fireEvent.click(apply);
    expect(applied).toHaveBeenLastCalledWith(expect.objectContaining({ children: [expect.objectContaining({ value: ['id1', 'id2'] })] }));
    fireEvent.change(operator, { target: { value: 'notIn' } });
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
    for (const op of ['empty', 'notEmpty']) {
        fireEvent.change(operator, { target: { value: op } });
        expect(screen.queryByRole('listbox')).toBeNull();
        expect(screen.getAllByRole('combobox')).toHaveLength(2);
        expect(screen.getByText('无需填写目标值')).toBeTruthy();
        expect((apply.getAttribute('aria-disabled') === 'true')).toBe(false);
    }
});


it.each(['containsAll', 'notContainsAll', 'setEquals'] as const)('uses a clearable multi-value control for %s and resets on changes', (op) => {
    const applied = vi.fn();
    const field: EntityFieldDef = { key: 'tags', label: '标签', type: 'enum', options: [{ value: 'a', label: '甲' }, { value: 'b', label: '乙' }], operators: ['in', 'notIn', 'containsAll', 'notContainsAll', 'setEquals', 'empty'] };
    function Harness() {
        const [value, setValue] = useState<FilterGroup>({ type: 'group', logic: 'and', children: [{ type: 'condition', field: 'tags', op }] });
        return <AdvancedFilterPopover fields={[field]} value={value} onChange={setValue} open onOpenChange={vi.fn()} onClear={vi.fn()} onCancel={vi.fn()} onApply={() => applied(value)} />;
    }
    render(<Harness />);
    const apply = screen.getByRole('button', { name: '应用' });
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
    const multi = screen.getByRole('listbox') as HTMLSelectElement;
    for (const option of Array.from(multi.options)) option.selected = true;
    fireEvent.change(multi);
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(false);
    fireEvent.click(apply);
    expect(applied).toHaveBeenLastCalledWith(expect.objectContaining({ children: [expect.objectContaining({ op, value: ['a', 'b'] })] }));
    fireEvent.click(screen.getByRole('button', { name: '清空目标值' }));
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
    fireEvent.change(screen.getAllByRole('combobox')[1], { target: { value: 'empty' } });
    expect(screen.queryByRole('listbox')).toBeNull();
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(false);
});


it('edits nested group logic independently, blocks empty branches and preserves the applied filter on cancel', () => {
    const field: EntityFieldDef = { key: 'name', label: '名称', type: 'text', operators: ['contains'] };
    const condition = (value: string) => ({ type: 'condition' as const, field: 'name', op: 'contains' as const, value });
    const original: FilterGroup = { type: 'group', logic: 'or', children: [
        { type: 'group', logic: 'and', children: [condition('A'), condition('B')] },
        { type: 'group', logic: 'and', children: [condition('C'), condition('D')] },
    ] };
    const applied = vi.fn();
    function Harness() {
        const [value, setValue] = useState<FilterGroup | undefined>(original);
        return <AdvancedFilterPopover fields={[field]} value={value} onChange={setValue} open onOpenChange={vi.fn()} onClear={() => setValue(undefined)} onCancel={() => setValue(original)} onApply={() => applied(value)} />;
    }
    render(<Harness />);
    const apply = screen.getByRole('button', { name: '应用' });
    const groups = screen.getAllByRole('group', { name: '筛选条件组' });
    fireEvent.click(within(groups[0]).getByRole('button', { name: '条件逻辑：且，点击切换' }));
    fireEvent.click(apply);
    expect(applied).toHaveBeenLastCalledWith(expect.objectContaining({ logic: 'or', children: [expect.objectContaining({ logic: 'or' }), expect.objectContaining({ logic: 'and' })] }));
    fireEvent.click(within(groups[1]).getAllByRole('button', { name: '删除筛选条件' })[0]);
    fireEvent.click(within(groups[1]).getByRole('button', { name: '删除筛选条件' }));
    fireEvent.click(apply);
    expect(screen.getByText(/空条件组/)).toBeTruthy();
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
    applied.mockClear();
    fireEvent.click(apply);
    expect(applied).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(screen.queryByText(/空条件组/)).toBeNull();
    expect(screen.getAllByPlaceholderText('请输入目标值').map((input) => (input as HTMLInputElement).value)).toEqual(['A', 'B', 'C', 'D']);
    fireEvent.change(screen.getAllByPlaceholderText('请输入目标值')[0], { target: { value: '' } });
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    fireEvent.click(apply);
    expect(applied).toHaveBeenLastCalledWith(original);
});

it('adds and removes groups and conditions, keeps surviving input identity and allows an explicit empty root', () => {
    const applied = vi.fn();
    const field: EntityFieldDef = { key: 'name', label: '名称', type: 'text', operators: ['contains'] };
    function Harness() {
        const [value, setValue] = useState<FilterGroup>({ type: 'group', logic: 'and', children: [
            { type: 'condition', field: 'name', op: 'contains', value: 'A' },
            { type: 'condition', field: 'name', op: 'contains', value: 'B' },
        ] });
        return <AdvancedFilterPopover fields={[field]} value={value} onChange={setValue} open onOpenChange={vi.fn()} onClear={vi.fn()} onCancel={vi.fn()} onApply={() => applied(value)} />;
    }
    render(<Harness />);
    const survivor = screen.getAllByPlaceholderText('请输入目标值')[1];
    survivor.focus();
    fireEvent.click(screen.getAllByRole('button', { name: '删除筛选条件' })[0]);
    expect(screen.getByPlaceholderText('请输入目标值')).toBe(survivor);
    expect(document.activeElement).toBe(survivor);
        fireEvent.click(screen.getByRole('button', { name: '添加条件组' }));
    expect((screen.getByRole('button', { name: '应用' }).getAttribute('aria-disabled') === 'true')).toBe(true);
    const subgroup = screen.getByRole('group', { name: '筛选条件组' });
    fireEvent.click(within(subgroup).getByRole('button', { name: '添加筛选条件' }));
    expect(within(subgroup).getAllByRole('combobox', { name: '筛选字段' })).toHaveLength(2);
    expect(within(subgroup).getAllByRole('combobox', { name: '筛选操作符' }).every(control => control.hasAttribute('disabled'))).toBe(false);
    fireEvent.click(within(subgroup).getByRole('button', { name: '删除组' }));
    fireEvent.click(screen.getByRole('button', { name: '删除筛选条件' }));
    const apply = screen.getByRole('button', { name: '应用' });
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(false);
    fireEvent.click(apply);
    expect(applied).toHaveBeenLastCalledWith({ type: 'group', logic: 'and', children: [] });
    fireEvent.click(screen.getByRole('button', { name: '添加筛选条件' }));
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
});


it('edits related child conditions, preserves them between quantifiers and clears presence targets', () => {
    const applied = vi.fn();
    const field: EntityFieldDef = { key: 'related_bugs', label: '关联 BUG', type: 'relation', operators: ['any', 'none', 'all', 'empty', 'notEmpty'], related: { entity: 'bug', fields: [{ key: 'title', label: 'BUG 标题', type: 'text', operators: ['contains'] }] } };
    function Harness() {
        const [value, setValue] = useState<FilterGroup>({ type: 'group', logic: 'and', children: [{ type: 'condition', field: field.key, op: 'any' }] });
        return <AdvancedFilterPopover fields={[field]} value={value} onChange={setValue} open onOpenChange={vi.fn()} onClear={vi.fn()} onCancel={vi.fn()} onApply={() => applied(value)} />;
    }
    render(<Harness />);
    const apply = screen.getByRole('button', { name: '应用' });
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
    const children = screen.getByLabelText('关联 BUG的子条件');
    fireEvent.click(within(children).getByRole('button', { name: '添加筛选条件' }));
    fireEvent.change(within(children).getByRole('combobox', { name: '筛选字段' }), { target: { value: 'title' } });
    fireEvent.change(within(children).getByPlaceholderText('请输入目标值'), { target: { value: '支付' } });
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(false);
    const operator = screen.getAllByRole('combobox')[1];
    for (const op of ['all', 'none']) {
        fireEvent.change(operator, { target: { value: op } });
        expect((within(children).getByPlaceholderText('请输入目标值') as HTMLInputElement).value).toBe('支付');
        expect((apply.getAttribute('aria-disabled') === 'true')).toBe(false);
    }
    fireEvent.click(apply);
    expect(applied).toHaveBeenLastCalledWith(expect.objectContaining({ children: [expect.objectContaining({ op: 'none', value: expect.objectContaining({ children: [expect.objectContaining({ field: 'title', value: '支付' })] }) })] }));
    fireEvent.click(within(children).getByRole('button', { name: '删除筛选条件' }));
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
    fireEvent.change(operator, { target: { value: 'empty' } });
    expect(screen.queryByLabelText('关联 BUG的子条件')).toBeNull();
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(false);
    fireEvent.change(operator, { target: { value: 'any' } });
    expect(screen.getAllByRole('combobox', { name: '筛选字段' })).toHaveLength(2);
    expect(screen.getAllByRole('combobox', { name: '筛选操作符' }).slice(-1)[0]!.hasAttribute('disabled')).toBe(false);
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
});

it('edits node owner collections and partial aggregate dates inside the same node predicate', () => {
    const applied = vi.fn();
    const field: EntityFieldDef = { key: 'related_nodes', label: '需求节点', type: 'relation', operators: ['any', 'none', 'all', 'empty'], related: { entity: 'requirement_node', fields: [
        { key: 'status', label: '节点状态', type: 'enum', options: [{ value: 'active', label: '进行中' }], operators: ['eq'] },
        { key: 'schedule_users', label: '排期负责人', type: 'user', options: [{ value: 'u1', label: '甲' }, { value: 'u2', label: '乙' }], operators: ['containsAll', 'empty'] },
        { key: 'schedule_end_at', label: '排期结束时间', type: 'date', dateType: 'timestamptz', operators: ['empty', 'between'] },
    ] } };
    function Harness() {
        const [value, setValue] = useState<FilterGroup>({ type: 'group', logic: 'and', children: [{ type: 'condition', field: field.key, op: 'all', value: { type: 'group', logic: 'and', children: [
            { type: 'condition', field: 'status', op: 'eq', value: 'active' },
            { type: 'condition', field: 'schedule_users', op: 'containsAll', value: [] },
            { type: 'condition', field: 'schedule_end_at', op: 'empty' },
        ] } }] });
        return <AdvancedFilterPopover fields={[field]} value={value} onChange={setValue} open onOpenChange={vi.fn()} onClear={vi.fn()} onCancel={vi.fn()} onApply={() => applied(value)} />;
    }
    render(<Harness />);
    const children = screen.getByLabelText('需求节点的子条件');
    const apply = screen.getByRole('button', { name: '应用' });
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
    const multi = within(children).getByRole('listbox') as HTMLSelectElement;
    for (const option of Array.from(multi.options)) option.selected = true;
    fireEvent.change(multi);
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(false);
    const childControls = within(children).getAllByRole('combobox');
    const dateOperator = childControls[childControls.length - 1];
    fireEvent.change(dateOperator, { target: { value: 'between' } });
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
    fireEvent.change(within(children).getByLabelText('开始日期'), { target: { value: '2026-10-23T02:00:00Z' } });
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
    fireEvent.change(within(children).getByLabelText('结束日期'), { target: { value: '2026-10-24T02:00:00Z' } });
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(false);
    fireEvent.click(apply);
    expect(applied).toHaveBeenLastCalledWith(expect.objectContaining({ children: [expect.objectContaining({ field: 'related_nodes', op: 'all', value: expect.objectContaining({ logic: 'and', children: [expect.objectContaining({ value: 'active' }), expect.objectContaining({ value: ['u1', 'u2'] }), expect.objectContaining({ field: 'schedule_end_at', op: 'between' })] }) })] }));
    fireEvent.change(dateOperator, { target: { value: 'empty' } });
    expect(within(children).queryByLabelText('开始日期')).toBeNull();
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(false);
    fireEvent.click(within(children).getAllByRole('button', { name: '清空目标值' })[1]);
    expect((apply.getAttribute('aria-disabled') === 'true')).toBe(true);
});

it('hides single-condition group connectors and reveals them when another condition is added', () => {
    const field: EntityFieldDef = { key: 'name', label: '名称', type: 'text', operators: ['contains'] };
    function Harness() {
        const [value, setValue] = useState<FilterGroup>({ type: 'group', logic: 'and', children: [
            { type: 'condition', field: 'name', op: 'contains', value: '顶层' },
            { type: 'group', logic: 'or', children: [{ type: 'condition', field: 'name', op: 'contains', value: '第一组' }] },
            { type: 'group', logic: 'and', children: [{ type: 'condition', field: 'name', op: 'contains', value: '第二组' }] },
        ] });
        return <AdvancedFilterBuilder fields={[field]} value={value} onChange={setValue} />;
    }
    render(<Harness />);
    const groups = screen.getAllByRole('group', { name: '筛选条件组' });
    for (const group of groups) {
        const content = group.querySelector('[data-filter-group-content]')!;
        expect(content.getAttribute('data-filter-group-logic-visible')).toBe('false');
        expect(within(group).getByRole('button', { name: '删除组' })).toBeTruthy();
    }
    fireEvent.click(within(groups[0]).getByRole('button', { name: '添加筛选条件' }));
    expect(groups[0].querySelector('[data-filter-group-content]')?.getAttribute('data-filter-group-logic-visible')).toBe('true');
    expect(within(groups[0]).getByRole('button', { name: '条件逻辑：或，点击切换' })).toBeTruthy();
    fireEvent.click(within(groups[0]).getByRole('button', { name: '删除组' }));
    expect(screen.getAllByPlaceholderText('请输入目标值').map((input) => (input as HTMLInputElement).value)).toEqual(['顶层', '第二组']);
});

it('separates group deletion and action hierarchy and preserves a readable canvas for deep nesting', () => {
    const condition = (value: string) => ({ type: 'condition' as const, field: 'name', op: 'contains' as const, value });
    const nested = (child: FilterGroup | ReturnType<typeof condition>): FilterGroup => ({ type: 'group', logic: 'and', children: [condition('同组条件'), child] });
    const value = nested(nested(nested(nested(condition('最深条件')))));
    const onChange = vi.fn();
    const { rerender } = render(<AdvancedFilterBuilder fields={[{ key: 'name', label: '名称', type: 'text', operators: ['contains'] }]} value={value} onChange={onChange} />);
    const scrollArea = screen.getByRole('region', { name: '筛选条件编辑区，可横向滚动' });
    expect(scrollArea.tabIndex).toBe(0);
    expect((scrollArea.firstElementChild as HTMLElement).style.minWidth).toBe('862px');
    const root = screen.getByRole('group', { name: '全部筛选条件' });
    expect(within(root).getAllByRole('button', { name: '添加筛选条件' }).length).toBeGreaterThan(1);
    for (const group of screen.getAllByRole('group', { name: '筛选条件组' })) {
        expect(within(group).getAllByRole('button', { name: '删除组' }).length).toBeGreaterThan(0);
    }
    // Removing the nested tree leaves the root condition and releases the minimum width.
    const groupRemovers = screen.getAllByRole('button', { name: '删除组' });
    fireEvent.click(groupRemovers[groupRemovers.length - 1]);
    const next = onChange.mock.calls[0][0] as FilterGroup;
    expect(next.children).toHaveLength(1);
    rerender(<AdvancedFilterBuilder fields={[{ key: 'name', label: '名称', type: 'text', operators: ['contains'] }]} value={next} onChange={onChange} />);
    expect(screen.queryByRole('region')).toBeNull();
});

vi.mock('@/store/useCurrentUserStore', () => ({useCurrentUserStore: (selector: (state: unknown)=>unknown) => selector({user:{userId:'actual-user',username:'李四'}})}));
it('presents a legacy creator condition as the actual person without a dynamic option', () => {
    const changed=vi.fn();
    const fields: EntityFieldDef[]=[{key:'requirement_creator',label:'创建人',type:'user',operators:['eq'],options:[{value:'actual-user',label:'李四'},{value:'fixed',label:'张三'}]},{key:'mine_created',label:'我创建的',type:'mine',operators:['eq']}];
    const value: FilterGroup={type:'group',logic:'and',children:[{type:'condition',field:'mine_created',op:'eq',value:true}]};
    render(<AdvancedFilterBuilder fields={fields} value={value} onChange={changed}/>);
    expect(screen.queryByText('我创建的')).toBeNull();
    expect(screen.queryByRole('option',{name:'当前登录用户'})).toBeNull();
    const target=screen.getAllByRole('combobox')[2] as HTMLSelectElement;
    expect(target.value).toBe('actual-user');
    fireEvent.change(target,{target:{value:'fixed'}});
    expect(changed).toHaveBeenLastCalledWith(expect.objectContaining({children:[expect.objectContaining({field:'requirement_creator',value:'fixed'})]}));
});
it.each(['pd','pmo','dev','qc','assignee_user','current_assignees'])('only offers actual people for %s', (key) => {
    const applied=vi.fn();
    const field: EntityFieldDef={key,label:key,type:'user',options:[{value:'fixed',label:'张三'}],operators:['eq','neq','in','notIn','empty']};
    function Harness(){const [value,setValue]=useState<FilterGroup>({type:'group',logic:'and',children:[{type:'condition',field:key,op:'eq',value:'fixed'}]});return <AdvancedFilterPopover fields={[field]} value={value} onChange={setValue} open onOpenChange={vi.fn()} onClear={vi.fn()} onCancel={vi.fn()} onApply={()=>applied(value)}/>;}
    render(<Harness/>);
    expect(screen.queryByRole('option',{name:'当前登录用户'})).toBeNull();
    expect(screen.getByRole('option',{name:'张三'})).toBeTruthy();
    const operator=screen.getAllByRole('combobox')[1];
    fireEvent.change(operator,{target:{value:'in'}});
    const multi=screen.getByRole('listbox') as HTMLSelectElement;
    for(const option of Array.from(multi.options))option.selected=true;
    fireEvent.change(multi);
    fireEvent.click(screen.getByRole('button',{name:'应用'}));
    expect(applied).toHaveBeenLastCalledWith(expect.objectContaining({children:[expect.objectContaining({value:['fixed']})]}));
    fireEvent.click(screen.getByRole('button',{name:'清空目标值'}));
    expect((screen.getByRole('button',{name:'应用'}).getAttribute('aria-disabled') === 'true')).toBe(true);
    fireEvent.change(operator,{target:{value:'empty'}});
    expect(screen.queryByRole('listbox')).toBeNull();
});

it('shows a selected user avatar, keeps the name when remote options change and falls back to initials', () => {
    const changed = vi.fn();
    const field: EntityFieldDef = { key: 'pmo', label: 'PMO', type: 'user', operators: ['eq'], options: [{value:'a',label:'张三',avatarUrl:'https://example.com/a.png'},{value:'b',label:'李四'}] };
    const value: FilterGroup = {type:'group',logic:'and',children:[{type:'condition',field:'pmo',op:'eq',value:'a'}]};
    const {rerender}=render(<AdvancedFilterBuilder fields={[field]} value={value} onChange={changed}/>);
    expect(screen.getByTestId('gate-select-render-value').querySelector('img[src="https://example.com/a.png"]')).toBeTruthy();
    const nextField={...field,options:[{value:'b',label:'李四'}]};
    rerender(<AdvancedFilterBuilder fields={[nextField]} value={value} onChange={changed}/>);
    expect(screen.getByTestId('gate-select-render-value').querySelector('img[src="https://example.com/a.png"]')).toBeTruthy();
    fireEvent.change(screen.getAllByRole('combobox')[2],{target:{value:'b'}});
    expect(changed).toHaveBeenLastCalledWith(expect.objectContaining({children:[expect.objectContaining({value:'b',dicts:{b:'李四'}})]}));
    rerender(<AdvancedFilterBuilder fields={[nextField]} value={{...value,children:[{type:'condition',field:'pmo',op:'eq',value:'b'}]}} onChange={changed}/>);
    expect(screen.getByTestId('gate-select-render-value').textContent).toBe('李四');
    expect(screen.getByTestId('gate-select-render-value').querySelector('.tabler-icon-user')).toBeTruthy();
});
it('shows avatars in user multi-select rows and selected pills while preserving personnel IDs', () => {
    const changed=vi.fn();
    const field: EntityFieldDef={key:'dev',label:'Dev',type:'user',operators:['in'],options:[{value:'a',label:'张三',avatarUrl:'https://example.com/a.png'},{value:'b',label:'李四'}]};
    const value: FilterGroup={type:'group',logic:'and',children:[{type:'condition',field:'dev',op:'in',value:['a','b']}]};
    render(<AdvancedFilterBuilder fields={[field]} value={value} onChange={changed}/>);
    const selected = screen.getByRole('group', { name: 'Dev目标值' });
    expect(selected.querySelector('img[src="https://example.com/a.png"]')).toBeTruthy();
    expect(selected.textContent).toContain('李四');
    fireEvent.click(screen.getByRole('button',{name:'清空目标值'}));
    expect(changed).toHaveBeenLastCalledWith(expect.objectContaining({children:[expect.objectContaining({field:'dev',value:[]})]}));
});

it('categorizes inline field options without losing selected labels or enabling duplicate fields', () => {
    const changed = vi.fn();
    const available: EntityFieldDef[] = [
        { key: 'title', label: '需求名称', type: 'text', operators: ['contains'] },
        { key: 'pmo', label: 'PMO', type: 'user', operators: ['eq'] },
        { key: 'period', label: '项目周期', type: 'number', operators: ['eq'] },
    ];
    render(<FieldTypeSelect fields={available} data={available.map((f) => ({value:f.key,label:f.label,disabled:f.key==='pmo'}))} value="title" onChange={changed} dropdownOpened renderValue={(item) => item?.label} />);
    const list = within(screen.getByRole('listbox'));
    fireEvent.click(screen.getByRole('tab', { name: '人员' }));
    expect(list.queryByRole('option', { name: '需求名称' })).toBeNull();
    expect(list.getByRole('option', { name: 'PMO' }).hasAttribute('disabled')).toBe(true);
    fireEvent.click(list.getByRole('option', { name: 'PMO' }));
    expect(screen.getByTestId('gate-select-render-value').textContent).toBe('需求名称');
    expect(changed).not.toHaveBeenCalled();
    expect(screen.queryByRole('tab', {name:'时间'})).toBeNull();
    fireEvent.click(screen.getByRole('tab', { name: '数字' }));
    fireEvent.click(list.getByRole('option', {name:'项目周期'}));
    expect(changed).toHaveBeenCalledWith('period');
});

it('groups all picker fields by type and hides redundant headings in a specific category', () => {
    const available: EntityFieldDef[] = [
        { key: 'pmo', label: 'PMO', type: 'user', operators: ['eq'] },
        { key: 'title', label: '需求名称', type: 'text', operators: ['contains'] },
        { key: 'priority', label: '优先级', type: 'enum', operators: ['eq'] },
    ];
    const changed = vi.fn();
    render(<ViewFieldPicker fields={available} mode="sort" value="title" onChange={changed} disabledKeys={['pmo']} />);
    fireEvent.click(screen.getByRole('button', { name: '需求名称' }));
    expect(screen.getAllByRole('group').map((group) => group.getAttribute('aria-label'))).toEqual(['文本字段', '选择字段', '人员字段']);
    expect(within(screen.getByRole('group', { name: '人员字段' })).getByRole('button', { name: 'PMO' }).hasAttribute('disabled')).toBe(true);
    fireEvent.click(screen.getByRole('tab', { name: '选择' }));
    expect(screen.queryByRole('group')).toBeNull();
    expect(screen.queryByRole('button', { name: 'PMO' })).toBeNull();
    fireEvent.change(screen.getByPlaceholderText('搜索字段'), { target: { value: '需求' } });
    expect(screen.getByRole('tab', { name: '全部' }).getAttribute('aria-selected')).toBe('true');
    expect(screen.getAllByRole('group').map((group) => group.getAttribute('aria-label'))).toEqual(['文本字段']);
    fireEvent.click(within(screen.getByRole('group', { name: '文本字段' })).getByRole('button', { name: '需求名称' }));
    expect(changed).toHaveBeenCalledWith('title');
});

it('offers concrete participants and watchers and presents a saved watcher with the personnel selector', () => {
    const available: EntityFieldDef[] = [
        {key:'user',label:'参与人',type:'user',operators:['eq','in'],options:[{value:'actual-user',label:'李四'}]},
        {key:'watcher',label:'关注人',type:'user',operators:['eq','in'],options:[{value:'actual-user',label:'李四'}]},
        {key:'requirement_creator',label:'创建人',type:'user',operators:['eq'],options:[]},
        {key:'mine_participated',label:'我参与的',type:'mine',operators:['eq']},
        {key:'mine_watching',label:'我关注的',type:'mine',operators:['eq']},
    ];
    render(<AdvancedFilterBuilder fields={available} value={{type:'group',logic:'and',children:[{type:'condition',field:'mine_watching',op:'eq'}]}} onChange={vi.fn()}/>);
    expect((screen.getAllByRole('combobox')[0] as HTMLSelectElement).value).toBe('watcher');
    expect(screen.getByRole('option',{name:'参与人'})).toBeTruthy();
    expect(screen.getByRole('option',{name:'关注人'})).toBeTruthy();
    expect(screen.queryByRole('option',{name:'我参与的'})).toBeNull();
    expect(screen.queryByRole('option',{name:'我关注的'})).toBeNull();
    expect(screen.getByTestId('gate-select-render-value').textContent).toContain('李四');
    expect(screen.queryByText('当前登录用户')).toBeNull();
});

it('offers participant and watcher selectors instead of legacy mine shortcuts', () => {
    const members: EntityFieldDef[] = [
        {key:'user',label:'参与人',type:'user',operators:['eq','in'],options:[{value:'a',label:'张三'}]},
        {key:'watcher',label:'关注人',type:'user',operators:['eq','in'],options:[{value:'a',label:'张三'}]},
        {key:'requirement_creator',label:'创建人',type:'user',operators:['eq']},
        {key:'mine_participated',label:'我参与的',type:'mine',operators:['eq']},
        {key:'mine_watching',label:'我关注的',type:'mine',operators:['eq']},
    ];
    const changed=vi.fn();
    const value:FilterGroup={type:'group',logic:'and',children:[{type:'condition',field:'watcher',op:'eq'}]};
    render(<AdvancedFilterBuilder fields={members} value={value} onChange={changed}/>);
    const field=screen.getAllByRole('combobox')[0];
    expect(within(field).getByRole('option',{name:'参与人'})).toBeTruthy();
    expect(within(field).getByRole('option',{name:'关注人'})).toBeTruthy();
    expect(within(field).queryByRole('option',{name:'我参与的'})).toBeNull();
    expect(within(field).queryByRole('option',{name:'我关注的'})).toBeNull();
    expect(screen.queryByText('当前登录用户')).toBeNull();
    fireEvent.change(screen.getAllByRole('combobox')[2],{target:{value:'a'}});
    expect(changed).toHaveBeenCalledWith(expect.objectContaining({children:[expect.objectContaining({field:'watcher',value:'a',dicts:{a:'张三'}})]}));
});

it('presents the compact Meegle personnel menu and preserves saved exact-set conditions', () => {
    const field: EntityFieldDef = { key: 'user', label: '参与人', type: 'user', options: [{ value:'a', label:'张三' }], operators: ['eq','neq','in','notIn','containsAll','notContainsAll','setEquals','empty','notEmpty'] };
    const onChange = vi.fn();
    const { rerender } = render(<AdvancedFilterBuilder fields={[field]} value={{ type:'group', logic:'and', children:[{ type:'condition', field:'user', op:'eq', value:'a' }] }} onChange={onChange} />);
    const operator = screen.getAllByRole('combobox')[1] as HTMLSelectElement;
    expect(Array.from(operator.options).filter(option => option.value).map(option => option.text)).toEqual(['存在选项属于','全部选项均不属于','包含','不包含','等于','不等于','为空','不为空']);
    fireEvent.change(operator, { target: { value:'containsAll' } });
    expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ children:[expect.objectContaining({ op:'containsAll' })] }));
    onChange.mockClear();
    rerender(<AdvancedFilterBuilder fields={[field]} value={{ type:'group', logic:'and', children:[{ type:'condition', field:'user', op:'setEquals', value:['a'] }] }} onChange={onChange} />);
    const savedOperator = screen.getAllByRole('combobox')[1] as HTMLSelectElement;
    expect(savedOperator.value).toBe('setEquals');
    expect(Array.from(savedOperator.options).filter(option => option.value)).toHaveLength(8);
    expect(savedOperator.selectedOptions[0].text).toBe('等于');
    expect(onChange).not.toHaveBeenCalled();
});

it('uses the Meegle temporal menu and submits day-only equality for timestamp fields', () => {
    const field: EntityFieldDef = {key:'created_at',label:'创建时间',type:'date',dateType:'timestamptz',operators:['between','gte','lte','gt','lt','empty','notEmpty','eq','neq']};
    const changed = vi.fn();
    render(<AdvancedFilterBuilder fields={[field]} value={{type:'group',logic:'and',children:[{type:'condition',field:'created_at',op:'eq'}]}} onChange={changed}/>);
    const operator = screen.getAllByRole('combobox')[1] as HTMLSelectElement;
    expect(Array.from(operator.options).filter(option=>option.value).map(option=>option.text)).toEqual(['等于','不等于','大于','大于等于','小于','小于等于','为空','不为空','在区间']);
    fireEvent.change(screen.getByRole('textbox',{name:'筛选日期'}),{target:{value:'2026-10-23T12:00:00Z'}});
    expect(changed).toHaveBeenLastCalledWith(expect.objectContaining({children:[expect.objectContaining({op:'eq',value:'2026-10-23'})]}));
});

it('searches field names across categories and keeps selection unchanged until choosing a result', () => {
    const changed = vi.fn();
    const fields: EntityFieldDef[] = [
        { key: 'title', label: '需求名称', type: 'text', operators: ['contains'] },
        { key: 'pmo', label: 'PMO', type: 'user', operators: ['eq'] },
        { key: 'priority', label: '优先级', type: 'enum', operators: ['eq'] },
    ];
    render(<FieldTypeSelect fields={fields} data={fields.map(field => ({ value: field.key, label: field.label }))} value="title" onChange={changed} dropdownOpened />);
    fireEvent.click(screen.getByRole('tab', { name: '选择' }));
    fireEvent.change(screen.getByRole('textbox', { name: '搜索筛选字段' }), { target: { value: 'pmo' } });
    const list = within(screen.getByRole('listbox'));
    expect(list.queryByRole('option', { name: '优先级' })).toBeNull();
    expect(list.getByRole('option', { name: 'PMO' })).toBeTruthy();
    expect(changed).not.toHaveBeenCalled();
    fireEvent.change(screen.getByRole('textbox', { name: '搜索筛选字段' }), { target: { value: '不存在的字段' } });
    expect(list.queryAllByRole('option')).toHaveLength(0);
    fireEvent.change(screen.getByRole('textbox', { name: '搜索筛选字段' }), { target: { value: '' } });
    expect(list.getAllByRole('option')).toHaveLength(3);
    fireEvent.click(list.getByRole('option', { name: '优先级' }));
    expect(changed).toHaveBeenCalledWith('priority');
});

it('allows mouse focus and typing in field search inside a header that prevents mousedown', async () => {
    const user = userEvent.setup();
    const fields: EntityFieldDef[] = [
        { key: 'title', label: '需求名称', type: 'text', operators: ['contains'] },
        { key: 'pmo', label: 'PMO', type: 'user', operators: ['eq'] },
    ];
    render(<div onMouseDown={event => event.preventDefault()}><FieldTypeSelect fields={fields} data={fields.map(field => ({ value: field.key, label: field.label }))} value="title" onChange={vi.fn()} dropdownOpened /></div>);
    const search = screen.getByRole('textbox', { name: '搜索筛选字段' });
    await user.click(search);
    expect(document.activeElement).toBe(search);
    await user.keyboard('PMO');
    expect(within(screen.getByRole('listbox')).getByRole('option', { name: 'PMO' })).toBeTruthy();
    expect(within(screen.getByRole('listbox')).queryByRole('option', { name: '需求名称' })).toBeNull();
});

it('starts with the current default field and keeps independent nested group logic', () => {
    const changed = vi.fn();
    const fields: EntityFieldDef[] = [{ key: 'title', label: '需求名称', type: 'text', operators: ['contains'] }];
    function Harness() {
        const [value, setValue] = useState<FilterGroup>({ type: 'group', logic: 'and', children: [] });
        return <AdvancedFilterBuilder fields={fields} value={value} onChange={next => { changed(next); setValue(next); }} />;
    }
    render(<Harness />);
    expect(screen.getByRole('button', { name: '添加条件组' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '添加筛选条件' }));
    expect(changed).toHaveBeenLastCalledWith(expect.objectContaining({ children: [{ type: 'condition', field: 'title', op: 'contains', value: undefined }] }));
    expect(screen.getAllByRole('combobox', { name: '筛选操作符' }).slice(-1)[0]!.hasAttribute('disabled')).toBe(false);
    fireEvent.change(screen.getAllByRole('combobox', { name: '筛选字段' }).slice(-1)[0]!, { target: { value: 'title' } });
    expect(screen.getByPlaceholderText('请输入目标值').hasAttribute('disabled')).toBe(false);
    fireEvent.change(screen.getByPlaceholderText('请输入目标值'), { target: { value: '晨会' } });
    expect(changed).toHaveBeenLastCalledWith(expect.objectContaining({ children: [expect.objectContaining({ field: 'title', op: 'contains', value: '晨会' })] }));
        fireEvent.click(screen.getByRole('button', { name: '添加条件组' }));
    const nested = screen.getByRole('group', { name: '筛选条件组' });
    expect(within(nested).queryByRole('button', { name: /条件逻辑/ })).toBeNull();
    fireEvent.click(within(nested).getByRole('button', { name: '添加筛选条件' }));
    fireEvent.click(within(nested).getByRole('button', { name: '条件逻辑：且，点击切换' }));
    expect(within(nested).getByRole('button', { name: '条件逻辑：或，点击切换' })).toBeTruthy();
    expect(changed.mock.lastCall![0].logic).toBe('and');
    expect(changed.mock.lastCall![0].children[1].logic).toBe('or');
});

it.each([false, true])('combines existing conditions at the selected level while preserving their logic and values (nested=%s)', (nested) => {
    const fields: EntityFieldDef[] = [{ key: 'title', label: '需求名称', type: 'text', operators: ['contains'] }];
    const original: FilterGroup = { type: 'group', logic: 'or', children: [
        { type: 'condition', field: 'title', op: 'contains', value: '原条件 A' },
        { type: 'condition', field: 'title', op: 'contains', value: '原条件 B' },
    ] };
    const changed = vi.fn();
    const sentinel = { type: 'condition' as const, field: 'title', op: 'contains' as const, value: '外层条件' };
    function Harness() {
        const [value, setValue] = useState<FilterGroup>(nested ? { type: 'group', logic: 'or', children: [sentinel, original] } : original);
        return <AdvancedFilterBuilder fields={fields} value={value} onChange={next => { changed(next); setValue(next); }} />;
    }
    render(<Harness />);
    const target = screen.getByRole('group', { name: nested ? '筛选条件组' : '全部筛选条件' });
        fireEvent.click(within(target).getByRole('button', { name: '组合现有条件并添加' }));
    const next = changed.mock.lastCall![0] as FilterGroup;
    const combined = (nested ? next.children[1] : next) as FilterGroup;
    expect(combined.logic).toBe('and');
    expect(combined.children[0]).toEqual(original);
    expect(combined.children[1]).toEqual({ type: 'condition', field: 'title', op: 'contains', value: undefined });
    if (nested) { expect(next.logic).toBe('or'); expect(next.children[0]).toEqual(sentinel); }
    expect(screen.getByDisplayValue('原条件 A')).toBeTruthy();
    expect(screen.getByDisplayValue('原条件 B')).toBeTruthy();
    fireEvent.change(screen.getAllByRole('combobox', { name: '筛选字段' }).slice(-1)[0]!, { target: { value: 'title' } });
    const controls = screen.getAllByPlaceholderText('请输入目标值');
    fireEvent.change(controls[controls.length - 1], { target: { value: '新增条件 C' } });
    const final = changed.mock.lastCall![0] as FilterGroup;
    const finalGroup = (nested ? final.children[1] : final) as FilterGroup;
    expect(finalGroup.children[0]).toEqual(original);
    expect(finalGroup.children[1]).toEqual({ type: 'condition', field: 'title', op: 'contains', value: '新增条件 C' });
});
it('disables combining when the current group has no conditions', () => {
    const changed = vi.fn();
    render(<AdvancedFilterBuilder fields={[]} value={{ type: 'group', logic: 'and', children: [] }} onChange={changed} />);
        const combine = screen.getByRole('button', { name: '组合现有条件并添加' });
    expect(combine.hasAttribute('disabled')).toBe(true);
    fireEvent.click(combine);
    expect(changed).not.toHaveBeenCalled();
});

it('sort fields preserve selection, source scope, duplicate protection and directions', () => {
    const changed = vi.fn();
    const fields: EntityFieldDef[] = [
        { key: 'title', label: '需求名称', type: 'text', operators: ['contains'], sortable: true },
        { key: 'priority', label: '优先级', type: 'enum', operators: ['eq'], sortable: true },
        { key: 'pd', label: 'PD', type: 'user', operators: ['eq'], sortable: true },
        { key: 'view_task__status', label: '任务状态', type: 'enum', operators: ['eq'], sortable: true },
    ];
    render(<ViewFieldPickerContext.Provider value={{ entityLabel: '需求' }}><EntitySortPopover fields={fields} value={[{ field: 'title', order: 'asc' }, { field: 'priority', order: 'desc' }]} onChange={changed} open /></ViewFieldPickerContext.Provider>);
    const picker = screen.getByRole('combobox', { name: '第 1 级排序字段' });
    expect(within(picker).queryByRole('option', { name: '优先级' })).toBeNull();
    expect(within(picker).queryByRole('option', { name: '任务状态' })).toBeNull();
    fireEvent.change(picker, { target: { value: 'pd' } });
    expect(changed).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    expect(changed).toHaveBeenLastCalledWith([{ field: 'pd', order: 'asc' }, { field: 'priority', order: 'desc' }]);
});

it('group fields preserve saved linked labels and prevent duplicate source selections', () => {
    const changed = vi.fn();
    const groupFields: EntityFieldDef[] = [...fields, { key: 'pd', label: 'PD', type: 'user', operators: ['eq'], groupable: true }];
    render(<ViewFieldPickerContext.Provider value={{ entityLabel: '需求' }}><EntityGroupPopover fields={groupFields} value={['priority', 'view_task__status']} onChange={changed} open /></ViewFieldPickerContext.Provider>);
    const first = screen.getByRole('combobox', { name: '第 1 级分组字段' });
    const second = screen.getByRole('combobox', { name: '第 2 级分组字段' });
    expect(within(first).queryByRole('option', { name: '状态/任务' })).toBeNull();
    expect(within(second).getByRole('option', { name: '状态/任务' }).getAttribute('value')).toBe('view_task__status');
    expect(within(second).queryByRole('option', { name: '优先级' })).toBeNull();
    fireEvent.change(second, { target: { value: 'pd' } });
    expect(changed).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    expect(changed).toHaveBeenLastCalledWith(['priority', 'pd']);
});

it('shows a spinner while source metadata loads and removes it once controls are ready', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><ViewCreationConfigEditor entity="projects" spaceId="loading-source" value={{}} onChange={vi.fn()} /></QueryClientProvider>);
    expect(screen.getByRole('status', { name: '正在加载数据配置' })).toBeTruthy();
    expect(await screen.findByRole('button', { name: '筛选' })).toBeTruthy();
    expect(screen.queryByRole('status', { name: '正在加载数据配置' })).toBeNull();
});

it('can retry a failed source metadata load without reopening the dialog', async () => {
    const { loadViewQueryMetadata } = await import('@/views/project-space/requirementManagementQueryAdapter');
    vi.mocked(loadViewQueryMetadata).mockRejectedValueOnce(new Error('offline'));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(<QueryClientProvider client={client}><ViewCreationConfigEditor entity="projects" spaceId="failed-source" value={{}} onChange={vi.fn()} /></QueryClientProvider>);
    expect(await screen.findByRole('alert')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '重试' }));
    expect(await screen.findByRole('button', { name: '筛选' })).toBeTruthy();
    expect(screen.queryByRole('alert')).toBeNull();
});

it.each(['and', 'or'] as const)('hides root logic for a single condition and preserves %s across add and remove', (logic) => {
    const changed = vi.fn();
    const fields: EntityFieldDef[] = [{ key: 'title', label: '名称', type: 'text', operators: ['contains'] }];
    function Harness() {
        const [value, setValue] = useState<FilterGroup>({ type: 'group', logic, children: [{ type: 'condition', field: 'title', op: 'contains', value: '保留值' }] });
        return <AdvancedFilterBuilder fields={fields} value={value} onChange={next => { changed(next); setValue(next); }} />;
    }
    render(<Harness />);
    expect(screen.queryByRole('button', { name: /条件逻辑/ })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '添加筛选条件' }));
    expect(screen.getByRole('button', { name: `条件逻辑：${logic === 'and' ? '且' : '或'}，点击切换` })).toBeTruthy();
    fireEvent.click(screen.getAllByRole('button', { name: '删除筛选条件' })[1]);
    expect(screen.queryByRole('button', { name: /条件逻辑/ })).toBeNull();
    expect(changed).toHaveBeenLastCalledWith(expect.objectContaining({ logic, children: [{ type: 'condition', field: 'title', op: 'contains', value: '保留值' }] }));
});

it.each([false, true])('selects a child business by its path and submits its own id and name (editing=%s)', editing => {
    const onCreate = vi.fn();
    const childCatalog = { ...catalog, businesses: [...catalog.businesses, { id: 'child-business', name: '子业务线', parentId: 'business' }] };
    renderFolder(<ViewFolderDialog catalog={childCatalog} folder={editing ? parent : undefined} submitting={false} onClose={vi.fn()} onCreate={onCreate} />);
    const business = screen.getByRole('combobox', { name: '业务线' });
    fireEvent.click(business);
    fireEvent.click(screen.getByRole('button', { name: '平台' }));
    fireEvent.click(screen.getByRole('button', { name: '子业务线' }));
    fireEvent.click(screen.getByRole('button', { name: editing ? '保存' : '确定' }));
    expect(onCreate).toHaveBeenCalledWith('child-business', '子业务线', undefined, { scope: 'space' });
});

it('keeps an already-used parent expandable without selecting it, and supports searching child names', () => {
    const onCreate = vi.fn();
    const childCatalog = { ...catalog, businesses: [...catalog.businesses, { id: 'child-business', name: '子业务线', parentId: 'business' }] };
    renderFolder(<ViewFolderDialog catalog={childCatalog} submitting={false} onClose={vi.fn()} onCreate={onCreate} />);
    fireEvent.click(screen.getByRole('combobox', { name: '业务线' }));
    const parentOption = screen.getByRole('button', { name: '平台' });
    expect(parentOption.hasAttribute('disabled')).toBe(false); // Parent remains expandable, but cannot be committed.
    fireEvent.click(parentOption);
    expect(screen.queryByRole('button', { name: '仅选择此一级' })).toBeNull();
    expect(screen.getByRole('button', { name: '确定' }).hasAttribute('disabled')).toBe(true);
    fireEvent.change(screen.getByPlaceholderText('搜索业务线'), { target: { value: '子业务线' } });
    fireEvent.click(screen.getByRole('button', { name: '平台' }));
    fireEvent.click(screen.getByRole('button', { name: '子业务线' }));
    fireEvent.click(screen.getByRole('button', { name: '确定' }));
    expect(onCreate).toHaveBeenCalledWith('child-business', '子业务线', undefined, { scope: 'space' });
});

it('allows selecting an available parent that also has children', () => {
    const onCreate = vi.fn();
    const childCatalog = { ...catalog, folders: [], businesses: [...catalog.businesses, { id: 'child-business', name: '子业务线', parentId: 'available' }] };
    renderFolder(<ViewFolderDialog catalog={childCatalog} submitting={false} onClose={vi.fn()} onCreate={onCreate} />);
    fireEvent.click(screen.getByRole('combobox', { name: '业务线' }));
    fireEvent.click(screen.getByRole('button', { name: '新业务线' }));
    expect(screen.getByRole('button', { name: '确定' }).hasAttribute('disabled')).toBe(true);
    fireEvent.click(screen.getByRole('button', { name: '仅选择此一级' }));
    expect(screen.queryByPlaceholderText('搜索业务线')).toBeNull();
    expect(screen.getByRole('button', { name: '确定' }).hasAttribute('disabled')).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: '确定' }));
    expect(onCreate).toHaveBeenCalledWith('available', '新业务线', undefined, { scope: 'space' });
});

it('restores a saved child business and excludes children already used by another folder', () => {
    const childCatalog = { ...catalog, businesses: [...catalog.businesses, { id: 'saved-child', name: '已选子业务线', parentId: 'business' }, { id: 'used-child', name: '已用子业务线', parentId: 'business' }], folders: [...catalog.folders, { ...parent, id: 'edited', businessId: 'saved-child' }, { ...parent, id: 'other', businessId: 'used-child' }] };
    renderFolder(<ViewFolderDialog catalog={childCatalog} folder={childCatalog.folders[1]} submitting={false} onClose={vi.fn()} onCreate={vi.fn()} />);
    expect((screen.getByRole('combobox', { name: '业务线' }) as HTMLSelectElement).value).toBe('saved-child');
    fireEvent.click(screen.getByRole('combobox', { name: '业务线' }));
    fireEvent.click(screen.getByRole('button', { name: '平台' }));
    expect(screen.getByRole('button', { name: '已选子业务线' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: '已用子业务线' })).toBeNull();
});

it('keeps the previous committed child when expanding a different parent without selecting it', () => {
    const onCreate = vi.fn();
    const childCatalog = { ...catalog, folders: [], businesses: [...catalog.businesses, { id: 'saved-child', name: '已选子业务线', parentId: 'business' }, { id: 'other-child', name: '其他子业务线', parentId: 'available' }] };
    renderFolder(<ViewFolderDialog catalog={childCatalog} folder={{ ...parent, id: 'edited', businessId: 'saved-child' }} submitting={false} onClose={vi.fn()} onCreate={onCreate} />);
    fireEvent.click(screen.getByRole('combobox', { name: '业务线' }));
    fireEvent.click(screen.getByRole('button', { name: '新业务线' }));
    expect((screen.getByRole('combobox', { name: '业务线' }) as HTMLSelectElement).value).toBe('saved-child');
    fireEvent.click(screen.getByRole('button', { name: '仅选择此一级' }));
    expect(screen.queryByPlaceholderText('搜索业务线')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    expect(onCreate).toHaveBeenCalledWith('available', '新业务线', undefined, { scope: 'space' });
});

it('keeps folder guidance in field help icons accessible by hover and focus', () => {
    renderFolder(<ViewFolderDialog catalog={catalog} scope="personal" submitting={false} onClose={vi.fn()} onCreate={vi.fn()} />);
    expect(screen.queryByText('个人视图 · 一级文件夹')).toBeNull();
    expect(screen.queryByText('最多 20 字，同级下不可重名。')).toBeNull();
    expect(screen.queryByRole('tooltip')).toBeNull();
    const nameHelp = screen.getByRole('button', { name: '文件夹名称说明' });
    fireEvent.mouseEnter(nameHelp);
    expect(screen.getByRole('tooltip').textContent).toBe('最多 20 字，同级下不可重名。');
    fireEvent.mouseLeave(nameHelp);
    expect(screen.queryByRole('tooltip')).toBeNull();
    const permissionHelp = screen.getByRole('button', { name: '文件夹归属说明' });
    fireEvent.focus(permissionHelp);
    expect(screen.getByRole('tooltip').textContent).toContain('视图的可见范围在视图中单独设置');
    fireEvent.blur(permissionHelp);
    expect(screen.queryByRole('tooltip')).toBeNull();
    expect(screen.getByRole('textbox', { name: '文件夹名称' }).getAttribute('maxlength')).toBe('20');
});

it('keeps the filter panel available across viewport changes', () => {
    const original = HTMLElement.prototype.getBoundingClientRect;
    let top = 400;
    const bounds = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function(this: HTMLElement) {
        return this.hasAttribute('data-filter-trigger') ? { top, bottom: top + 32, left: 0, right: 100, width: 100, height: 32, x: 0, y: top, toJSON: () => ({}) } : original.call(this);
    });
    try {
        render(<AdvancedFilterPopover fields={[]} open onOpenChange={vi.fn()} onChange={vi.fn()} onClear={vi.fn()} onCancel={vi.fn()} onApply={vi.fn()} />);
        expect(screen.getByTestId('advanced-filter-panel')).toBeTruthy();
        top = 100;
        fireEvent(window, new Event('resize'));
        expect(screen.getByTestId('advanced-filter-panel')).toBeTruthy();
    } finally { bounds.mockRestore(); }
});

it('updates color legends immediately when the source entity changes while open', () => {
    const onChange = vi.fn();
    const { rerender } = render(<QueryViewAppearancePopover entity="requirements" color="status" onChange={onChange} />);
    fireEvent.click(screen.getByRole('button', { name: '颜色：按状态' }));
    expect(screen.getByText('设计中')).toBeTruthy();
    rerender(<QueryViewAppearancePopover entity="bugs" color="status" onChange={onChange} />);
    expect(screen.queryByText('设计中')).toBeNull();
    for (const label of ['新建', '处理中', '已解决', '已关闭', '重新打开', '已挂起']) expect(screen.getByText(label)).toBeTruthy();
    rerender(<QueryViewAppearancePopover entity="tasks" color="status" onChange={onChange} />);
    expect(screen.queryByText('已解决')).toBeNull();
    expect(screen.getByText('待处理')).toBeTruthy();
    expect(onChange).not.toHaveBeenCalled();
});

it('creation color settings follow the selected Bug source', async () => {
    renderFolder(<ViewCreationConfigEditor entity="bugs" spaceId="bug-colors" value={{ colorBy: 'status' }} onChange={vi.fn()} />);
    fireEvent.click(await screen.findByRole('button', { name: '颜色：按状态' }));
    expect(screen.getByText('已解决')).toBeTruthy();
    expect(screen.queryByText('设计中')).toBeNull();
    expect(screen.queryByText('待评审')).toBeNull();
});

it('switches all status and type legends between requirement, task and project sources', () => {
    const onChange = vi.fn();
    const { rerender } = render(<QueryViewAppearancePopover entity="requirements" color="status" onChange={onChange} />);
    fireEvent.click(screen.getByRole('button', { name: '颜色：按状态' }));
    const cases = [
        { entity: 'tasks', labels: ['待处理', '处理中', '已完成'], type: '任务' },
        { entity: 'projects', labels: ['待立项', '已立项', '执行中', '验证中', '待结项', '已结项', '已取消', '已终止'], type: '项目' },
        { entity: 'requirements', labels: ['待评审', '设计中', '排期中', '开发中', '测试中', '发布中', '已完成', '已终止'], type: '需求' },
    ];
    for (const entry of cases) {
        rerender(<QueryViewAppearancePopover entity={entry.entity} color="status" onChange={onChange} />);
        expect(screen.getByLabelText('颜色图例').textContent).toBe(entry.labels.join(''));
        rerender(<QueryViewAppearancePopover entity={entry.entity} color="type" onChange={onChange} />);
        expect(screen.getByLabelText('颜色图例').textContent).toBe(entry.type);
    }
    expect(onChange).not.toHaveBeenCalled();
});

it.each([
    { entity: 'tasks' as const, labels: ['待处理', '处理中', '已完成'] },
    { entity: 'projects' as const, labels: ['待立项', '已立项', '执行中', '验证中', '待结项', '已结项', '已取消', '已终止'] },
])('creation color status legend follows the $entity data source', async ({ entity, labels }) => {
    renderFolder(<ViewCreationConfigEditor entity={entity} spaceId={`color-${entity}`} value={{ colorBy: 'status' }} onChange={vi.fn()} />);
    fireEvent.click(await screen.findByRole('button', { name: '颜色：按状态' }));
    expect(screen.getByLabelText('颜色图例').textContent).toBe(labels.join(''));
    expect(screen.queryByText('设计中')).toBeNull();
});

it('shows the selected color rule on the toolbar and restores the unset label when cleared', () => {
    function Harness() {
        const [color, setColor] = useState<QueryViewSettings['color']>('none');
        return <QueryViewAppearancePopover color={color} onChange={setColor} />;
    }
    render(<Harness />);
    fireEvent.click(screen.getByRole('button', { name: '设置颜色' }));
    for (const label of ['按状态', '按优先级', '按工作项类型']) {
        fireEvent.click(screen.getByRole('radio', { name: label }));
        expect(screen.getByRole('button', { name: `颜色：${label}` })).toBeTruthy();
        expect(screen.queryByRole('button', { name: '设置颜色' })).toBeNull();
    }
    fireEvent.click(screen.getByRole('radio', { name: '不设置' }));
    expect(screen.getByRole('button', { name: '设置颜色' })).toBeTruthy();
});

it('selects requirement status for sorting and keeps other sort levels', () => {
    const changed = vi.fn();
    const fields: EntityFieldDef[] = [
        { key: 'title', label: '需求名称', type: 'text', operators: ['contains'], sortable: true },
        { key: 'priority', label: '优先级', type: 'enum', operators: ['eq'], sortable: true },
        { key: 'current_visible_node', label: '需求状态', type: 'enum', operators: ['eq'], sortable: true },
    ];
    render(<ViewFieldPickerContext.Provider value={{ entityLabel: '需求' }}><EntitySortPopover fields={fields} value={[{ field: 'title', order: 'asc' }, { field: 'priority', order: 'desc' }]} onChange={changed} open /></ViewFieldPickerContext.Provider>);
    expect(within(screen.getByRole('combobox', { name: '第 2 级排序字段' })).getByRole('option', { name: '需求状态' })).toBeTruthy();
    fireEvent.change(screen.getByRole('combobox', { name: '第 2 级排序字段' }), { target: { value: 'current_visible_node' } });
    expect(changed).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    expect(changed).toHaveBeenLastCalledWith([{ field: 'title', order: 'asc' }, { field: 'current_visible_node', order: 'desc' }]);
});

it('searches requirement status by its visible label in the sorting field picker', () => {
    const fields: EntityFieldDef[] = [
        { key: 'title', label: '需求名称', type: 'text', operators: ['contains'], sortable: true },
        { key: 'current_visible_node', label: '需求状态', type: 'enum', operators: ['eq'], sortable: true },
    ];
    render(<FieldTypeSelect fields={fields} data={fields.map(f => ({ value: f.key, label: f.label }))} aria-label="排序字段" searchAriaLabel="搜索排序字段" onChange={vi.fn()} dropdownOpened />);
    fireEvent.change(screen.getByRole('textbox', { name: '搜索排序字段' }), { target: { value: '需求状态' } });
    const picker = screen.getByRole('listbox');
    expect(within(picker).getByRole('option', { name: '需求状态' })).toBeTruthy();
    expect(within(picker).queryByRole('option', { name: '需求名称' })).toBeNull();
});

it('keeps requirement status sorting through schema mapping, save, reopen and search', async () => {
    const adapter = await vi.importActual<typeof import('@/views/project-space/requirementManagementQueryAdapter')>('@/views/project-space/requirementManagementQueryAdapter');
    const metadata: import('@/api/queryPlatformApi').QueryPlatformSchema = { entity: 'requirement', fieldGroups: [{ dataType: 'enum', displayName: '选择', fields: [{ key: 'current_visible_node', label: '需求状态', dataType: 'enum', capability: { filterable: true, filterUIVisible: true, sortable: true, operators: [{ operator: 'equals', displayName: '等于' }] } }] }] };
    const fields = adapter.mapQuerySchemaToFields(metadata);
    expect(fields[0].sortable).toBe(true);
    for (const order of ['asc', 'desc'] as const) {
        const saved = adapter.buildPatchViewPayload({ config: { sort: [{ field: 'current_visible_node', order }] } }, { spaceId: 's' }, fields);
        expect(saved.sort).toEqual([{ key: 'current_visible_node', direction: order }]);
        const reopened = adapter.mapQueryViewDto({ id: 'v', name: '状态排序', entity: 'requirement', scope: 'space', visibility: 'all', createdAt: 1, updatedAt: 1, sort: saved.sort }, { spaceId: 's' });
        const result = adapter.buildQueryEntitySearchRequest('requirement', { config: reopened.config, spaceIds: ['s'], pageSize: 20 }, fields);
        expect(result.request.sort).toEqual(saved.sort);
        expect(result.warnings).toEqual([]);
    }
});

it('preserves existing related schedule conditions while relation entry is hidden', () => {
    const applied = vi.fn();
    const nodes: EntityFieldDef = { key: 'related_nodes', label: '需求节点', type: 'relation', operators: ['any', 'none', 'all', 'empty'], related: { entity: 'requirement_node', fields: [
        { key: 'title', label: '节点名称', type: 'text', operators: ['contains'] },
        { key: 'schedule_start_at', label: '排期开始时间', type: 'date', operators: ['empty', 'notEmpty'] },
        { key: 'schedule_end_at', label: '排期结束时间', type: 'date', operators: ['empty', 'notEmpty'] },
    ] } };
    function Harness() {
        const [value, setValue] = useState<FilterGroup>({ type: 'group', logic: 'and', children: [{ type: 'condition', field: 'related_nodes', op: 'any', value: { type: 'group', logic: 'and', children: [{ type: 'condition', field: 'title', op: 'contains', value: '' }] } }] });
        return <ViewFieldPickerContext.Provider value={{ entityLabel: '需求' }}><AdvancedFilterPopover fields={[nodes]} value={value} onChange={setValue} open onOpenChange={vi.fn()} onClear={vi.fn()} onCancel={vi.fn()} onApply={() => applied(value)} /></ViewFieldPickerContext.Provider>;
    }
    render(<Harness />);
    const children = screen.getByLabelText('需求节点的子条件');
    fireEvent.change(within(children).getByPlaceholderText('请输入目标值'), { target: { value: '测试' } });
    for (const label of ['排期开始时间', '排期结束时间']) {
        fireEvent.click(within(children).getByRole('button', { name: '添加筛选条件' }));
        const pickers = within(children).getAllByRole('combobox', { name: '筛选字段' });
        fireEvent.change(pickers[pickers.length - 1], { target: { value: label === '排期开始时间' ? 'schedule_start_at' : 'schedule_end_at' } });
    }
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenCalledWith(expect.objectContaining({ children: [expect.objectContaining({ field: 'related_nodes', op: 'any', value: expect.objectContaining({ logic: 'and', children: [
        expect.objectContaining({ field: 'title', op: 'contains', value: '测试' }),
        expect.objectContaining({ field: 'schedule_start_at', op: 'empty' }),
        expect.objectContaining({ field: 'schedule_end_at', op: 'empty' }),
    ] }) })] }));
});

it('hides relation fields from categories, all options and child-label search', () => {
    const nodes: EntityFieldDef = { key: 'related_nodes', label: '需求节点', type: 'relation', operators: ['any'], related: { entity: 'requirement_node', fields: [
        { key: 'schedule_start_at', label: '排期开始时间', type: 'date', operators: ['empty'] },
        { key: 'schedule_end_at', label: '排期结束时间', type: 'date', operators: ['empty'] },
    ] } };
    render(<FieldTypeSelect fields={[nodes]} data={[{ value: nodes.key, label: nodes.label }]} aria-label="筛选字段" onChange={vi.fn()} dropdownOpened />);
    expect(within(screen.getByRole('listbox')).queryByRole('option', { name: '需求节点' })).toBeNull();
    fireEvent.change(screen.getByRole('textbox', { name: '搜索筛选字段' }), { target: { value: '排期' } });
    expect(screen.queryByRole('tab', { name: '关系' })).toBeNull();
    expect(within(screen.getByRole('listbox')).queryByRole('option', { name: '需求节点' })).toBeNull();
});

it('empty testing schedule keeps node name and both empty dates in one predicate through save and reopen', async () => {
    const { buildPatchViewPayload, mapQueryViewDto, buildQueryEntitySearchRequest } = await vi.importActual<typeof import('@/views/project-space/requirementManagementQueryAdapter')>('@/views/project-space/requirementManagementQueryAdapter');
    const fields: EntityFieldDef[] = [{ key: 'related_nodes', label: '需求节点', type: 'relation', operators: ['any'], related: { entity: 'requirement_node', fields: [
        { key: 'title', label: '节点名称', type: 'text', operators: ['contains'] },
        { key: 'schedule_start_at', label: '排期开始时间', type: 'date', operators: ['empty'] },
        { key: 'schedule_end_at', label: '排期结束时间', type: 'date', operators: ['empty'] },
    ] } }];
    const filter = { type: 'group' as const, logic: 'and' as const, children: [{ type: 'condition' as const, field: 'related_nodes', op: 'any' as const, value: { type: 'group', logic: 'and', children: [
        { type: 'condition', field: 'title', op: 'contains', value: '测试' },
        { type: 'condition', field: 'schedule_start_at', op: 'empty' },
        { type: 'condition', field: 'schedule_end_at', op: 'empty' },
    ] } }] };
    const saved = buildPatchViewPayload({ config: { filter } }, { spaceId: 's' }, fields);
    expect(saved.filter).toEqual({ field: 'related_nodes', operator: 'any', value: { logic: 'and', children: [
        { field: 'title', operator: 'contains', value: '测试' },
        { field: 'schedule_start_at', operator: 'is_empty' },
        { field: 'schedule_end_at', operator: 'is_empty' },
    ] } });
    const reopened = mapQueryViewDto({ id: 'v', name: '测试未排期', entity: 'requirement', scope: 'space', visibility: 'all', createdAt: 1, updatedAt: 1, filter: saved.filter }, { spaceId: 's' });
    const result = buildQueryEntitySearchRequest('requirement', { config: reopened.config, spaceIds: ['s'], pageSize: 20 }, fields);
    expect(result.warnings).toEqual([]);
    expect(result.request.filter).toEqual(saved.filter);
});


it('focuses field search on open and reopening so typing can start immediately', async () => {
    const fields: EntityFieldDef[] = [{ key: 'title', label: '需求名称', type: 'text', operators: ['contains'] }];
    const props = { fields, data: [{ value: 'title', label: '需求名称' }], onChange: vi.fn() };
    const { rerender } = render(<FieldTypeSelect {...props} dropdownOpened />);
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('textbox', { name: '搜索筛选字段' })));
    fireEvent.change(document.activeElement!, { target: { value: '名称' } });
    expect((document.activeElement as HTMLInputElement).value).toBe('名称');
    rerender(<FieldTypeSelect {...props} dropdownOpened={false} />);
    rerender(<FieldTypeSelect {...props} dropdownOpened />);
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('textbox', { name: '搜索筛选字段' })));
});


it('date shortcuts change symbolic values, accept day counts and return to a custom date', async () => {
    const changed = vi.fn();
    const field: EntityFieldDef = { key: 'created_at', label: '创建时间', type: 'date', dateType: 'timestamptz', operators: ['eq', 'neq', 'empty', 'between'] };
    function Harness() {
        const [value, setValue] = useState<FilterGroup>({ type: 'group', logic: 'and', children: [{ type: 'condition', field: 'created_at', op: 'eq', value: '2026-10-29' }] });
        return <AdvancedFilterBuilder fields={[field]} value={value} onChange={(next) => { changed(next); setValue(next); }} />;
    }
    render(<Harness />);
    fireEvent.change(screen.getByRole('combobox', { name: '日期快捷选择' }), { target: { value: 'this_week' } });
    expect(changed.mock.lastCall?.[0].children[0].value).toEqual({ relative: 'this_week' });
    fireEvent.change(screen.getByRole('combobox', { name: '日期快捷选择' }), { target: { value: 'past_days' } });
    expect(changed.mock.lastCall?.[0].children[0].value).toEqual({ relative: 'past_days', days: 7 });
    fireEvent.change(screen.getByRole('spinbutton', { name: '天数' }), { target: { value: '14' } });
    expect(changed.mock.lastCall?.[0].children[0].value).toEqual({ relative: 'past_days', days: 14 });
    fireEvent.change(screen.getByRole('combobox', { name: '日期快捷选择' }), { target: { value: 'custom' } });
    expect(changed.mock.lastCall?.[0].children[0].value).toBeUndefined();
    expect(screen.queryByRole('spinbutton', { name: '天数' })).toBeNull();
});


it('uses uniform ascending and descending labels for status and other fields', () => {
    const changed = vi.fn();
    const fields: EntityFieldDef[] = [
        { key: 'current_visible_node', label: '需求状态', type: 'enum', operators: ['eq'], sortable: true },
        { key: 'priority', label: '优先级', type: 'enum', operators: ['eq'], sortable: true },
    ];
    render(<ViewFieldPickerContext.Provider value={{ entityLabel: '需求' }}><EntitySortPopover fields={fields} value={[{ field: 'current_visible_node', order: 'asc' }, { field: 'priority', order: 'asc' }]} onChange={changed} open /></ViewFieldPickerContext.Provider>);
    expect(screen.getAllByRole('radio', { name: /^升序$/ }).map(button => button.getAttribute('aria-checked'))).toEqual(['true', 'true']);
    expect(screen.getAllByRole('radio', { name: /^降序$/ }).map(button => button.getAttribute('aria-checked'))).toEqual(['false', 'false']);
});


it.each([false, true])('omits personal folder access controls and preserves existing grants (editing=%s)', (editing) => {
    const onCreate = vi.fn();
    const folder = { ...parent, scope: 'personal' as const, readUserIds: ['reader'], writeUserIds: ['writer'] };
    renderFolder(<ViewFolderDialog catalog={catalog} scope="personal" folder={editing ? folder : undefined} submitting={false} onClose={vi.fn()} onCreate={onCreate} />);
    expect(screen.queryByText('可访问人员')).toBeNull();
    expect(screen.queryByTestId('folder-user-select')).toBeNull();
    fireEvent.change(screen.getByRole('textbox', { name: '文件夹名称' }), { target: { value: '个人目录' } });
    fireEvent.click(screen.getByRole('button', { name: editing ? '保存' : '确定' }));
    expect(onCreate).toHaveBeenCalledWith('', '个人目录', undefined, {
        scope: 'personal', readUserIds: editing ? ['reader'] : [], writeUserIds: editing ? ['writer'] : [],
    });
});


it('keeps only scalar fields selectable in the view field picker', () => {
    const fields: EntityFieldDef[] = [
        { key: 'title', label: '需求名称', type: 'text', operators: ['contains'] },
        { key: 'related_bugs', label: '关联 BUG', type: 'relation', operators: ['any'] },
        { key: 'related_requirements', label: '关联需求', type: 'other', operators: ['any'], related: { entity: 'requirement', fields: [] } },
    ];
    render(<ViewFieldPickerContext.Provider value={{ entityLabel: '需求' }}><ViewFieldPicker fields={fields} mode="filter" onChange={vi.fn()} /></ViewFieldPickerContext.Provider>);
    fireEvent.click(screen.getByRole('button', { name: '请选择筛选字段' }));
    expect(screen.getByRole('button', { name: '需求名称' })).toBeTruthy();
    expect(screen.queryByRole('tab', { name: '关系' })).toBeNull();
    expect(screen.queryByRole('button', { name: '关联 BUG' })).toBeNull();
    expect(screen.queryByRole('button', { name: '关联需求' })).toBeNull();
    fireEvent.change(screen.getByRole('textbox', { name: '搜索字段' }), { target: { value: '关联' } });
    expect(screen.getByText('暂无匹配字段')).toBeTruthy();
});


it('PMO can create a space child but cannot switch a new root to space', () => {
    const pmoCatalog = { ...catalog, canCreateRoot: false, canCreateSpaceView: true };
    const onCreate = vi.fn();
    const root = renderFolder(<ViewFolderDialog catalog={pmoCatalog} scope="personal" submitting={false} onClose={vi.fn()} onCreate={onCreate} />);
    expect(within(screen.getByRole('combobox', { name: '文件夹归属' })).queryByRole('option', { name: '空间' })).toBeNull();
    expect((screen.getByRole('combobox', { name: '文件夹归属' }) as HTMLSelectElement).value).toBe('personal');
    root.unmount();
    renderFolder(<ViewFolderDialog catalog={pmoCatalog} parent={parent} submitting={false} onClose={vi.fn()} onCreate={onCreate} />);
    fireEvent.change(screen.getByRole('textbox', { name: '文件夹名称' }), { target: { value: 'PMO二级' } });
    fireEvent.click(screen.getByRole('button', { name: '确定' }));
    expect(onCreate).toHaveBeenCalledWith(parent.businessId, 'PMO二级', parent.id, { scope: 'space' });
});

it.each([
    ['space admin', true, true, false, ['空间', '个人']],
    ['super admin', true, true, true, ['空间', '个人']],
    ['PMO root', false, true, false, ['个人']],
    ['PMO child', false, true, true, ['空间', '个人']],
    ['member root', false, false, false, ['个人']],
    ['member child', false, false, true, ['个人']],
] as const)('filters folder ownership choices for %s', (_role, canCreateRoot, canCreateSpaceView, child, choices) => {
    const personal = { ...parent, id: 'personal-root', scope: 'personal' as const, ownerId: 'me' };
    renderFolder(<ViewFolderDialog catalog={{ ...catalog, folders: [parent, personal], canCreateRoot, canCreateSpaceView }} parent={child ? personal : undefined} submitting={false} onClose={vi.fn()} onCreate={vi.fn()} />);
    expect(within(screen.getByRole('combobox', { name: '文件夹归属' })).getAllByRole('option').map(option => option.textContent).filter(Boolean)).toEqual(choices);
    if (!canCreateRoot) expect((screen.getByRole('combobox', { name: '文件夹归属' }) as HTMLSelectElement).value).toBe('personal');
});

it('PMO switches child ownership and submits the matching root without maintenance permission', () => {
    const personal = { ...parent, id: 'personal-root', scope: 'personal' as const, ownerId: 'me', businessId: '' };
    const space = { ...parent, canMaintain: false, canCreateChild: true };
    const onCreate = vi.fn();
    renderFolder(<ViewFolderDialog catalog={{ ...catalog, folders: [space, personal], canCreateRoot: false, canCreateSpaceView: true }} parent={personal} submitting={false} onClose={vi.fn()} onCreate={onCreate} />);
    fireEvent.change(screen.getByRole('textbox', { name: '文件夹名称' }), { target: { value: '二级' } });
    fireEvent.change(screen.getByRole('combobox', { name: '文件夹归属' }), { target: { value: 'space' } });
    expect((screen.getByRole('combobox', { name: '上级文件夹' }) as HTMLSelectElement).value).toBe(space.id);
    fireEvent.click(screen.getByRole('button', { name: '确定' }));
    expect(onCreate).toHaveBeenLastCalledWith(space.businessId, '二级', space.id, { scope: 'space' });
    fireEvent.change(screen.getByRole('combobox', { name: '文件夹归属' }), { target: { value: 'personal' } });
    fireEvent.click(screen.getByRole('button', { name: '确定' }));
    expect(onCreate).toHaveBeenLastCalledWith('', '二级', personal.id, { scope: 'personal' });
});

it('blocks child creation when the selected ownership has no eligible root', () => {
    renderFolder(<ViewFolderDialog catalog={catalog} parent={parent} submitting={false} onClose={vi.fn()} onCreate={vi.fn()} />);
    fireEvent.change(screen.getByRole('textbox', { name: '文件夹名称' }), { target: { value: '二级' } });
    fireEvent.change(screen.getByRole('combobox', { name: '文件夹归属' }), { target: { value: 'personal' } });
    expect(screen.getByRole('button', { name: '确定' }).hasAttribute('disabled')).toBe(true);
});
