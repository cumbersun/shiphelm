import { mapQuerySchemaToFields } from '@/views/project-space/requirementManagementQueryAdapter';
import { AppliedFilterSummary } from './AppliedFilterSummary';
import { useState } from 'react';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { ThemeProvider } from '@gate/gate-ui';
import { AdvancedFilterPopover } from './AdvancedFilterPopover';
import { getFilterValueError, hasInvalidFilterValues } from './filterEditing';
import type { EntityFieldDef, FilterGroup } from './advancedEntityTypes';

vi.mock('@gate/gate-ui', async (importOriginal) => ({ ...await importOriginal<object>(), showNotification: vi.fn() }));
vi.unmock('@gate/popover');
const fields: EntityFieldDef[] = [
    { key: 'title', label: '需求名称', type: 'text', operators: ['contains', 'empty'] },
    { key: 'status', label: '状态', type: 'enum', operators: ['in', 'notIn'], options: [{ value: 'active', label: '进行中' }, { value: 'done', label: '已完成' }] },
    { key: 'date', label: '创建时间', type: 'date', operators: ['between'] },
    { key: 'num', label: '数量', type: 'number', operators: ['eq'] },
    { key: 'people', label: '参与人', type: 'user', operators: ['in'], options: [{ value: 'a', label: '产品设计负责人长名称' }, { value: 'b', label: '研发负责人' }] },
    { key: 'business', label: '业务线', type: 'relation', operators: ['in'], options: [{ value: 'space', label: '空间', nonSelectable: true, children: [{ value: 'one', label: '业务线一' }, { value: 'two', label: '业务线二' }] }] },
    { key: 'mine', label: '我创建的', type: 'mine', operators: ['eq'] },
    ...mapQuerySchemaToFields({ entity: 'requirement', fieldGroups: [{ dataType: 'boolean', displayName: '布尔', fields: [{ key: 'requires_translation', label: '需要翻译', dataType: 'boolean', capability: { filterable: true, filterUIVisible: true, groupable: true, operators: [{ operator: 'equals' }, { operator: 'not_equals' }, { operator: 'is_empty' }] } }] }] }),
    { key: 'group_only_probe', label: '仅分组字段', type: 'text', groupOnly: true, groupable: true, operators: ['empty'] },
];
const initial: FilterGroup = { type: 'group', logic: 'and', children: [{ type: 'condition', field: 'title', op: 'contains', value: 'Workflow' }] };
const applied = vi.fn();
function Harness({ initialValue }: { initialValue?: FilterGroup }) {
    const [value, setValue] = useState(initialValue);
    const [draft, setDraft] = useState(initialValue);
    const [open, setOpen] = useState(false);
    return <ThemeProvider><AdvancedFilterPopover fields={fields} open={open} appliedValue={value} value={draft}
        onOpenChange={(next) => { setOpen(next); if (next) setDraft(value); }} onChange={setDraft}
        onClear={() => setDraft(undefined)} onCancel={() => { setDraft(value); setOpen(false); }}
        onApply={() => { applied(draft); setValue(draft); }} /></ThemeProvider>;
}
beforeEach(() => {
    applied.mockClear();
    vi.stubGlobal('matchMedia', vi.fn((media: string) => ({ matches: false, media,
        addListener: vi.fn(), removeListener: vi.fn(), addEventListener: vi.fn(), removeEventListener: vi.fn() })));
});
afterEach(() => vi.unstubAllGlobals());

it('portals searchable fields outside the editor and keeps selection in the draft', async () => {
    const user = userEvent.setup();
    render(<Harness initialValue={initial} />);
    await user.click(screen.getByRole('button', { name: '筛选 (1)' }));
    await user.click(screen.getByRole('textbox', { name: '筛选字段' }));
    const search = screen.getAllByPlaceholderText('搜索字段')[0];
    expect(screen.getByRole('dialog', { name: '设置筛选条件' }).contains(search)).toBe(false);
    await user.type(search, '状态');
    await user.click(screen.getByRole('option', { name: '状态' }));
    expect((screen.getByRole('textbox', { name: '筛选字段' }) as HTMLInputElement).value).toBe('状态');
    expect(screen.getByRole('dialog', { name: '设置筛选条件' })).toBeTruthy();
    expect(applied).not.toHaveBeenCalled();
});

