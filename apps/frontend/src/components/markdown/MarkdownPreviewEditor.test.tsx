import { act, fireEvent, render, waitFor, within } from '@testing-library/react';
import { createRef } from 'react';
import remarkGfm from 'remark-gfm';
import remarkParse from 'remark-parse';
import { unified } from 'unified';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { MarkdownPreviewEditor, type MarkdownPreviewEditorHandle } from '../MarkdownPreviewEditor';
import e12 from './__fixtures__/e12-quality-review.md?raw';

vi.mock('@/api/projectMaterialsApi', () => ({ uploadProjectMaterial: vi.fn() }));

beforeEach(() => {
    // JSDOM has a Selection but does not implement Range layout for Crepe's cursor.
    vi.stubGlobal('IntersectionObserver', class {
        observe() {}
        unobserve() {}
        disconnect() {}
    });
    Object.defineProperties(Range.prototype, {
        getClientRects: { configurable: true, value: () => [] },
        getBoundingClientRect: { configurable: true, value: () => new DOMRect() },
    });
});

afterEach(() => {
    vi.unstubAllGlobals();
    Reflect.deleteProperty(Range.prototype, 'getClientRects');
    Reflect.deleteProperty(Range.prototype, 'getBoundingClientRect');
});

const markdownParser = unified().use(remarkParse).use(remarkGfm);

function markdownStructure(markdown: string) {
    return JSON.parse(JSON.stringify(markdownParser.parse(markdown), (key, value) => (
        key === 'position' ? undefined : value
    )));
}

async function openEditor(markdown: string) {
    const ref = createRef<MarkdownPreviewEditorHandle>();
    const onChange = vi.fn();
    const { container, queryByText } = render(
        <MarkdownPreviewEditor ref={ref} value={markdown} onChange={onChange} />,
    );
    const editable = await waitFor(() => {
        expect(queryByText('加载编辑器...')).toBeNull();
        expect(queryByText('Markdown 编辑器加载失败')).toBeNull();
        const node = container.querySelector<HTMLElement>('.ProseMirror[contenteditable="true"]');
        expect(node).not.toBeNull();
        return node!;
    });
    // Crepe's list NodeViews restore the selection on the next frame after mounting.
    await act(async () => {
        await new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
    });
    return { editable, onChange, getMarkdown: () => ref.current!.getMarkdown() };
}

function selectText(editable: HTMLElement, target: HTMLElement, replace: boolean) {
    editable.focus();
    const range = document.createRange();
    range.selectNodeContents(target);
    if (!replace) range.collapse(false);
    const selection = window.getSelection()!;
    selection.removeAllRanges();
    selection.addRange(range);
    fireEvent(document, new Event('selectionchange'));
}

function pasteText(editable: HTMLElement, text: string) {
    fireEvent.paste(editable, {
        clipboardData: { getData: (type: string) => type === 'text/plain' ? text : '' },
    });
}

it('loads all five ordered and five unordered E12 items into the editable document', async () => {
    const { editable } = await openEditor(e12);
    for (const [tag, marker] of [['ol', /^\d+\. (.+)$/gm], ['ul', /^- (.+)$/gm]] as const) {
        const expected = Array.from(e12.matchAll(marker), ([, text]) => text);
        expect(expected).toHaveLength(5);
        const items = editable.querySelectorAll(`:scope > ${tag} > *`);
        expect(Array.from(items, (item) => item.querySelector('p')?.textContent)).toEqual(expected);
    }
});

it('keeps the complete E12 document when the only edit is an appended paragraph', async () => {
    const { editable, getMarkdown, onChange } = await openEditor(e12);
    const appended = '验收范围补充：仅核对本份测试文档。';
    act(() => {
        selectText(editable, editable.querySelector<HTMLElement>(':scope > p:last-child')!, false);
        fireEvent.keyDown(editable, { key: 'Enter', code: 'Enter', keyCode: 13 });
        pasteText(editable, appended);
    });
    const saved = getMarkdown();
    expect(saved).toContain(appended);
    expect(markdownStructure(saved)).toEqual(markdownStructure(`${e12}\n${appended}\n`));
    await waitFor(() => expect(onChange).toHaveBeenLastCalledWith(saved));
});

it('keeps mixed nested lists, tasks, a GFM table, a quote and a fenced block when editing one paragraph', async () => {
    const source = [
        '# 小范围编辑',
        '',
        '保留开头。',
        '',
        '4. 编号父项',
        '   - 无序子项',
        '     1. 编号孙项',
        '',
        '5. 编号次项',
        '',
        '待修改的段落。',
        '',
        '- 无序父项',
        '  1. 编号子项',
        '- [x] 已验收',
        '- [ ] 待验收',
        '',
        '| 字段 | 示例 |',
        '| --- | --- |',
        '| 状态 | 完成 |',
        '',
        '> 保留引用。',
        '',
        '```text',
        '1. 这是代码，不是列表',
        '```',
        '',
        '保留结尾。',
    ].join('\n');
    const { editable, getMarkdown } = await openEditor(source);
    const target = within(editable).getByText('待修改的段落。');
    act(() => {
        selectText(editable, target, true);
        pasteText(editable, '已修改的段落。');
    });
    const saved = getMarkdown();
    expect(saved).toContain('已修改的段落。');
    expect(markdownStructure(saved)).toEqual(markdownStructure(source.replace('待修改的段落。', '已修改的段落。')));
});

it('preserves the start number and task state of an ordered list pasted from editor HTML', async () => {
    const { editable, getMarkdown, onChange } = await openEditor('');
    const html = '<ol start="7" data-spread="true">'
        + '<li data-item-type="task" data-label="7." data-list-type="ordered" data-spread="false" data-checked="true"><p>已验收</p></li>'
        + '<li data-label="8." data-list-type="ordered" data-spread="false"><p>后续记录</p></li>'
        + '</ol>';
    act(() => {
        selectText(editable, editable.querySelector<HTMLElement>('p')!, false);
        fireEvent.paste(editable, {
            clipboardData: { getData: (type: string) => type === 'text/html' ? html : '' },
        });
    });
    const saved = getMarkdown();
    expect(markdownStructure(saved)).toEqual(markdownStructure('7. [x] 已验收\n\n8. 后续记录\n'));
    await waitFor(() => expect(onChange).toHaveBeenLastCalledWith(saved));
});
