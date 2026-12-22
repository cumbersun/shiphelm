import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import type { ReactNode } from 'react';
import { beforeEach, expect, it, vi } from 'vitest';
import { ThemeProvider } from '@gate/gate-ui';
import { buildProjectMemberPickerOptions, collaborationRoleMenuContentStyle, CollaborationBusinessConfirmButton, CollaborationRoleLabel, OverflowMemberPills, PeoplePicker } from './ProjectMembersPanel';
import { PopupMenu as RealPopupMenu } from '@/ui/PopupMenu';

vi.mock('@gate/gate-ui', async (importOriginal) => {
    const actual = await importOriginal<typeof import('@gate/gate-ui')>();
    return {
        ...actual,
        Avatar: ({ name, size }: { name: string; size: number }) => <span aria-label={name} data-size={size}>{name.slice(0, 1)}</span>,
        Checkbox: () => null,
        showNotification: vi.fn(),
    };
});

vi.mock('@/ui', () => ({
    PopupMenu: Object.assign(({ children }: { children: ReactNode }) => children, {
        Trigger: ({ children }: { children: ReactNode }) => children,
        Content: () => null,
    }),
    SectionCollapseChevron: () => null,
    PROJECT_MEMBER_PICKER_CLASS_NAMES: {},
    PROJECT_MEMBER_PICKER_POPOVER_WIDTH: 300,
    SidebarUserMultiSelect: ({ data, filter, emptyLabel, targetComponent, value, onChange, onDropdownOpen, onDropdownClose }: {
        data: Array<{ value: string; label: string }>;
        value: string[];
        onChange: (value: string[]) => void;
        onDropdownOpen: () => void;
        onDropdownClose: () => void;
        filter?: (keyword: string, option: { value: string; label: string }) => boolean;
        emptyLabel?: string;
        targetComponent?: (props: { onClick: () => void; dropdownOpened: boolean }) => ReactNode;
    }) => {
        const visible = data.filter((option) => filter?.('', option) ?? true);
        return (
            <>
                {targetComponent?.({ onClick: () => undefined, dropdownOpened: false })}
                <button type="button" onClick={onDropdownOpen}>模拟打开</button>
                <button type="button" onClick={onDropdownClose}>模拟收起</button>
                {data.map((option) => <button type="button" key={option.value} aria-label={`切换 ${option.value}`} onClick={() => onChange(value.includes(option.value) ? value.filter((id) => id !== option.value) : [...value, option.value])} />)}
                <div role="listbox">
                    {visible.length > 0
                        ? visible.map((option) => <span key={option.value}>{option.label}</span>)
                        : <span>{emptyLabel}</span>}
                </div>
            </>
        );
    },
    SidebarUserOptionCheck: () => null,
    SidebarUserOptionRow: () => null,
    SidebarUserSelect: () => null,
}));

beforeEach(() => {
    vi.stubGlobal('matchMedia', vi.fn().mockImplementation(() => ({
        matches: false,
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
    })));
    class ImmediateResizeObserver {
        constructor(private readonly callback: ResizeObserverCallback) {}
        observe() { this.callback([], this as unknown as ResizeObserver); }
        unobserve() {}
        disconnect() {}
    }
    vi.stubGlobal('ResizeObserver', ImmediateResizeObserver);
});

it('marks only suggested people with the workbench AI icon', () => {
    const optionById = new Map([
        ['suggested', { value: 'suggested', label: '推荐成员', aiSuggested: true }],
        ['manual', { value: 'manual', label: '手动添加成员' }],
    ]);
    const width = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(300);
    try {
        render(<ThemeProvider><OverflowMemberPills selectedIds={['suggested', 'manual']} optionById={optionById} readOnly /></ThemeProvider>);
        const marker = screen.getByRole('img', { name: 'AI 建议' });
        expect(marker.parentElement?.textContent).toContain('推荐成员');
        expect(marker.querySelector('svg defs')).toBeTruthy();
    } finally {
        width.mockRestore();
    }
});

