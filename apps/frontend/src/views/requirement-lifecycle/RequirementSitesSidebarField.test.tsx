import { useState, type ReactNode } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { RequirementSitesSidebarField } from './RequirementSitesSidebarField';
import { notifyRequirementDetailEditStart } from './requirementDetailEditSession';

// Mock only the vendor menu boundary; draft, validation, saving and edit-session behavior stay real.
vi.mock('@gate/gate-ui', () => {
    type MenuProps = {
        value?: string | string[];
        data: Array<{ value: string; label: string }>;
        dropdownOpened: boolean;
        onDropdownOpen: () => void;
        onDropdownClose: () => void;
        onChange: (value: string | string[]) => void;
        disabled?: boolean;
        searchPlaceholder: string;
        footerSection?: ReactNode;
        targetComponent: (props: { onClick: () => void }) => ReactNode;
    };
    const Menu = ({ multiple = false, ...props }: MenuProps & { multiple?: boolean }) => <>
        {props.targetComponent({ onClick: () => props.dropdownOpened ? props.onDropdownClose() : props.onDropdownOpen() })}
        {props.dropdownOpened ? <div role="listbox">
            <input placeholder={props.searchPlaceholder} />
            {props.data.map((option) => <button key={option.value} role="option" onClick={() => {
                const selected = Array.isArray(props.value) ? props.value : [];
                props.onChange(multiple ? selected.includes(option.value) ? selected.filter((value) => value !== option.value) : [...selected, option.value] : option.value);
                if (!multiple) props.onDropdownClose();
            }}>{option.label}</button>)}
            {props.footerSection}
        </div> : null}
    </>;
    return {
        SearchSelect: Menu,
        SearchMultiSelect: (props: MenuProps) => <Menu {...props} multiple />,
        Empty: ({ label }: { label?: ReactNode }) => <span>{label}</span>,
    };
});

function Field({ onSave = vi.fn(), readOnly = false, initialValues = ['MAIN'] }: {
    onSave?: (values: string[]) => unknown;
    readOnly?: boolean;
    initialValues?: string[];
}) {
    const [values, setValues] = useState(initialValues);
    return <RequirementSitesSidebarField value={values} readOnly={readOnly}
        onSave={async (next) => { await onSave(next); setValues(next); }}
    />;
}