it('keeps applied count while clearing the draft, cancels without committing, and only applies explicitly', async () => {
    render(<Harness initialValue={initial} />);
    fireEvent.click(screen.getByRole('button', { name: '筛选 (1)' }));
    fireEvent.click(screen.getByRole('button', { name: '清空全部条件' }));
    expect(screen.getByRole('button', { name: '筛选 (1)' })).toBeTruthy();
    expect(screen.getByText('未应用修改')).toBeTruthy();
    expect(applied).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    fireEvent.click(screen.getByRole('button', { name: '筛选 (1)' }));
    expect((screen.getByRole('textbox', { name: '需求名称目标值' }) as HTMLInputElement).value).toBe('Workflow');
    fireEvent.click(screen.getByRole('button', { name: '清空全部条件' }));
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenCalledWith(undefined);
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(screen.getByRole('button', { name: '筛选' })).toBeTruthy();
});

it('rejects a blank draft without inflating the count and focuses the invalid value', async () => {
    render(<Harness />);
    fireEvent.click(screen.getByRole('button', { name: '筛选' }));
    fireEvent.click(screen.getByRole('button', { name: '添加筛选条件' }));
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    expect(screen.getByRole('alert').textContent).toBe('请填写或选择目标值');
    expect(applied).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: '筛选' })).toBeTruthy();
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('textbox', { name: '需求名称目标值' })));
    fireEvent.change(screen.getByRole('textbox', { name: '需求名称目标值' }), { target: { value: '新的条件' } });
    fireEvent.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenCalledTimes(1);
});

it('dismisses only the nested menu on first Escape and restores trigger focus after second Escape', async () => {
    const user = userEvent.setup();
    render(<Harness initialValue={initial} />);
    await user.click(screen.getByRole('button', { name: '筛选 (1)' }));
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('dialog')));
    await user.tab();
    expect(document.activeElement?.getAttribute('aria-label')).toBe('筛选字段');
    await user.click(screen.getByRole('textbox', { name: '筛选字段' }));
    expect(await screen.findByRole('option', { name: '状态' })).toBeTruthy();
    await user.keyboard('{Escape}');
    expect(screen.getByRole('dialog')).toBeTruthy();
    await waitFor(() => expect(screen.queryByRole('option', { name: '状态' })).toBeNull());
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '筛选 (1)' }));
    expect(applied).not.toHaveBeenCalled();
});

it('validates nested values and incomplete ranges but accepts zero, false, mine and empty operators', () => {
    for (const value of [undefined, null, '', '  ', []]) {
        expect(getFilterValueError({ type: 'condition', field: 'title', op: 'contains', value }, fields)).toBeTruthy();
    }
    for (const [field, op, value] of [['num', 'eq', 0], ['mine', 'eq', false], ['title', 'empty', undefined]] as const) {
        expect(getFilterValueError({ type: 'condition', field, op, value }, fields)).toBeUndefined();
    }
    expect(hasInvalidFilterValues({ type: 'group', logic: 'or', children: [{ type: 'group', logic: 'and', children: [
        { type: 'condition', field: 'date', op: 'between', value: ['2026-10-01', null] },
    ] }] }, fields)).toBe(true);
    expect(getFilterValueError({ type: 'condition', field: 'date', op: 'between', value: ['2026-10-01', '2026-10-28'] }, fields)).toBeUndefined();
});

it('closes the calendar before the filter panel on Escape', async () => {
    const user = userEvent.setup();
    render(<Harness initialValue={{ type: 'group', logic: 'and', children: [
        { type: 'condition', field: 'date', op: 'between', value: ['2026-10-01', '2026-10-28'] },
    ] }} />);
    await user.click(screen.getByRole('button', { name: '筛选 (1)' }));
    await user.click(screen.getByPlaceholderText('开始日期 - 结束日期'));
    expect(await screen.findByRole('button', { name: 'Previous year' })).toBeTruthy();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Previous year' })).toBeNull());
    expect(screen.getByTestId('advanced-filter-panel')).toBeTruthy();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByTestId('advanced-filter-panel')).toBeNull());
});