it('saves selected collaboration members once on close and skips unchanged sets', () => {
    const onChange = vi.fn();
    render(<ThemeProvider><PeoplePicker ariaLabel="协作成员" selectedIds={['a']} options={[{ value: 'a', label: 'A' }, { value: 'b', label: 'B' }, { value: 'c', label: 'C' }]} loading={false} onSearch={vi.fn()} onChange={onChange} commitOnClose /></ThemeProvider>);
    fireEvent.click(screen.getByRole('button', { name: '模拟打开' }));
    fireEvent.click(screen.getByRole('button', { name: '切换 b' }));
    fireEvent.click(screen.getByRole('button', { name: '切换 c' }));
    expect(onChange).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '模拟收起' }));
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenLastCalledWith(['a', 'b', 'c']);
});

it('keeps PMO single-select while saving the replacement on close', () => {
    const onChange = vi.fn();
    render(<ThemeProvider><PeoplePicker ariaLabel="选择PMO人员" selectedIds={['a']} options={[{ value: 'a', label: 'A' }, { value: 'b', label: 'B' }]} loading={false} onSearch={vi.fn()} onChange={onChange} commitOnClose standardPresentation singleSelection /></ThemeProvider>);
    fireEvent.click(screen.getByRole('button', { name: '模拟打开' }));
    fireEvent.click(screen.getByRole('button', { name: '切换 b' }));
    expect(onChange).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '模拟收起' }));
    expect(onChange).toHaveBeenCalledExactlyOnceWith(['b']);
});

it('does not save when changes are undone or only reordered', () => {
    const onChange = vi.fn();
    render(<ThemeProvider><PeoplePicker ariaLabel="协作成员" selectedIds={['a', 'b']} options={[{ value: 'a', label: 'A' }, { value: 'b', label: 'B' }]} loading={false} onSearch={vi.fn()} onChange={onChange} commitOnClose /></ThemeProvider>);
    fireEvent.click(screen.getByRole('button', { name: '模拟打开' }));
    fireEvent.click(screen.getByRole('button', { name: '切换 a' }));
    fireEvent.click(screen.getByRole('button', { name: '切换 a' }));
    fireEvent.click(screen.getByRole('button', { name: '模拟收起' }));
    expect(onChange).not.toHaveBeenCalled();
});

it('constrains the role menu and keeps the last option selectable', async () => {
    const chooseLast = vi.fn();
    render(<RealPopupMenu><RealPopupMenu.Trigger><button type="button">加角色</button></RealPopupMenu.Trigger><RealPopupMenu.Content styles={{ content: collaborationRoleMenuContentStyle }} menu={Array.from({ length: 20 }, (_, index) => ({ key: index, label: `角色${index}`, onClick: index === 19 ? chooseLast : undefined }))} /></RealPopupMenu>);
    fireEvent.click(screen.getByRole('button', { name: '加角色' }));
    const last = await screen.findByRole('button', { name: '角色19' });
    const popover = last.closest('[data-radix-popper-content-wrapper]')?.firstElementChild as HTMLElement;
    expect(popover.style.overflowY).toBe('auto');
    expect(popover.style.maxHeight).toContain('320px');
    fireEvent.click(last);
    expect(chooseLast).toHaveBeenCalledOnce();
});

it('keeps the business confirmation loading and disabled until the entire save settles', async () => {
    let finish!: () => void;
    const onConfirm = vi.fn(() => new Promise<void>((resolve) => { finish = resolve; }));
    render(<ThemeProvider><CollaborationBusinessConfirmButton onConfirm={onConfirm} /></ThemeProvider>);
    const button = screen.getByRole('button', { name: '确认' }) as HTMLButtonElement;
    fireEvent.click(button);
    expect(button.disabled).toBe(true);
    fireEvent.click(button);
    expect(onConfirm).toHaveBeenCalledTimes(1);
    finish();
    await waitFor(() => expect(button.disabled).toBe(false));
});

it('allows retry after the business save fails', async () => {
    const onConfirm = vi.fn().mockRejectedValue(new Error('save failed'));
    render(<ThemeProvider><CollaborationBusinessConfirmButton onConfirm={onConfirm} /></ThemeProvider>);
    const button = screen.getByRole('button', { name: '确认' }) as HTMLButtonElement;
    fireEvent.click(button);
    await waitFor(() => expect(button.disabled).toBe(false));
    fireEvent.click(button);
    await waitFor(() => expect(onConfirm).toHaveBeenCalledTimes(2));
});

