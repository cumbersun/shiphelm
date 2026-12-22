import { forwardRef, useImperativeHandle } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { FeedbackContentInlineField } from './FeedbackContentInlineField';

vi.mock('@/components/rich-text-editor', () => ({ RichTextEditor: forwardRef(({ value, onChange, onBlur, disabled }: any, ref) => {
    useImperativeHandle(ref, () => ({ getHtmlAfterUploads: async () => value }), [value]);
    return <textarea aria-label="反馈描述草稿" value={value} disabled={disabled} onChange={event => onChange(event.target.value)} onBlur={onBlur} />;
}) }));
vi.mock('@/components/RichTextHtmlPreview', () => ({ RichTextHtmlPreview: ({ html }: any) => <p>{html}</p> }));

it('标题在父页面保存锁定期间保留输入；失败后可重试同一草稿', async () => {
    let reject!: (error: Error) => void;
    const save = vi.fn().mockImplementationOnce(() => new Promise<boolean>((_, fail) => { reject = fail; })).mockResolvedValue(true);
    const { rerender } = render(<FeedbackContentInlineField kind="title" value="原反馈" disabled={false} onSave={save} />);
    fireEvent.click(screen.getByRole('button', { name: '编辑反馈标题' }));
    fireEvent.change(screen.getByRole('textbox'), { target: { value: '新反馈' } });
    fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Enter' });
    rerender(<FeedbackContentInlineField kind="title" value="原反馈" disabled onSave={save} />);
    expect(screen.getByRole('textbox')).toHaveProperty('value', '新反馈');
    await act(async () => reject(new Error('network')));
    rerender(<FeedbackContentInlineField kind="title" value="原反馈" disabled={false} onSave={save} />);
    expect(screen.getByRole('alert')).toBeTruthy();
    fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Enter' });
    await waitFor(() => expect(save).toHaveBeenNthCalledWith(2, '新反馈'));
});

it('描述失败保留草稿并就地重试；重复失焦只发起一次保存', async () => {
    let finish!: (saved: boolean) => void;
    const save = vi.fn().mockImplementationOnce(() => new Promise<boolean>(resolve => { finish = resolve; })).mockResolvedValue(true);
    render(<FeedbackContentInlineField kind="description" value="原描述" disabled={false} onSave={save} />);
    fireEvent.click(screen.getByRole('button', { name: '编辑反馈描述' }));
    const input = screen.getByLabelText('反馈描述草稿');
    fireEvent.change(input, { target: { value: '保留的草稿' } });
    fireEvent.blur(input); fireEvent.blur(input);
    await waitFor(() => expect(save).toHaveBeenCalledTimes(1));
    // 乐观保存：失焦即回到预览展示草稿，失败后草稿仍在，可就地重试。
    await act(async () => finish(false));
    expect(screen.getByText('保留的草稿')).toBeTruthy();
    fireEvent.click(await screen.findByRole('button', { name: '重试' }));
    await waitFor(() => expect(save).toHaveBeenNthCalledWith(2, '保留的草稿'));
});

it('描述 Esc 放弃当前草稿，既不保存也不关闭外层详情', async () => {
    const save = vi.fn(); const outer = vi.fn();
    render(<div onKeyDown={outer}><FeedbackContentInlineField kind="description" value="原描述" disabled={false} onSave={save} /></div>);
    fireEvent.click(screen.getByRole('button', { name: '编辑反馈描述' }));
    const input = screen.getByLabelText('反馈描述草稿');
    fireEvent.change(input, { target: { value: '取消的草稿' } });
    fireEvent.keyDown(input, { key: 'Escape' }); fireEvent.blur(input);
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 10)); });
    expect(save).not.toHaveBeenCalled(); expect(outer).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: '编辑反馈描述' }));
    expect(screen.getByLabelText('反馈描述草稿')).toHaveProperty('value', '原描述');
});