it('preserves nested AND/OR groups and discards removals when dismissed outside', async () => {
    const user = userEvent.setup();
    render(<><Harness initialValue={initial} /><button>面板外操作</button></>);
    await user.click(screen.getByRole('button', { name: '筛选 (1)' }));
    await user.click(screen.getByRole('button', { name: '添加条件组' }));
    await user.type(screen.getAllByRole('textbox', { name: '需求名称目标值' })[1], '需求');
    await user.click(screen.getAllByRole('button', { name: '添加筛选条件' })[0]);
    await user.type(screen.getAllByRole('textbox', { name: '需求名称目标值' })[2], '设计');
    await user.click(screen.getAllByRole('button', { name: '条件逻辑：且，点击切换' })[1]);
    expect(screen.getByRole('button', { name: '条件逻辑：或，点击切换' })).toBeTruthy();
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenLastCalledWith({ ...initial, children: [...initial.children,
        { type: 'group', logic: 'or', children: [
            { type: 'condition', field: 'title', op: 'contains', value: '需求' },
            { type: 'condition', field: 'title', op: 'contains', value: '设计' },
        ] },
    ] });
    await user.click(screen.getByRole('button', { name: '筛选 (3)' }));
    await user.click(screen.getByRole('button', { name: '删除组' }));
    await user.click(screen.getByRole('button', { name: '面板外操作' }));
    await waitFor(() => expect(screen.queryByTestId('advanced-filter-panel')).toBeNull());
    await user.click(screen.getByRole('button', { name: '筛选 (3)' }));
    expect(screen.getByRole('button', { name: '删除组' })).toBeTruthy();
    expect(applied).toHaveBeenCalledTimes(1);
});

it('summarizes selected people without losing values and allows removing them through the menu', async () => {
    const user = userEvent.setup();
    render(<Harness initialValue={{ type: 'group', logic: 'and', children: [
        { type: 'condition', field: 'people', op: 'in', value: ['a', 'b'] },
    ] }} />);
    await user.click(screen.getByRole('button', { name: '筛选 (1)' }));
    const target = screen.getByRole('button', { name: '产品设计负责人长名称, 研发负责人' });
    expect(target.closest('.filter-multi-target')!.querySelectorAll('.filter-selected-tag')).toHaveLength(2);
    expect(target.closest('.filter-multi-target')!.textContent).toContain('研发负责人');
    expect(target.title).toBe('产品设计负责人长名称、研发负责人');
    await user.click(target);
    await user.click(await screen.findByRole('option', { name: '研发负责人' }));
    await user.keyboard('{Escape}');
    expect(screen.getByRole('button', { name: '产品设计负责人长名称' }).closest('.filter-multi-target')!.querySelectorAll('.filter-selected-tag')).toHaveLength(1);
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied.mock.lastCall?.[0].children[0].value).toEqual(['a']);
});

it('shows four previews and opens all conditions in a popover without editing', () => {
    const edit = vi.fn();
    render(<AppliedFilterSummary fields={fields} onEdit={edit} value={{ type: 'group', logic: 'or', children: [
        { type: 'condition', field: 'title', op: 'contains', value: 'A' },
        { type: 'condition', field: 'title', op: 'contains', value: 'B' },
        { type: 'condition', field: 'title', op: 'contains', value: 'C' },
        { type: 'condition', field: 'title', op: 'contains', value: 'D' },
        { type: 'condition', field: 'title', op: 'contains', value: 'E' },
    ] }} />);
    expect(screen.getAllByRole('button', { name: /^编辑筛选/ })).toHaveLength(4);
    expect(screen.getAllByText('或')[0]).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '展开全部（5条条件）' }));
    expect(edit).not.toHaveBeenCalled();
    expect(within(screen.getByRole('region', { name: '全部已应用条件' })).getAllByRole('button', { name: /^编辑筛选/ })).toHaveLength(5);
    const target = within(screen.getByRole('region', { name: '全部已应用条件' })).getByRole('button', { name: '编辑筛选：需求名称包含：C' });
    fireEvent.click(target);
    expect(edit).toHaveBeenCalledWith([2], screen.getByRole('button', { name: '展开全部（5条条件）' }));
    expect(screen.getAllByRole('button', { name: /^编辑筛选/ })).toHaveLength(4);
});