it('places the role removal button inside its label and supports read-only roles', () => {
    const onRemove = vi.fn();
    const { rerender } = render(<ThemeProvider><CollaborationRoleLabel label="PD" onRemove={onRemove} /></ThemeProvider>);
    const button = screen.getByRole('button', { name: '删除角色 PD' });
    expect(button.parentElement?.textContent).toContain('PD');
    expect(button.querySelector('svg')?.getAttribute('width')).toBe('10');
    expect(button.className).not.toContain('opacity-0');
    fireEvent.click(button);
    expect(onRemove).toHaveBeenCalledOnce();
    rerender(<ThemeProvider><CollaborationRoleLabel label="PD" /></ThemeProvider>);
    expect(screen.queryByRole('button', { name: '删除角色 PD' })).toBeNull();
});

it('requires confirmation only when deleting the collaboration PMO role', async () => {
    const onRemove = vi.fn();
    render(<ThemeProvider><CollaborationRoleLabel label="PMO" onRemove={onRemove} /></ThemeProvider>);
    fireEvent.click(screen.getByRole('button', { name: '删除角色 PMO' }));
    expect(onRemove).not.toHaveBeenCalled();
    expect(await screen.findByText(/手动删除 PMO 后/)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: '取消' }));
    expect(onRemove).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '删除角色 PMO' }));
    fireEvent.click(await screen.findByRole('button', { name: '删除' }));
    expect(onRemove).toHaveBeenCalledTimes(1);
});

it('shows the person placeholder inside the picker', () => {
    render(<PeoplePicker ariaLabel="选择 PD" selectedIds={[]} options={[]} loading={false} onSearch={vi.fn()} onChange={vi.fn()} placeholder="请选择人员" targetPrefix={<span>PD</span>} />);
    const picker = screen.getByRole('button', { name: '选择 PD' });
    expect(within(picker).getByText('请选择人员')).toBeTruthy();
    expect(within(picker).getByText('PD')).toBeTruthy();
});

it('puts selected users first and constructs selected options missing from the first page', () => {
    const result = buildProjectMemberPickerOptions({
        selectedIds: ['off-page', 'page-selected'],
        options: [
            { value: 'page-selected', label: 'Page selected' },
            { value: 'page-other', label: 'Page other' },
        ],
    });

    expect(result.dataOptions).toEqual([
        { value: 'off-page', label: 'off-page' },
        { value: 'page-selected', label: 'Page selected' },
        { value: 'page-other', label: 'Page other' },
    ]);
    expect(result.visibleOptionIds).toEqual(['off-page', 'page-selected', 'page-other']);
});

it('shows only search results, including matching selected users, and exposes an empty result state', () => {
    const options = [
        { value: 'selected', label: 'Selected user' },
        { value: 'page-other', label: 'Page other' },
    ];
    const searched = buildProjectMemberPickerOptions({
        selectedIds: ['selected'],
        options,
        searchOptions: [
            { value: 'selected', label: 'Selected user' },
            { value: 'match', label: 'Matched user' },
        ],
    });
    const empty = buildProjectMemberPickerOptions({
        selectedIds: ['selected'],
        options,
        searchOptions: [],
    });

    expect(searched.dataOptions).toEqual([
        { value: 'selected', label: 'Selected user' },
        { value: 'match', label: 'Matched user' },
    ]);
    expect(searched.visibleOptionIds).toEqual(['selected', 'match']);
    expect(empty.visibleOptionIds).toEqual([]);
});

