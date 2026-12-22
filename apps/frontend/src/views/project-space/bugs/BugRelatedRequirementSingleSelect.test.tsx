import { ThemeProvider } from '@gate/gate-ui';
import { fireEvent, render as renderWithoutTheme, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router-dom';
import { useState } from 'react';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';
import { RelatedRequirementsSidebarField } from '@/views/requirement-lifecycle/RelatedRequirementsSidebarField';

beforeAll(() => vi.stubGlobal('matchMedia', (media: string) => ({ matches: false, media,
    addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} })));
afterAll(() => vi.unstubAllGlobals());
const render = (ui: React.ReactNode) => renderWithoutTheme(<ThemeProvider>{ui}</ThemeProvider>);
const search = vi.hoisted(() => vi.fn());
vi.mock('@gate/gate-ui', async (original) => ({
    ...await original<object>(),
    Checkbox: () => null,
    SearchMultiSelect: ({ onChange, onDropdownClose }: {
        onChange: (ids: string[]) => void;
        onDropdownClose: () => void;
    }) => <button onClick={() => { onChange(['first-id', 'second-id']); onDropdownClose(); }}>追加第二个需求</button>,
    SearchSelect: ({ data, value, renderOption, onChange, onDropdownClose, popoverWidth, dropdownPosition }: {
        data: Array<{ value: string; label: string }>;
        value: string | null;
        renderOption: (input: { option: { value: string; label: string }; checked: boolean }) => React.ReactNode;
        onChange: (id: string | null) => void;
        onDropdownClose: () => void;
        popoverWidth: number | string;
        dropdownPosition: string;
    }) => (
        <div data-testid="search-select" data-popover-width={popoverWidth} data-dropdown-position={dropdownPosition}>
            {data.map((option) => <div key={option.value} data-testid={`option-${option.value}`}>
                {renderOption({ option, checked: value === option.value })}
            </div>)}
            <button onClick={() => { onChange('second-id'); onDropdownClose(); }}>选择第二个需求</button>
        </div>
    ),
}));
vi.mock('@/ui', () => ({ InlineLoading: () => null }));
vi.mock('@/api/requirementApi', () => ({
    useSearchRequirementsForRelatedQuery: (keyword: string, options: unknown) => { search(keyword, options); return ({
        data: [{ id: 'second-id', requirementNo: 'REQ-2', title: '第二个需求' }],
        isFetching: false,
    }); },
}));

