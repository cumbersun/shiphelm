import { useState } from 'react';
import { ThemeProvider } from '@gate/gate-ui';
import { fireEvent, render, screen } from '@testing-library/react';
import { afterAll, beforeAll, describe, expect, it, vi } from 'vitest';
import { ProjectSidebarCollaborationBusinessEditor } from './projectSidebarFormFields';

vi.mock('@gate/gate-ui', async (importOriginal) => {
    const actual = await importOriginal<typeof import('@gate/gate-ui')>();
    return {
        ...actual,
        Input: ({ value, onChange, placeholder }: React.InputHTMLAttributes<HTMLInputElement>) => (
            <input value={value} onChange={onChange} placeholder={placeholder} />
        ),
        Checkbox: ({ checked }: { checked?: boolean }) => <input type="checkbox" checked={checked} readOnly />,
    };
});

vi.mock('@gate/popover', async (importOriginal) => {
    const actual = await importOriginal<typeof import('@gate/popover')>();
    const { MockPopover } = await import('@/ui/test/gateUiMocks');
    return { ...actual, Popover: MockPopover };
});

beforeAll(() => {
    vi.stubGlobal('matchMedia', (media: string) => ({
        matches: false, media, onchange: null,
        addListener: vi.fn(), removeListener: vi.fn(),
        addEventListener: vi.fn(), removeEventListener: vi.fn(), dispatchEvent: vi.fn(),
    }));
});
afterAll(() => vi.unstubAllGlobals());

const options = [{
    value: 'space', label: '产品空间', nonSelectable: true,
    children: [{
        value: 'business', label: '交易业务',
        children: [{ value: 'spot', label: '现货' }, { value: 'contract', label: '合约' }],
    }],
}];

function renderEditor() {
    const onChange = vi.fn();
    const onClose = vi.fn();
    function Editor() {
        const [value, setValue] = useState<string[]>([]);
        return <ProjectSidebarCollaborationBusinessEditor
            options={options}
            value={value}
            displayLabel="请选择"
            onChange={(next) => { setValue(next ?? []); onChange(next); }}
            onDropdownClose={onClose}
        />;
    }
    const result = render(<ThemeProvider><Editor /></ThemeProvider>);
    return { ...result, onChange, onClose };
}

describe('项目协作业务线下拉', () => {
    it('打开后以紧凑菜单展示，并允许多级面板展开而不被 240px 截断', () => {
        const { container, onChange } = renderEditor();
        const parent = screen.getByRole('button', { name: '产品空间' });
        expect(parent.className).toContain('!h-6');
        expect(parent.className).toContain('!text-[12px]');
        expect(screen.queryByRole('checkbox')).toBeNull();
        fireEvent.click(parent);
        fireEvent.click(screen.getByRole('button', { name: '交易业务' }));
        expect(screen.getByRole('button', { name: '现货' })).toBeTruthy();
        expect(screen.getByRole('button', { name: '合约' })).toBeTruthy();
        expect(onChange).not.toHaveBeenCalled();
        expect(container.querySelector<HTMLElement>('[data-cascader-panel]')?.style.maxWidth).not.toBe('240px');
    });

    it('父级仅展开，叶子选中才显示勾，连续多选与搜索均不关闭菜单', () => {
        const { container, onChange, onClose } = renderEditor();
        fireEvent.click(screen.getByRole('button', { name: '产品空间' }));
        fireEvent.click(screen.getByRole('button', { name: '交易业务' }));
        const spot = screen.getByRole('button', { name: '现货' });
        const check = () => spot.querySelector<HTMLElement>('[style*="visibility"]');
        expect(check()?.style.visibility).toBe('hidden');
        fireEvent.click(spot);
        expect(check()?.style.visibility).toBe('visible');
        fireEvent.click(screen.getByRole('button', { name: '合约' }));
        expect(onChange).toHaveBeenLastCalledWith(['spot', 'contract']);
        fireEvent.click(spot);
        expect(onChange).toHaveBeenLastCalledWith(['contract']);
        fireEvent.change(screen.getByPlaceholderText('搜索业务线'), { target: { value: '合约' } });
        fireEvent.click(screen.getByRole('button', { name: '产品空间' }));
        fireEvent.click(screen.getByRole('button', { name: '交易业务' }));
        expect(screen.queryByRole('button', { name: '现货' })).toBeNull();
        expect(screen.getByRole('button', { name: '合约' })).toBeTruthy();
        expect(onClose).not.toHaveBeenCalled();
        fireEvent.pointerDown(document.body);
        expect(container.querySelector('[data-cascader-panel]')).toBeNull();
        expect(onClose).toHaveBeenCalledOnce();
        fireEvent.click(screen.getByRole('button', { name: '请选择' }));
        fireEvent.keyDown(document, { key: 'Escape' });
        expect(container.querySelector('[data-cascader-panel]')).toBeNull();
        expect(onClose).toHaveBeenCalledTimes(2);
    });
});