it('renders matching selected users and renders the empty state when there are no search results', () => {
    const commonProps = {
        ariaLabel: '选择 PMO 对接人',
        selectedIds: ['selected'],
        options: [{ value: 'selected', label: 'Selected user' }],
        loading: false,
        onSearch: vi.fn(),
        onChange: vi.fn(),
    };
    const { rerender } = render(
        <PeoplePicker
            {...commonProps}
            searchOptions={[
                { value: 'selected', label: 'Selected user' },
                { value: 'match', label: 'Matched user' },
            ]}
        />,
    );

    expect(within(screen.getByRole('listbox')).getByText('Selected user')).toBeTruthy();
    expect(within(screen.getByRole('listbox')).getByText('Matched user')).toBeTruthy();

    rerender(
        <PeoplePicker
            {...commonProps}
            searchOptions={[]}
        />,
    );
    expect(within(screen.getByRole('listbox')).getByText('暂无匹配人员')).toBeTruthy();
});

it('keeps the first long member visible and folds the rest without shrinking its controls', () => {
    const width = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(160);
    const measured = vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockReturnValue(200);
    try {
        render(<ThemeProvider><OverflowMemberPills selectedIds={['u1', 'u2']} optionById={new Map([['u1', { value: 'u1', label: 'A very long member name' }], ['u2', { value: 'u2', label: 'Second user' }]])} onChange={vi.fn()} allowNameTruncate /></ThemeProvider>);
        const remove = screen.getByRole('button', { name: '移除 A very long member name' });
        expect(remove.className).toContain('shrink-0');
        expect(remove.parentElement?.className).toContain('min-w-0 shrink');
        expect(within(remove.parentElement as HTMLElement).getByText('A very long member name').className).toContain('truncate');
        expect(screen.getByLabelText('查看其余 1 位成员').className).toContain('shrink-0');
    } finally {
        width.mockRestore();
        measured.mockRestore();
    }
});

it('shows only the first collaboration member even when there is extra space', () => {
    const width = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(1000);
    const measured = vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockReturnValue(50);
    try {
        render(<ThemeProvider><OverflowMemberPills selectedIds={['u1', 'u2', 'u3']} optionById={new Map([['u1', { value: 'u1', label: 'First' }], ['u2', { value: 'u2', label: 'Second' }], ['u3', { value: 'u3', label: 'Third' }]])} onChange={vi.fn()} allowNameTruncate /></ThemeProvider>);
        expect(screen.getByRole('button', { name: '移除 First' })).toBeTruthy();
        expect(screen.queryByRole('button', { name: '移除 Second' })).toBeNull();
        expect(screen.getByLabelText('查看其余 2 位成员')).toBeTruthy();
    } finally {
        width.mockRestore();
        measured.mockRestore();
    }
});

it('shows every folded project participant in a hover card from the N+ pill', async () => {
    render(
        <ThemeProvider>
            <OverflowMemberPills
                selectedIds={['u1', 'u2', 'u3']}
                optionById={new Map([
                    ['u1', { value: 'u1', label: 'Alice' }],
                    ['u2', { value: 'u2', label: 'Bob' }],
                    ['u3', { value: 'u3', label: 'Carol' }],
                ])}
                readOnly
            />
        </ThemeProvider>,
    );

    const overflowPill = await screen.findByLabelText('查看其余 3 位成员');
    expect(screen.queryByRole('dialog')).toBeNull();

    fireEvent.mouseEnter(overflowPill);

    const card = await screen.findByRole('tooltip');
    expect(card.textContent).toContain('Alice');
    expect(card.textContent).toContain('Bob');
    expect(card.textContent).toContain('Carol');
    expect(card.style.zIndex).toBe('1600');
    expect(screen.getByLabelText('Alice').getAttribute('data-size')).toBe('18');
    expect(within(card).getByText('Alice').className).toContain('text-[12px]');
});

it('does not show the folded-member hover card while the picker dropdown is open', async () => {
    render(
        <ThemeProvider>
            <OverflowMemberPills
                selectedIds={['u1', 'u2', 'u3']}
                optionById={new Map([
                    ['u1', { value: 'u1', label: 'Alice' }],
                    ['u2', { value: 'u2', label: 'Bob' }],
                    ['u3', { value: 'u3', label: 'Carol' }],
                ])}
                hoverCardDisabled
            />
        </ThemeProvider>,
    );

    fireEvent.mouseEnter(await screen.findByLabelText('查看其余 3 位成员'));
    await new Promise((resolve) => window.setTimeout(resolve, 150));

    expect(screen.queryByRole('tooltip')).toBeNull();
});