describe('BUG关联需求字段', () => {
    it.each([1, 3])('多选模式有 %s 个长标题时至少显示首个 Tag，其余显示数量', count => {
        const width = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(100);
        const pillWidth = vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockImplementation(function (this: HTMLElement) {
            return this.hasAttribute('data-measure-related-pill') ? 176 : 28;
        });
        try {
            const items = Array.from({ length: count }, (_, index) => ({ id: `r${index}`, title: `长标题需求${index}，超过可用宽度的完整标题` }));
            render(<MemoryRouter><RelatedRequirementsSidebarField selectedRequirements={items} /></MemoryRouter>);
            const field = screen.getByRole('button', { name: '编辑关联需求' });
            const visibleText = [...field.querySelectorAll('span')].find(el => el.textContent === items[0].title && !el.closest('[aria-hidden]'));
            expect(visibleText).toBeTruthy();
            if (count > 1) expect(field.textContent).toContain(`+${count - 1}`);
            else expect([...field.querySelectorAll('span')].filter(el => el.textContent === '+1' && !el.closest('[aria-hidden]'))).toHaveLength(0);
        } finally {
            width.mockRestore(); pillWidth.mockRestore();
        }
    });

    it('单选需求名超过字段宽度时仍显示截断标签，不显示 +1', () => {
        const containerWidth = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(120);
        const pillWidth = vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockImplementation(function (this: HTMLElement) {
            return this.hasAttribute('data-measure-related-pill') ? 176 : 0;
        });
        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        const longTitle = 'REQ-5012 这是一个超过关联需求字段宽度的需求名称';

        try {
            render(
                <QueryClientProvider client={client}>
                    <MemoryRouter>
                        <RelatedRequirementsSidebarField
                            selectedRequirements={[{ id: 'first-id', title: longTitle }]}
                            multiple={false}
                            spaceId="current-space"
                        />
                    </MemoryRouter>
                </QueryClientProvider>,
            );

            const field = screen.getByRole('button', { name: '编辑关联需求' });
            expect(field.textContent).toContain(longTitle);
            expect(field.textContent).not.toContain('+1');
            fireEvent.click(field);
            expect(search).toHaveBeenLastCalledWith('', expect.objectContaining({ spaceId: 'current-space', enabled: true }));
        } finally {
            containerWidth.mockRestore();
            pillWidth.mockRestore();
        }
    });

    it('单选和面板关闭在同一次点击发生时保存新需求并更新显示', async () => {
        const onChange = vi.fn();
        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        function Field() {
            const [selectedRequirements, setSelectedRequirements] = useState([
                { id: 'first-id', requirementNo: 'REQ-1', title: '第一个需求' },
            ]);
            return <RelatedRequirementsSidebarField
                selectedRequirements={selectedRequirements}
                multiple={false}
                onChange={async (ids) => {
                    onChange(ids);
                    setSelectedRequirements([{ id: ids[0], requirementNo: 'REQ-2', title: '第二个需求' }]);
                }}
            />;
        }
        render(
            <QueryClientProvider client={client}>
                <MemoryRouter>
                    <Field />
                </MemoryRouter>
            </QueryClientProvider>,
        );

        fireEvent.click(screen.getByRole('button', { name: '编辑关联需求' }));
        expect(screen.getByTestId('option-first-id').querySelector('svg')?.style.visibility).toBe('visible');
        expect(screen.getByTestId('option-second-id').querySelector('svg')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '选择第二个需求' }));

        await waitFor(() => expect(onChange).toHaveBeenCalledExactlyOnceWith(['second-id']));
        await waitFor(() => expect(screen.getByRole('button', { name: '编辑关联需求' }).textContent).toContain('REQ-2 第二个需求'));
    });

    it('多选后关闭面板提交当前选择，不重复提交', async () => {
        const onChange = vi.fn();
        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        render(
            <QueryClientProvider client={client}>
                <MemoryRouter>
                    <RelatedRequirementsSidebarField
                        selectedRequirements={[{ id: 'first-id', requirementNo: 'REQ-1', title: '第一个需求' }]}
                        onChange={onChange}
                    />
                </MemoryRouter>
            </QueryClientProvider>,
        );

        fireEvent.click(screen.getByRole('button', { name: '编辑关联需求' }));
        fireEvent.click(screen.getByRole('button', { name: '追加第二个需求' }));

        await waitFor(() => expect(screen.getByRole('button', { name: '编辑关联需求' }).textContent).toContain('REQ-1 第一个需求'));
        await waitFor(() => expect(onChange).toHaveBeenCalledExactlyOnceWith(['first-id', 'second-id']));
    });

    it('fitDropdownToField 时浮层按选择器本身量宽、左对齐；默认按属性菜单固定宽度、右对齐', async () => {
        // 整行（含行内标签 + 内边距）400，选择器本身 300：弹窗表单里浮层不能再按整行量，否则右侧越出字段
        const rect = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
            return { width: this.parentElement?.hasAttribute('data-editing') ? 300 : 400 } as DOMRect;
        });
        const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
        try {
            const { unmount } = render(
                <QueryClientProvider client={client}>
                    <MemoryRouter>
                        <RelatedRequirementsSidebarField selectedRequirements={[]} multiple={false} fitDropdownToField />
                    </MemoryRouter>
                </QueryClientProvider>,
            );
            fireEvent.click(screen.getByRole('button', { name: '添加关联需求' }));
            await waitFor(() => expect(screen.getByTestId('search-select').getAttribute('data-popover-width')).toBe('300'));
            expect(screen.getByTestId('search-select').getAttribute('data-dropdown-position')).toBe('bottom-start');
            unmount();

            render(
                <QueryClientProvider client={client}>
                    <MemoryRouter>
                        <RelatedRequirementsSidebarField selectedRequirements={[]} multiple={false} />
                    </MemoryRouter>
                </QueryClientProvider>,
            );
            fireEvent.click(screen.getByRole('button', { name: '添加关联需求' }));
            // 默认走 propertyMenuProps('requirement') 的固定宽度（master 口径），不再按整行 1.5 倍量
            await waitFor(() => expect(screen.getByTestId('search-select').getAttribute('data-popover-width')).toBe('min(480px, calc(100vw - 32px))'));
            expect(screen.getByTestId('search-select').getAttribute('data-dropdown-position')).toBe('bottom-end');
        } finally {
            rect.mockRestore();
        }
    });
});