it('searches static multi options, preserves selected tags, and returns focus from the portal on Escape', async () => {
    const user = userEvent.setup();
    render(<Harness initialValue={{ type: 'group', logic: 'and', children: [
        { type: 'condition', field: 'status', op: 'in', value: ['active'] },
    ] }} />);
    await user.click(screen.getByRole('button', { name: '筛选 (1)' }));
    const target = screen.getByRole('button', { name: '进行中' });
    expect(target.closest('.filter-multi-target')!.querySelectorAll('.filter-selected-tag')).toHaveLength(1);
    await user.click(target.closest('.filter-multi-target')!.querySelector('.filter-value-tag')!);
    await user.type(screen.getAllByPlaceholderText('搜索目标值')[0], '不匹配');
    expect(screen.queryByRole('option', { name: '进行中' })).toBeNull();
    expect(screen.getByRole('button', { name: '进行中' })).toBeTruthy();
    await user.clear(screen.getAllByPlaceholderText('搜索目标值')[0]);
    expect(await screen.findByRole('option', { name: '进行中' })).toBeTruthy();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(document.activeElement).toBe(target));
    expect(screen.getByTestId('advanced-filter-panel')).toBeTruthy();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByTestId('advanced-filter-panel')).toBeNull());
    expect(applied).not.toHaveBeenCalled();
});


it.each([
    ['status', 'active', 'done', '进行中', '已完成'],
    ['people', 'a', 'b', '产品设计负责人长名称', '研发负责人'],
    ['business', 'one', 'two', '业务线一', '业务线二'],
])('removes only the clicked %s tag from the draft without opening or applying, and cancel restores it', async (field, first, second, firstLabel, secondLabel) => {
    const user = userEvent.setup();
    render(<Harness initialValue={{ type: 'group', logic: 'and', children: [
        { type: 'condition', field, op: 'in', value: [first, second] },
    ] }} />);
    await user.click(screen.getByRole('button', { name: '筛选 (1)' }));
    await user.click(screen.getByRole('button', { name: `移除${firstLabel}` }));
    expect(screen.queryByRole('button', { name: `移除${firstLabel}` })).toBeNull();
    expect(screen.getByRole('button', { name: secondLabel }).getAttribute('aria-expanded')).toBe('false');
    expect(screen.queryByRole('option')).toBeNull();
    expect(screen.queryByRole('tooltip')).toBeNull();
    expect(applied).not.toHaveBeenCalled();
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: `移除${secondLabel}` })));
    await user.click(screen.getByRole('button', { name: '取消' }));
    await user.click(screen.getByRole('button', { name: '筛选 (1)' }));
    expect(screen.getByRole('button', { name: `移除${firstLabel}` })).toBeTruthy();
    await user.click(screen.getByRole('button', { name: `移除${secondLabel}` }));
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied.mock.lastCall?.[0].children[0].value).toEqual([first]);
});

it('tabs to remove buttons, supports Enter and Space, and focuses the empty trigger after the last removal', async () => {
    const user = userEvent.setup();
    render(<Harness initialValue={{ type: 'group', logic: 'and', children: [
        { type: 'condition', field: 'status', op: 'in', value: ['active', 'done'] },
    ] }} />);
    await user.click(screen.getByRole('button', { name: '筛选 (1)' }));
    await user.tab();
    await user.tab();
    await user.tab();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '进行中, 已完成' }));
    await user.tab();
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '移除进行中' }));
    await user.keyboard('{Enter}');
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '移除已完成' })));
    expect(screen.getByRole('button', { name: '已完成' }).getAttribute('aria-expanded')).toBe('false');
    await user.keyboard(' ');
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '请选择目标值' })));
    expect(screen.getByRole('button', { name: '请选择目标值' }).getAttribute('aria-expanded')).toBe('false');
    expect(applied).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(screen.getByRole('alert').textContent).toBe('请填写或选择目标值');
    expect(applied).not.toHaveBeenCalled();
});


