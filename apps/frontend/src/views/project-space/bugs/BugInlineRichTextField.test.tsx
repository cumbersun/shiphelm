import { forwardRef, useImperativeHandle, useRef } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { BugInlineRichTextField } from './BugInlineRichTextField';

vi.mock('@/components/RichTextEditor', () => ({
    RICH_TEXT_HTML_CONTENT_CLASS: 'rich-text-html',
    RichTextEditor: forwardRef(function MockRichTextEditor(
        props: {
            value: string;
            disabled?: boolean;
            onChange: (next: string) => void;
            onBlur?: () => void;
        },
        ref,
    ) {
        const valueRef = useRef(props.value);
        valueRef.current = props.value;
        useImperativeHandle(ref, () => ({
            getHtmlAfterUploads: async () => valueRef.current,
        }), []);
        return (
            <textarea
                aria-label="富文本编辑"
                disabled={props.disabled}
                value={props.value}
                onChange={(event) => props.onChange(event.target.value)}
                onBlur={() => props.onBlur?.()}
            />
        );
    }),
}));

function renderField(maxCharacters?: number, html = '') {
    const onSave = vi.fn(async () => undefined);
    render(
        <>
            <button type="button">外面</button>
            <BugInlineRichTextField
                html={html}
                ownerId="bug-retrospective-note-1"
                ariaLabel="编辑缺陷根因"
                emptyText="待填"
                maxCharacters={maxCharacters}
                showEditHint={false}
                onSave={onSave}
            />
        </>,
    );
    return { onSave };
}

function clickOutside() {
    fireEvent.mouseDown(screen.getByRole('button', { name: '外面' }));
}

describe('复盘富文本字数限制', () => {
    it('编辑时右下角显示当前字数，未超出时点外部仍保存并退出编辑', async () => {
        const { onSave } = renderField(5);
        fireEvent.click(screen.getByRole('button', { name: '编辑缺陷根因' }));
        const editor = screen.getByRole('textbox', { name: '富文本编辑' });
        fireEvent.change(editor, { target: { value: '<p>你好</p>' } });
        const counter = screen.getByText('2/5');
        expect(counter.className).not.toContain('text-[var(--function-error,var(--app-danger))]');
        expect(counter.className).toContain('text-[var(--color-text-text-tertiary,#a0a3a7)]');

        clickOutside();
        await waitFor(() => expect(onSave).toHaveBeenCalledWith('<p>你好</p>'));
        expect(screen.queryByRole('textbox', { name: '富文本编辑' })).toBeNull();
    });

    it('超出上限时计数变红，不保存，草稿留在编辑态', async () => {
        const { onSave } = renderField(2, '<p>甲</p>');
        fireEvent.click(screen.getByRole('button', { name: '编辑缺陷根因' }));
        const editor = screen.getByRole('textbox', { name: '富文本编辑' });
        fireEvent.change(editor, { target: { value: '<p>甲乙丙</p>' } });

        const counter = screen.getByText('3/2');
        expect(counter.className).toContain('text-[var(--function-error,var(--app-danger))]');

        clickOutside();
        fireEvent.blur(editor);
        await new Promise((resolve) => setTimeout(resolve, 20));
        expect(onSave).not.toHaveBeenCalled();
        expect(screen.getByRole('textbox', { name: '富文本编辑' })).toHaveProperty('value', '<p>甲乙丙</p>');
    });

    it('未设置上限时不显示计数，点外部仍保存', async () => {
        const { onSave } = renderField(undefined);
        fireEvent.click(screen.getByRole('button', { name: '编辑缺陷根因' }));
        fireEvent.change(screen.getByRole('textbox', { name: '富文本编辑' }), { target: { value: '<p>很长很长</p>' } });
        expect(screen.queryByText(/\/\d+/)).toBeNull();
        clickOutside();
        await waitFor(() => expect(onSave).toHaveBeenCalledWith('<p>很长很长</p>'));
    });
});