describe('所属站点属性编辑', () => {
    it('历史空站点未改动时关闭，不校验或提交', async () => {
        const onSave = vi.fn();
        const user = userEvent.setup();
        render(<Field initialValues={[]} onSave={onSave} />);
        await user.click(screen.getByRole('button', { name: '编辑所属站点' }));
        act(() => notifyRequirementDetailEditStart());
        expect(screen.queryByRole('listbox')).toBeNull();
        expect(screen.queryByRole('alert')).toBeNull();
        expect(onSave).not.toHaveBeenCalled();
    });

    it('历史空站点可首次填写，填写后不能取消最后一项', async () => {
        const onSave = vi.fn();
        const user = userEvent.setup();
        render(<Field initialValues={[]} onSave={onSave} />);
        await user.click(screen.getByRole('button', { name: '编辑所属站点' }));
        await user.click(screen.getByRole('option', { name: '主站' }));
        await user.click(screen.getByRole('option', { name: '主站' }));
        fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
        await waitFor(() => expect(onSave).toHaveBeenCalledExactlyOnceWith(['MAIN']));
    });

    it('多选允许选择具体站点，不涉及替换它们，保存最新值', async () => {
        const onSave = vi.fn();
        const user = userEvent.setup();
        render(<Field onSave={onSave} />);
        await user.click(screen.getByRole('button', { name: '编辑所属站点' }));
        await user.click(screen.getByRole('option', { name: 'AU' }));
        expect(screen.getByRole('button', { name: '编辑所属站点' }).parentElement?.textContent).toMatch(/主站.*AU/);
        expect(onSave).not.toHaveBeenCalled();
        await user.click(screen.getByRole('option', { name: '不涉及' }));
        expect(screen.getByRole('button', { name: '编辑所属站点' }).parentElement?.textContent).toContain('不涉及');
        fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
        await waitFor(() => expect(onSave).toHaveBeenCalledExactlyOnceWith(['NONE']));
        expect(screen.queryByRole('listbox')).toBeNull();
    });

    it('Esc提交草稿，不冒泡关闭详情', async () => {
        const onSave = vi.fn();
        const closeDetail = vi.fn();
        const user = userEvent.setup();
        render(<div onKeyDown={closeDetail}><Field onSave={onSave} /></div>);
        await user.click(screen.getByRole('button', { name: '编辑所属站点' }));
        await user.click(screen.getByRole('option', { name: 'AU' }));
        fireEvent.keyDown(screen.getByPlaceholderText('搜索所属站点'), { key: 'Escape' });
        await waitFor(() => expect(onSave).toHaveBeenCalledExactlyOnceWith(['MAIN', 'AU']));
        expect(closeDetail).not.toHaveBeenCalled();
        expect(screen.getByRole('button', { name: '编辑所属站点' }).parentElement?.textContent).toContain('主站');
        expect(screen.getByRole('button', { name: '编辑所属站点' }).parentElement?.textContent).toContain('AU');
    });

    it('保存失败保留草稿但不打开菜单，重试成功后显示新值', async () => {
        const onSave = vi.fn().mockRejectedValueOnce(new Error('failure')).mockResolvedValueOnce(undefined);
        const user = userEvent.setup();
        render(<Field onSave={onSave} />);
        await user.click(screen.getByRole('button', { name: '编辑所属站点' }));
        await user.click(screen.getByRole('option', { name: 'AU' }));
        fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
        await waitFor(() => expect(screen.getByRole('alert').textContent).toBe('保存失败，请重试'));
        expect(screen.getByRole('button', { name: '编辑所属站点' }).parentElement?.textContent).toMatch(/主站.*AU/);
        expect(screen.queryByRole('listbox')).toBeNull();
        fireEvent.click(screen.getByRole('button', { name: '重试保存' }));
        await waitFor(() => expect(onSave).toHaveBeenCalledTimes(2));
        await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
    });

    it('侧栏站点禁止取消最后一项，仍可替换选项', async () => {
        const onSave = vi.fn();
        const user = userEvent.setup();
        render(<Field onSave={onSave} />);
        await user.click(screen.getByRole('button', { name: '编辑所属站点' }));
        await user.click(screen.getByRole('option', { name: '主站' }));
        act(() => notifyRequirementDetailEditStart());
        expect(onSave).not.toHaveBeenCalled();
        expect(screen.getByRole('button', { name: '编辑所属站点' }).parentElement?.textContent).toContain('主站');
        await user.click(screen.getByRole('button', { name: '编辑所属站点' }));
        await user.click(screen.getByRole('option', { name: 'AU' }));
        await user.click(screen.getByRole('option', { name: '主站' }));
        fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
        await waitFor(() => expect(onSave).toHaveBeenCalledExactlyOnceWith(['AU']));
    });

    it('未改动不提交，整体冻结后不可编辑', async () => {
        const onSave = vi.fn();
        const user = userEvent.setup();
        const view = render(<Field onSave={onSave} />);
        await user.click(screen.getByRole('button', { name: '编辑所属站点' }));
        act(() => notifyRequirementDetailEditStart());
        expect(onSave).not.toHaveBeenCalled();
        view.unmount();
        render(<Field onSave={onSave} readOnly />);
        expect((screen.getByRole('button', { name: '编辑所属站点' }) as HTMLButtonElement).disabled).toBe(true);
        await user.click(screen.getByRole('button', { name: '编辑所属站点' }));
        expect(screen.queryByRole('listbox')).toBeNull();
    });
});


it('编辑所属站点时不叠加完整明细预览，未改关闭不提交', async () => {
    const user = userEvent.setup();
    const onSave = vi.fn();
    const width = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(100);
    const bounds = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
        return { width: this.hasAttribute('data-measure-count') ? 24 : 40, height: 20, x: 0, y: 0, top: 0, left: 0, right: 40, bottom: 20, toJSON() {} };
    });
    try {
        render(<Field initialValues={['MAIN', 'AU', 'UK', 'BR']} onSave={onSave} />);
        await user.click(screen.getByRole('button', { name: '查看全部所属站点，共 4 项' }));
        expect(screen.getByRole('dialog', { name: '所属站点 · 4' })).toBeTruthy();
        await user.keyboard('{Escape}');
        await user.click(screen.getByRole('button', { name: '编辑所属站点' }));
        const trigger = screen.getByRole('button', { name: '编辑所属站点' });
        fireEvent.focus(trigger);
        fireEvent.mouseEnter(trigger.querySelector('.requirement-multi-cell')!);
        await act(async () => { await new Promise(resolve => setTimeout(resolve, 220)); });
        expect(screen.getByRole('listbox')).toBeTruthy();
        expect(screen.queryByRole('dialog', { name: '所属站点 · 4' })).toBeNull();
        fireEvent.keyDown(screen.getByRole('listbox'), { key: 'Escape' });
        expect(screen.queryByRole('listbox')).toBeNull();
        expect(onSave).not.toHaveBeenCalled();
    } finally { width.mockRestore(); bounds.mockRestore(); }
});
