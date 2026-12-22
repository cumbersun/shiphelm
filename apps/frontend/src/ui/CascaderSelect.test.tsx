import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { CascaderSelect, type CascaderOption } from './CascaderSelect';
import { MultiCascaderSelect } from './MultiCascaderSelect';

const OPTIONS: CascaderOption[] = [
    {
        value: 'engineering',
        label: '研发',
        children: [
            {
                value: 'frontend',
                label: '前端',
                children: [
                    { value: 'react', label: 'React' },
                ],
            },
        ],
    },
    {
        value: 'design',
        label: '设计',
        children: [
            { value: 'ux', label: '体验' },
        ],
    },
];

describe('CascaderSelect', () => {
    it('supports a custom native trigger with keyboard access and disabled state', async () => {
        const { default: userEvent } = await import('@testing-library/user-event');
        const user = userEvent.setup();
        const target = ({ opened, disabled, onClick }: { opened: boolean; disabled: boolean; onClick: () => void }) => (
            <button type="button" disabled={disabled} aria-expanded={opened} onClick={onClick}>自定义数据源</button>
        );
        const view = render(<CascaderSelect options={OPTIONS} targetComponent={target} data-testid="custom" />);
        await user.tab();
        await user.keyboard('{Enter}');
        expect(screen.getByTestId('custom-panel')).toBeTruthy();
        expect(screen.getByRole('button', { name: '自定义数据源' }).getAttribute('aria-expanded')).toBe('true');
        await user.keyboard('{Escape}');
        expect(screen.queryByTestId('custom-panel')).toBeNull();
        view.rerender(<CascaderSelect options={OPTIONS} targetComponent={target} disabled data-testid="custom" />);
        expect((screen.getByRole('button', { name: '自定义数据源' }) as HTMLButtonElement).disabled).toBe(true);
        await user.click(screen.getByRole('button', { name: '自定义数据源' }));
        expect(screen.queryByTestId('custom-panel')).toBeNull();
    });

    it('opens columns and commits a leaf path', () => {
        const changes: Array<string[]> = [];

        render(<CascaderSelect options={OPTIONS} onChange={(value) => changes.push(value)} data-testid="cascader" />);

        fireEvent.click(screen.getByTestId('cascader-trigger'));
        expect(screen.getByTestId('cascader-panel')).toBeTruthy();
        expect(screen.getByTestId('cascader-column-0')).toBeTruthy();
        expect(screen.getByTestId('cascader-arrow').classList.contains('rotate-180')).toBe(true);

        fireEvent.click(screen.getByTestId('cascader-option-engineering'));
        expect(screen.getByTestId('cascader-column-1')).toBeTruthy();
        expect(screen.getByTestId('cascader-option-engineering').style.height).toBe('40px');
        expect(screen.getByTestId('cascader-option-engineering').style.minHeight).toBe('40px');

        fireEvent.click(screen.getByTestId('cascader-option-engineering-frontend'));
        expect(screen.getByTestId('cascader-column-2')).toBeTruthy();

        fireEvent.click(screen.getByTestId('cascader-option-engineering-frontend-react'));
        expect(changes).toEqual([['engineering', 'frontend', 'react']]);
        expect(screen.queryByTestId('cascader-panel')).toBeNull();
    });

    it('keeps the Gate UI arrow visible and rotates it with the popup state', () => {
        render(<CascaderSelect options={OPTIONS} data-testid="arrow-cascader" />);

        const arrow = screen.getByTestId('arrow-cascader-arrow');
        expect(arrow.classList.contains('rotate-180')).toBe(false);

        fireEvent.click(screen.getByTestId('arrow-cascader-trigger'));
        expect(arrow.classList.contains('rotate-180')).toBe(true);

        fireEvent.click(screen.getByTestId('arrow-cascader-trigger'));
        expect(arrow.classList.contains('rotate-180')).toBe(false);
    });

    it('触发器输入框只读、不显示文字光标（点开业务线下拉后光标不该还留在输入框里）', () => {
        render(<CascaderSelect options={OPTIONS} onChange={() => undefined} data-testid="caret" />);

        // Gate Select 在 ui 测试里 mock 成原生 <select>，classNames.input 以 data-input-class 暴露
        const input = screen.getByTestId('caret-trigger').querySelector('select');
        expect(input).toBeTruthy();
        expect(input!.hasAttribute('readonly')).toBe(true);
        expect(input!.getAttribute('data-input-class')).toContain('!caret-transparent');

        fireEvent.click(screen.getByTestId('caret-trigger'));
        expect(screen.getByTestId('caret-panel')).toBeTruthy();
        expect(input!.getAttribute('data-input-class')).toContain('!caret-transparent');
    });

    it('uses the Gate UI clear icon and clears without opening the cascader', () => {
        const changes: Array<string[]> = [];

        render(
            <CascaderSelect
                options={OPTIONS}
                value={['engineering', 'frontend', 'react']}
                onChange={(value) => changes.push(value)}
                selectProps={{ clearable: true }}
                data-testid="clearable-cascader"
            />,
        );

        fireEvent.click(screen.getByTestId('clearable-cascader-clear'));

        expect(changes).toEqual([[]]);
        expect(screen.queryByTestId('clearable-cascader-panel')).toBeNull();
    });

    it('loads unlimited child levels on demand', async () => {
        const loadChildren = vi.fn(async (option: CascaderOption) => {
            if (option.value === 'root') return [{ value: 'child', label: 'Child' }];
            if (option.value === 'child') return [{ value: 'leaf', label: 'Leaf' }];
            return [];
        });
        const changes: Array<string[]> = [];

        render(
            <CascaderSelect
                options={[{ value: 'root', label: 'Root' }]}
                loadChildren={loadChildren}
                onChange={(value) => changes.push(value)}
                data-testid="async-cascader"
            />,
        );

        fireEvent.click(screen.getByTestId('async-cascader-trigger'));
        fireEvent.click(screen.getByTestId('async-cascader-option-root'));
        await screen.findByTestId('async-cascader-option-root-child');

        fireEvent.click(screen.getByTestId('async-cascader-option-root-child'));
        await screen.findByTestId('async-cascader-option-root-child-leaf');

        fireEvent.click(screen.getByTestId('async-cascader-option-root-child-leaf'));

        await waitFor(() => {
            expect(changes).toEqual([['root', 'child', 'leaf']]);
        });
        expect(loadChildren).toHaveBeenCalledTimes(3);
    });

    it('supports changeOnSelect without closing on expandable options', () => {
        const changes: Array<string[]> = [];

        render(<CascaderSelect options={OPTIONS} changeOnSelect onChange={(value) => changes.push(value)} data-testid="partial" />);

        fireEvent.click(screen.getByTestId('partial-trigger'));
        fireEvent.click(screen.getByTestId('partial-option-engineering'));

        expect(changes).toEqual([['engineering']]);
        expect(screen.getByTestId('partial-panel')).toBeTruthy();
    });
    it('expands nonselectable options without committing their value', () => {
        const changes: Array<string[]> = [];

        render(
            <CascaderSelect
                options={[{
                    value: 'space',
                    label: '空间',
                    nonSelectable: true,
                    children: [{ value: 'business', label: '业务线' }],
                }]}
                onChange={(value) => changes.push(value)}
                data-testid="nonselectable"
            />,
        );

        fireEvent.click(screen.getByTestId('nonselectable-trigger'));
        fireEvent.click(screen.getByTestId('nonselectable-option-space'));
        expect(screen.getByTestId('nonselectable-column-1')).toBeTruthy();
        expect(changes).toEqual([]);

        fireEvent.click(screen.getByTestId('nonselectable-option-space-business'));
        expect(changes).toEqual([['space', 'business']]);
    });

    it('does not render the terminal label underneath the selected path', () => {
        render(
            <CascaderSelect
                options={OPTIONS}
                value={['engineering', 'frontend', 'react']}
                data-testid="selected-path"
            />,
        );

        const backingSelect = screen.getByRole('combobox') as HTMLSelectElement;
        expect(backingSelect.value).toBe('react');
        expect(backingSelect.getAttribute('aria-label')).toBe('');
        expect(backingSelect.selectedOptions[0]?.textContent).toBe('');

        const displayedPath = screen.getByTestId('selected-path-value');
        expect(displayedPath.textContent).toBe('研发/前端/React');
        expect(displayedPath.className.split(' ')).toEqual(expect.arrayContaining(['pl-2', 'pr-8']));
    });

    it('closes when clicking outside the cascader or pressing Escape', async () => {
        render(<CascaderSelect options={OPTIONS} data-testid="dismissable" />);

        fireEvent.click(screen.getByTestId('dismissable-trigger'));
        expect(screen.getByTestId('dismissable-panel')).toBeTruthy();

        fireEvent.pointerDown(document.body);
        await waitFor(() => {
            expect(screen.queryByTestId('dismissable-panel')).toBeNull();
        });

        fireEvent.click(screen.getByTestId('dismissable-trigger'));
        expect(screen.getByTestId('dismissable-panel')).toBeTruthy();

        fireEvent.keyDown(document, { key: 'Escape' });
        await waitFor(() => {
            expect(screen.queryByTestId('dismissable-panel')).toBeNull();
        });
    });

    it('toggles closed when clicking the trigger again', async () => {
        render(<CascaderSelect options={OPTIONS} data-testid="toggle" />);

        fireEvent.click(screen.getByTestId('toggle-trigger'));
        expect(screen.getByTestId('toggle-panel')).toBeTruthy();

        fireEvent.click(screen.getByTestId('toggle-trigger'));
        await waitFor(() => {
            expect(screen.queryByTestId('toggle-panel')).toBeNull();
        });
    });

    it('matches the trigger width while capping the multi-column panel width', () => {
        render(<CascaderSelect options={OPTIONS} maxWidth={280} data-testid="bounded" />);

        const trigger = screen.getByTestId('bounded-trigger');
        vi.spyOn(trigger, 'getBoundingClientRect').mockReturnValue({
            width: 160,
        } as DOMRect);

        fireEvent.click(trigger);
        const panel = screen.getByTestId('bounded-panel');
        expect(panel.style.minWidth).toBe('160px');
        expect(panel.style.maxWidth).toBe('280px');
    });

    it('can size the panel by its visible columns while retaining the viewport cap', () => {
        render(
            <CascaderSelect
                options={OPTIONS}
                maxWidth="calc(100vw - 32px)"
                matchTriggerWidth={false}
                data-testid="content-sized"
            />,
        );

        const trigger = screen.getByTestId('content-sized-trigger');
        vi.spyOn(trigger, 'getBoundingClientRect').mockReturnValue({ width: 640 } as DOMRect);

        fireEvent.click(trigger);
        const panel = screen.getByTestId('content-sized-panel');
        expect(panel.style.minWidth).toBe('');
        expect(panel.style.maxWidth).toBe('calc(100vw - 32px)');

        fireEvent.click(screen.getByTestId('content-sized-option-engineering'));
        fireEvent.click(screen.getByTestId('content-sized-option-engineering-frontend'));
        expect(screen.getByTestId('content-sized-column-0').style.width).toBe('182px');
        expect(screen.getByTestId('content-sized-column-1').style.width).toBe('128px');
        expect(screen.getByTestId('content-sized-column-2').style.width).toBe('128px');
    });

    it('stretches a single option column across the whole panel', () => {
        render(<CascaderSelect options={OPTIONS} maxWidth={360} data-testid="single-column" />);

        fireEvent.click(screen.getByTestId('single-column-trigger'));
        const column = screen.getByTestId('single-column-column-0');
        expect(column.className).toContain('flex-1');
        expect(column.className).not.toContain('shrink-0');
        expect(column.style.width).toBe('');
        expect(column.style.minWidth).toBe('182px');
    });

    it('keeps fixed column widths once a nested column opens', () => {
        render(<CascaderSelect options={OPTIONS} maxWidth={360} data-testid="nested-column" />);

        fireEvent.click(screen.getByTestId('nested-column-trigger'));
        fireEvent.click(screen.getByTestId('nested-column-option-engineering'));

        const firstColumn = screen.getByTestId('nested-column-column-0');
        expect(firstColumn.className).toContain('shrink-0');
        expect(firstColumn.style.width).toBe('182px');
    });

    it('filters hierarchical options locally while preserving matching ancestor paths', () => {
        render(
            <CascaderSelect
                options={OPTIONS}
                searchable
                searchPlaceholder="搜索业务线"
                data-testid="searchable-cascader"
            />,
        );

        fireEvent.click(screen.getByTestId('searchable-cascader-trigger'));
        fireEvent.change(screen.getByTestId('searchable-cascader-search'), { target: { value: 'React' } });

        expect(screen.getByTestId('searchable-cascader-option-engineering')).toBeTruthy();
        expect(screen.queryByTestId('searchable-cascader-option-design')).toBeNull();

        fireEvent.click(screen.getByTestId('searchable-cascader-option-engineering'));
        expect(screen.getByTestId('searchable-cascader-option-engineering-frontend')).toBeTruthy();
    });
});