it('counts leaf conditions, displays multi tags and local dates, and expands values without editing', async () => {
    const edit = vi.fn();
    const user = userEvent.setup();
    const value: FilterGroup = { type: 'group', logic: 'and', children: [
        { type: 'condition', field: 'status', op: 'in', value: ['active', 'done', 'other'], dicts: { other: '待评审' } },
        { type: 'group', logic: 'or', children: [
            { type: 'condition', field: 'date', op: 'between', value: [new Date(2026, 9, 1).toISOString(), new Date(2026, 9, 28).toISOString()] },
            { type: 'condition', field: 'title', op: 'empty' },
        ] },
    ] };
    const view = render(<AppliedFilterSummary fields={fields} value={value} onEdit={edit} />);
    expect(screen.getByRole('button', { name: '展开全部（3条条件）' })).toBeTruthy();
    expect(screen.getByRole('button', { name: '编辑条件组：任一满足 · 2条条件' })).toBeTruthy();
    expect(screen.queryByText('待评审')).toBeNull();
    expect(screen.getByText('进行中').closest('.filter-value-tag')).toBeTruthy();
    const more = screen.getByRole('button', { name: '展开状态的多选值' });
    more.focus();
    await user.keyboard('{Enter}');
    expect(screen.getByText('待评审')).toBeTruthy();
    expect(edit).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: '展开全部（3条条件）' }));
    const region = screen.getByRole('region', { name: '全部已应用条件' });
    expect(within(region).getByText('2026/10/01')).toBeTruthy();
    expect(within(region).getByText('2026/10/28')).toBeTruthy();
    expect(within(region).getByText('且')).toBeTruthy();
    expect(within(region).getByText('或')).toBeTruthy();
    const condition = screen.getByRole('button', { name: '编辑筛选：需求名称为空' });
    await user.click(condition);
    expect(edit).toHaveBeenCalledWith([1, 1], screen.getByRole('button', { name: '展开全部（3条条件）' }));
    view.rerender(<AppliedFilterSummary fields={fields} value={undefined} onEdit={edit} />);
    expect(screen.queryByRole('group', { name: '已应用筛选条件' })).toBeNull();
});

it('locates a nested condition and a group, and returns keyboard focus to their summary triggers', async () => {
    const user = userEvent.setup();
    const value: FilterGroup = { type: 'group', logic: 'and', children: [
        { type: 'condition', field: 'title', op: 'contains', value: 'first' },
        { type: 'group', logic: 'or', children: [
            { type: 'condition', field: 'title', op: 'contains', value: 'nested' },
            { type: 'condition', field: 'title', op: 'empty' },
        ] },
    ] };
    function LocatedEditor() {
        const [open, setOpen] = useState(false);
        const [target, setTarget] = useState<{ path: number[]; trigger: HTMLButtonElement }>();
        return <ThemeProvider>
            <AppliedFilterSummary fields={fields} value={value} onEdit={(path, trigger) => { setTarget({ path, trigger }); setOpen(true); }} />
            <AdvancedFilterPopover fields={fields} open={open} onOpenChange={setOpen} appliedValue={value} value={value}
                editTarget={target} onChange={() => {}} onClear={() => {}} onCancel={() => setOpen(false)} onApply={() => {}} />
        </ThemeProvider>;
    }
    render(<LocatedEditor />);
    await user.click(screen.getByRole('button', { name: '展开全部（3条条件）' }));
    const trigger = screen.getByRole('button', { name: '编辑筛选：需求名称包含：nested' });
    trigger.focus();
    await user.keyboard('{Enter}');
    await waitFor(() => expect(document.activeElement).toBe(within(screen.getByRole('dialog')).getByDisplayValue('nested')));
    await user.keyboard('{Escape}');
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '展开全部（3条条件）' })));
    const group = screen.getByRole('button', { name: '编辑条件组：任一满足 · 2条条件' });
    await user.click(group);
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '条件逻辑：或，点击切换' })));
    await user.keyboard('{Escape}');
    await waitFor(() => expect(document.activeElement).toBe(group));
});


