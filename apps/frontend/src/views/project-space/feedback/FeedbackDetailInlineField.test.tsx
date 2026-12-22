import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { PropertyValueTags } from '@/components/properties/PropertyValueTags';
import { describe, expect, it, vi } from 'vitest';
import { FeedbackDetailInlineField } from './FeedbackDetailInlineField';

vi.mock('@/ui', () => ({}));
vi.mock('./FeedbackDateTimePicker', () => ({ FeedbackDateTimePicker: () => null }));
vi.mock('@gate/gate-ui', async () => ({
    ...await vi.importActual<typeof import('@gate/gate-ui')>('@gate/gate-ui'),
    Select: ({ onChange, onDropdownClose }: any) => <div><button onClick={() => onChange('b')}>选择 B</button><button onClick={onDropdownClose}>关闭选项</button></div>,
    SearchMultiSelect: ({ onChange, onDropdownClose }: any) => <div><button onClick={() => onChange(['b'])}>勾选 B</button><button onClick={() => onChange([])}>清空</button><button onClick={onDropdownClose}>关闭选项</button></div>,
}));
const options = [{ value: 'a', label: 'A' }, { value: 'b', label: 'B' }];

describe('反馈属性后台保存', () => {
    it('单选先关闭，false 视为失败并重试原草稿', async () => {
        let finish!: (saved:boolean)=>void;
        const save = vi.fn().mockImplementationOnce(() => new Promise<boolean>(resolve => { finish=resolve; })).mockResolvedValue(true);
        render(<FeedbackDetailInlineField label="类型" value="a" options={options} disabled={false} onSave={save} />);
        fireEvent.click(screen.getByRole('button', {name:'选择类型'}));
        fireEvent.click(screen.getByRole('button', {name:'选择 B'}));
        expect(screen.queryByRole('button', {name:'关闭选项'})).toBeNull();
        await act(async () => finish(false));
        fireEvent.click(screen.getByRole('button', {name:'重试保存'}));
        await waitFor(() => expect(save).toHaveBeenNthCalledWith(2, 'b'));
        expect(screen.queryByRole('alert')).toBeNull();
    });
    it('多选仅在退出时保存，Esc 不关闭外层详情', async () => {
        const save = vi.fn().mockResolvedValue(true); const outer = vi.fn();
        render(<div onKeyDown={outer}><FeedbackDetailInlineField label="所属端" multiple value={[]} options={options} disabled={false} onSave={save} /></div>);
        fireEvent.click(screen.getByRole('button', {name:'选择所属端'}));
        fireEvent.click(screen.getByRole('button', {name:'勾选 B'}));
        expect(save).not.toHaveBeenCalled();
        fireEvent.keyDown(screen.getByRole('button', {name:'关闭选项'}), {key:'Escape'});
        await waitFor(() => expect(save).toHaveBeenCalledExactlyOnceWith(['b']));
        expect(outer).not.toHaveBeenCalled();
        expect(screen.queryByRole('button', {name:'关闭选项'})).toBeNull();
    });
    it('必填多选为空时留在编辑态，不发送保存', async () => {
        const save = vi.fn();
        render(<FeedbackDetailInlineField label="所属端" multiple required value={['a']} options={options} disabled={false} onSave={save} />);
        fireEvent.click(screen.getByRole('button', {name:'选择所属端'}));
        fireEvent.click(screen.getByRole('button', {name:'清空'}));
        fireEvent.click(screen.getByRole('button', {name:'关闭选项'}));
        expect(await screen.findByRole('alert')).toBeTruthy();
        expect(save).not.toHaveBeenCalled();
    });
});


it('readonly multi-value fields keep a keyboard preview outside disabled buttons without saving', async () => {
    const user = userEvent.setup(); const save = vi.fn();
    const width = vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(80);
    const rect = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({ width: 240 } as DOMRect);
    try {
        render(<FeedbackDetailInlineField label="协作业务线" multiple value={['a']} disabled options={options} onSave={save}
            display={<PropertyValueTags label="协作业务线" values={['完整业务线名称']} />} />);
        const preview = screen.getByLabelText('查看全部协作业务线，共 1 项');
        expect(preview.closest('button')).toBeNull();
        await user.tab();
        expect(await screen.findByRole('list', { name: '全部协作业务线' })).toBeTruthy();
        await user.keyboard('{Escape}');
        await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
        expect(save).not.toHaveBeenCalled();
    } finally { width.mockRestore(); rect.mockRestore(); }
});