describe('MultiCascaderSelect visual contract', () => {
    it('uses the CascaderSelect trigger and panel classes while toggling multiple leaves', () => {
        const changes: Array<string[]> = [];

        render(<MultiCascaderSelect options={OPTIONS} onChange={(value) => changes.push(value)} data-testid="multi" />);

        fireEvent.click(screen.getByTestId('multi-trigger'));
        expect(screen.getByTestId('multi-panel').className).toContain('rounded-lg');
        expect(screen.getByTestId('multi-column-0').className).toContain('flex-1');

        fireEvent.click(screen.getByTestId('multi-option-engineering'));
        fireEvent.click(screen.getByTestId('multi-option-engineering-frontend'));
        fireEvent.click(screen.getByTestId('multi-option-engineering-frontend-react'));
        expect(screen.getByTestId('multi-option-engineering-frontend-react').className).toContain('font-medium');
        fireEvent.click(screen.getByTestId('multi-option-design'));
        fireEvent.click(screen.getByTestId('multi-option-design-ux'));

        expect(changes[changes.length - 1]).toEqual(['react', 'ux']);
    });

    it('can size the multi-select panel by its visible columns', () => {
        render(
            <MultiCascaderSelect
                options={OPTIONS}
                maxWidth="calc(100vw - 32px)"
                matchTriggerWidth={false}
                data-testid="content-sized-multi"
            />,
        );

        const trigger = screen.getByTestId('content-sized-multi-trigger');
        vi.spyOn(trigger, 'getBoundingClientRect').mockReturnValue({ width: 640 } as DOMRect);

        fireEvent.click(trigger);
        const panel = screen.getByTestId('content-sized-multi-panel');
        expect(panel.style.minWidth).toBe('');
        expect(panel.style.maxWidth).toBe('calc(100vw - 32px)');
    });
});
describe('MultiCascaderSelect default opening', () => {
    it('opens immediately when mounted with defaultOpened', () => {
        render(<MultiCascaderSelect options={OPTIONS} defaultOpened data-testid="default-open" />);

        expect(screen.getByTestId('default-open-panel')).toBeTruthy();
    });
});

describe('MultiCascaderSelect custom target', () => {
    it('renders the custom target and passes selected options after selection', () => {
        render(
            <MultiCascaderSelect
                options={OPTIONS}
                value={['react']}
                targetComponent={({ selectedOptions, onClick }) => (
                    <button type="button" data-testid="custom-target" onClick={onClick}>
                        {selectedOptions.map((option) => option.label).join('、')}
                    </button>
                )}
            />,
        );

        expect(screen.getByTestId('custom-target').textContent).toBe('React');
    });
});