it('closes the summary popover with Escape and returns focus without invoking edit', async () => {
    const user = userEvent.setup();
    const edit = vi.fn();
    render(<AppliedFilterSummary fields={fields} value={{ type: 'group', logic: 'and', children: [initial] }} onEdit={edit} />);
    const trigger = screen.getByRole('button', { name: '展开全部（1条条件）' });
    trigger.focus();
    await user.keyboard('{Enter}');
    expect(screen.getByRole('dialog', { name: '已应用筛选详情' })).toBeTruthy();
    await user.keyboard('{Escape}');
    await waitFor(() => expect(document.activeElement).toBe(trigger));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(edit).not.toHaveBeenCalled();
});


it('hides expand-all when all conditions are visible, and clears by mouse or keyboard without editing', async () => {
    const user = userEvent.setup();
    const edit = vi.fn();
    const clear = vi.fn();
    const { rerender } = render(<AppliedFilterSummary fields={fields} value={initial} onEdit={edit} onClear={clear} />);
    expect(screen.queryByRole('button', { name: /展开全部/ })).toBeNull();
    await user.click(screen.getByRole('button', { name: '清空筛选条件' }));
    expect(clear).toHaveBeenCalledTimes(1);
    await user.keyboard('{Enter}');
    await user.keyboard(' ');
    expect(clear).toHaveBeenCalledTimes(3);
    expect(edit).not.toHaveBeenCalled();
    const four: FilterGroup = { ...initial, children: Array.from({ length: 4 }, () => initial.children[0]) };
    rerender(<AppliedFilterSummary fields={fields} value={four} onEdit={edit} onClear={clear} />);
    expect(screen.queryByRole('button', { name: /展开全部/ })).toBeNull();
    rerender(<AppliedFilterSummary fields={fields} value={{ ...four, children: [...four.children, initial.children[0]] }} onEdit={edit} onClear={clear} />);
    expect(screen.getByRole('button', { name: '展开全部（5条条件）' })).toBeTruthy();
    rerender(<AppliedFilterSummary fields={fields} value={undefined} onEdit={edit} onClear={clear} />);
    expect(screen.queryByRole('button', { name: '清空筛选条件' })).toBeNull();
});

it('summary resolves canonical enum labels without rewriting conditions and can omit clearing', async () => {
    const summaryFields: EntityFieldDef[] = [{ key: 'status', label: '状态', type: 'enum', operators: ['eq'], optionsLoadable: true }];
    const filter: FilterGroup = { type: 'group', logic: 'and', children: [{ type: 'condition', field: 'status', op: 'eq', value: 'normal', dicts: { normal: 'normal' } }] };
    const load = vi.fn(async () => [{ value: 'normal', label: '进展正常' }]);
    const { rerender } = render(<AppliedFilterSummary value={filter} fields={summaryFields} loadFieldOptions={load} onEdit={vi.fn()} />);
    await screen.findByRole('button', { name: /编辑筛选：状态.*进展正常/ });
    expect(filter.children[0]).toMatchObject({ value: 'normal', dicts: { normal: 'normal' } });
    expect(screen.queryByRole('button', { name: '清空筛选条件' })).toBeNull();
    const clear = vi.fn();
    rerender(<AppliedFilterSummary value={filter} fields={summaryFields} loadFieldOptions={load} onEdit={vi.fn()} onClear={clear} />);
    fireEvent.click(screen.getByRole('button', { name: '清空筛选条件' }));
    expect(clear).toHaveBeenCalledTimes(1);
});


it('offers yes/no for the newly filterable boolean and applies false without treating it as empty', async () => {
    const user = userEvent.setup();
    render(<Harness initialValue={initial} />);
    await user.click(screen.getByRole('button', { name: '筛选 (1)' }));
    await user.click(screen.getByRole('textbox', { name: '筛选字段' }));
    await user.type(screen.getAllByPlaceholderText('搜索字段')[0], '需要翻译');
    await user.click(screen.getByRole('option', { name: '需要翻译' }));
    await user.click(within(screen.getByRole('group', { name: '需要翻译目标值' })).getByRole('textbox'));
    await user.click(await screen.findByRole('option', { name: '否' }));
    await user.click(screen.getByRole('button', { name: '应用' }));
    expect(applied).toHaveBeenCalledWith({ type: 'group', logic: 'and', children: [{ type: 'condition', field: 'requires_translation', op: 'eq', value: 'false', dicts: { false: '否' } }] });
});

