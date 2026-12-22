import {
    DomEditor,
    IDomEditor,
    IModuleConf,
    SlateEditor,
    SlateElement,
    SlateRange,
    SlateTransforms,
} from '@wangeditor/editor';

import { isOrderedListPrefix } from './orderedListMarkdownPrefix';

/** 取光标所在 block 起点到光标之间的文字，判断它是不是 markdown 关键字。 */
function getBeforeText(editor: IDomEditor): { beforeText: string; range: SlateRange | null } {
    const { selection } = editor;
    if (selection == null) return { beforeText: '', range: null };
    const block = SlateEditor.above(editor, {
        match: (n) => SlateEditor.isBlock(editor, n as never),
    });
    if (block == null) return { beforeText: '', range: null };
    const range = { anchor: selection.anchor, focus: SlateEditor.start(editor, block[1]) };
    return { beforeText: SlateEditor.string(editor, range) || '', range };
}

/**
 * 输入 `1.` + 空格时，把当前段落转成有序列表项。
 *
 * 注册顺序上排在官方插件之后，于是包在最外层、先拿到输入：命中就自己处理，
 * 不命中原样交回下一层（官方插件的 `-` `#` 等规则）。
 */
function withOrderedListMarkdown<T extends IDomEditor>(editor: T): T {
    const { insertText } = editor;

    editor.insertText = (text: string) => {
        const { selection } = editor;
        if (selection == null) return insertText(text);
        if (SlateRange.isExpanded(selection)) return insertText(text);
        if (text !== ' ') return insertText(text);
        if (DomEditor.getSelectedNodeByType(editor, 'paragraph') == null) return insertText(text);

        const { beforeText, range } = getBeforeText(editor);
        if (!range || !isOrderedListPrefix(beforeText)) return insertText(text);

        // 删掉 `1.` 这几个字，再把段落本身改成列表项。
        //
        // 不要学官方插件那样再 wrapNodes 一层 numbered-list：WangEditor 的列表是扁平的
        // list-item 节点，normalizeNode 里对 bulleted-list / numbered-list 一律 unwrapNodes，
        // 包了也会被拆掉，只留下一个没有 ordered 的 list-item，渲染出来还是圆点。
        // 有序无序由 list-item 自己的 ordered 属性决定，缩进由 level 决定。
        SlateTransforms.select(editor, range);
        SlateTransforms.delete(editor);
        SlateTransforms.setNodes<SlateElement>(
            editor,
            { type: 'list-item', ordered: true, level: 0 } as unknown as Partial<SlateElement>,
            { match: (n) => SlateEditor.isBlock(editor, n as never) },
        );
    };

    return editor;
}

export const orderedListMarkdownModule: Partial<IModuleConf> = {
    editorPlugin: withOrderedListMarkdown,
};