it('excludes group-only fields when switching an existing filter', async () => {
    const user = userEvent.setup();
    render(<Harness initialValue={initial} />);
    await user.click(screen.getByRole('button', { name: '筛选 (1)' }));
    await user.click(screen.getByRole('textbox', { name: '筛选字段' }));
    await user.type(screen.getAllByPlaceholderText('搜索字段')[0], '仅分组');
    expect(screen.queryByRole('option', { name: '仅分组字段' })).toBeNull();
});

it('keeps unavailable business IDs last in summary and cascader tags without changing saved values', async () => {
    const missing = '580bcb7e-d178-4c9a-b533-864305e16ece';
    const businessFields: EntityFieldDef[] = [{ key: 'lead_business', label: '主导业务线', type: 'enum', operators: ['in'], options: [
        { value: 'space', label: '空间', nonSelectable: true, children: [{ value: 'live', label: 'GateCodrive' }] },
    ] }];
    const original: FilterGroup = { type: 'group', logic: 'and', children: [{ type: 'condition', field: 'lead_business', op: 'in', value: [missing, 'live', 'saved'], dicts: { saved: '历史名称' } }] };
    const changed = vi.fn();
    const { AdvancedFilterBuilder } = await import('./AdvancedFilterBuilder');
    const { container } = render(<ThemeProvider><AppliedFilterSummary fields={businessFields} value={original} onEdit={vi.fn()} />
        <AdvancedFilterBuilder fields={businessFields} value={original} onChange={changed} /></ThemeProvider>);
    const tagNames = Array.from(container.querySelectorAll('.filter-selected-tag')).map(tag => tag.textContent);
    expect(tagNames).toEqual(['GateCodrive', '历史名称', '名称不可用 · 580bcb7e']);
    expect(container.querySelector('.applied-filter-values')?.textContent).toBe('GateCodrive历史名称');
    fireEvent.click(screen.getByRole('button', { name: '展开主导业务线的多选值' }));
    expect(container.querySelector('.applied-filter-values')?.textContent).toBe('GateCodrive历史名称名称不可用 · 580bcb7e');
    expect(changed).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '移除GateCodrive' }));
    const result = changed.mock.lastCall![0];
    expect(result.children[0].value).toEqual([missing, 'saved']);
    expect(JSON.stringify(result)).not.toContain('名称不可用');
    expect(original.children[0]).toMatchObject({ value: [missing, 'live', 'saved'] });
});

it('shows the same unavailable label for single business selection and summary', async () => {
    const missing = '580bcb7e-d178-4c9a-b533-864305e16ece';
    const businessFields: EntityFieldDef[] = [{ key: 'primary_business', label: '业务线', type: 'enum', operators: ['eq'], options: [
        { value: 'space', label: '空间', nonSelectable: true, children: [{ value: 'live', label: 'GateCodrive' }] },
    ] }];
    const filter: FilterGroup = { type: 'group', logic: 'and', children: [{ type: 'condition', field: 'primary_business', op: 'eq', value: missing }] };
    const changed = vi.fn();
    const { AdvancedFilterBuilder } = await import('./AdvancedFilterBuilder');
    const { container } = render(<ThemeProvider><AppliedFilterSummary fields={businessFields} value={filter} onEdit={vi.fn()} />
        <AdvancedFilterBuilder fields={businessFields} value={filter} onChange={changed} /></ThemeProvider>);
    expect(container.querySelector('.applied-filter-values')?.textContent).toBe('名称不可用 · 580bcb7e');
    expect(container.querySelector('.filter-value')?.textContent).toContain('名称不可用 · 580bcb7e');
    expect(changed).not.toHaveBeenCalled();
});
