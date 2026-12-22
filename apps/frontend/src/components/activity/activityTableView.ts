import { TextSelection } from '@domternal/pm/state';
import { TableView } from '@domternal/extension-table';

const tableControlLabels: Record<string, string> = {
    'Cell formatting': '单元格格式',
    'Cell options': '单元格操作',
    'Column options': '列操作',
    'Row options': '行操作',
    'Merge cells': '合并单元格',
    'Split cell': '拆分单元格',
    'Toggle header cell': '切换表头单元格',
    'Insert Row Above': '在上方插入行',
    'Insert Row Below': '在下方插入行',
    'Delete Row': '删除行',
    'Insert Column Left': '在左侧插入列',
    'Insert Column Right': '在右侧插入列',
    'Delete Column': '删除列',
    'Cell alignment': '单元格对齐',
    Alignment: '单元格对齐',
    'Align left': '左对齐',
    'Align center': '居中对齐',
    'Align right': '右对齐',
    'Align top': '顶部对齐',
    'Align middle': '垂直居中',
    'Align bottom': '底部对齐',
};

const colorLabelMap: Record<string, string> = {
    Gray: '灰色',
    Brown: '棕色',
    Orange: '橙色',
    Yellow: '黄色',
    Green: '绿色',
    Blue: '蓝色',
    Purple: '紫色',
    Pink: '粉色',
    Red: '红色',
};

const editorControlLabels: Record<string, string> = {
    'Text formatting': '文本格式',
    'Text and background color': '文字和背景颜色',
    'More options': '更多选项',
    'Block actions (select within a single block)': '块操作（请选择单个块内内容）',
    'Block options': '块操作',
    'Normal text': '正文',
    Text: '文本',
    Heading: '标题',
    'Heading 1': '一级标题',
    'Heading 2': '二级标题',
    'Heading 3': '三级标题',
    Paragraph: '正文',
    Bold: '加粗',
    Italic: '斜体',
    Strikethrough: '删除线',
    Underline: '下划线',
    Code: '代码',
    Link: '链接',
    Blockquote: '引用块',
    Quote: '引用',
    'Code Block': '代码块',
    'Code block': '代码块',
    'Bullet List': '无序列表',
    'Bullet list': '无序列表',
    'Bulleted list': '无序列表',
    'Ordered List': '有序列表',
    'Ordered list': '有序列表',
    'Numbered list': '有序列表',
    'Task List': '待办列表',
    'To-do list': '待办列表',
    'Horizontal Rule': '分割线',
    Divider: '分割线',
    Delete: '删除',
    Duplicate: '复制',
    'Copy link': '复制链接',
    Colors: '颜色',
    'Text color': '文字颜色',
    'Background color': '背景颜色',
    Background: '背景',
    'Default text color': '默认文字颜色',
    'Default background': '默认背景',
    'No background': '无背景',
    'Turn into': '转换为',
    'Clear Formatting': '清除格式',
    'Align Left': '左对齐',
    'Align Center': '居中对齐',
    'Align Right': '右对齐',
    Justify: '两端对齐',
};

const editorControlSelector = [
    '[aria-label]',
    '[title]',
    '.dm-bubble-menu',
    '.dm-toolbar-dropdown-panel',
    '.dm-block-context-menu',
    '.dm-notion-color-picker',
].join(', ');

const editorTextControlSelector = [
    '.dm-bubble-menu',
    '.dm-toolbar-dropdown-panel',
    '.dm-block-context-menu',
    '.dm-notion-color-picker',
    '.dm-table-cell-toolbar',
    '.dm-table-controls-dropdown',
    '.dm-table-cell-align-dropdown',
].join(', ');


function translateActivityEditorLabel(label: string) {
    const trimmed = label.trim();
    const exact = editorControlLabels[trimmed] ?? tableControlLabels[trimmed];
    if (exact) return label.replace(trimmed, exact);

    const textColor = trimmed.match(/^(.+) text$/);
    if (textColor) {
        const color = colorLabelMap[textColor[1]] ?? textColor[1];
        return label.replace(trimmed, `${color}文字`);
    }

    const backgroundColor = trimmed.match(/^(.+) background$/);
    if (backgroundColor) {
        const color = colorLabelMap[backgroundColor[1]] ?? backgroundColor[1];
        return label.replace(trimmed, `${color}背景`);
    }

    const blockTextColor = trimmed.match(/^Text color: (.+)$/);
    if (blockTextColor) {
        return label.replace(trimmed, `文字颜色：${blockTextColor[1]}`);
    }

    const blockBackground = trimmed.match(/^Background: (.+)$/);
    if (blockBackground) {
        return label.replace(trimmed, `背景：${blockBackground[1]}`);
    }

    return undefined;
}

function shouldLocalizeEditorControlText(element: HTMLElement) {
    return element.matches(editorTextControlSelector) && !element.matches('.ProseMirror') && !element.closest('.ProseMirror');
}

function removeUnsupportedCellBackgroundControls(root: HTMLElement) {
    if (root.matches('[aria-label="Cell color"]')) root.remove();
    root.querySelectorAll<HTMLElement>('[aria-label="Cell color"]').forEach((element) => element.remove());
}

function localizeActivityControlElement(element: HTMLElement) {
    const ariaLabel = element.getAttribute('aria-label');
    const localizedAriaLabel = ariaLabel ? translateActivityEditorLabel(ariaLabel) : undefined;
    if (localizedAriaLabel) element.setAttribute('aria-label', localizedAriaLabel);

    const title = element.getAttribute('title');
    const localizedTitle = title ? translateActivityEditorLabel(title) : undefined;
    if (localizedTitle) element.setAttribute('title', localizedTitle);

    if (!shouldLocalizeEditorControlText(element)) return;

    const textNodes = document.createTreeWalker(element, NodeFilter.SHOW_TEXT);
    let textNode: Text | null;
    while ((textNode = textNodes.nextNode() as Text | null)) {
        const text = textNode.textContent;
        if (!text) continue;
        const localizedText = translateActivityEditorLabel(text);
        if (localizedText) textNode.textContent = localizedText;
    }
}

/** Localizes Domternal editor toolbar, block, and table control labels. */
export function localizeActivityEditorControls(root: HTMLElement) {
    const elements = [
        ...(root.matches(editorControlSelector) ? [root] : []),
        ...root.querySelectorAll<HTMLElement>(editorControlSelector),
    ];
    elements.forEach(localizeActivityControlElement);
    removeUnsupportedCellBackgroundControls(root);
}


/** Localizes mounted table controls and removes the unsupported cell-background action. */
export function localizeActivityTableControls(root: HTMLElement) {
    const elements = [
        ...(root.matches('[aria-label]') ? [root] : []),
        ...root.querySelectorAll<HTMLElement>('[aria-label]'),
    ];
    elements.forEach((element) => {
        const sourceLabel = element.getAttribute('aria-label');
        const label = sourceLabel ? tableControlLabels[sourceLabel] : undefined;
        if (!label) return;
        element.setAttribute('aria-label', label);
        const textNodes = document.createTreeWalker(element, NodeFilter.SHOW_TEXT);
        let textNode: Text | null;
        while ((textNode = textNodes.nextNode() as Text | null)) {
            const text = textNode.textContent?.trim();
            const translatedText = text ? tableControlLabels[text] : undefined;
            if (translatedText) textNode.textContent = translatedText;
        }
    });

    removeUnsupportedCellBackgroundControls(root);
}

/** Chinese-only table controls for the Moments editor, without cell backgrounds. */
export class ActivityTableView extends TableView {
    private readonly controlsObserver: MutationObserver;
    private readonly deleteTableButton: HTMLButtonElement;


    constructor(...args: ConstructorParameters<typeof TableView>) {
        super(...args);
        this.deleteTableButton = document.createElement('button');
        this.deleteTableButton.type = 'button';
        this.deleteTableButton.className = 'activity-table-delete-button';
        this.deleteTableButton.setAttribute('aria-label', '删除表格');
        this.deleteTableButton.title = '删除表格';
        this.deleteTableButton.textContent = '删除表格';
        this.deleteTableButton.addEventListener('mousedown', (event) => {
            event.preventDefault();
            event.stopPropagation();
        });
        this.deleteTableButton.addEventListener('click', (event) => {
            event.preventDefault();
            event.stopPropagation();
            this.deleteCurrentTable();
        });
        this.dom.appendChild(this.deleteTableButton);

        const editorHost = this.view.dom.closest<HTMLElement>('.dm-editor') ?? this.view.dom;
        localizeActivityTableControls(this.dom);
        localizeActivityTableControls(editorHost);
        this.controlsObserver = new MutationObserver((records) => {
            const targets = new Set<HTMLElement>([this.dom, editorHost]);
            for (const record of records) {
                if (record.target instanceof HTMLElement) targets.add(record.target);
                record.addedNodes.forEach((node) => {
                    if (node instanceof HTMLElement) targets.add(node);
                });
            }
            targets.forEach(localizeActivityTableControls);
        });
        this.controlsObserver.observe(editorHost, {
            attributes: true,
            attributeFilter: ['aria-label', 'title'],
            childList: true,
            subtree: true,
        });
    }

    private getCurrentTablePos() {
        const pos = this.view.posAtDOM(this.table, 0);
        const $pos = this.view.state.doc.resolve(pos);
        for (let depth = $pos.depth; depth > 0; depth -= 1) {
            if ($pos.node(depth).type.name === 'table') return $pos.before(depth);
        }
        return pos;
    }

    private deleteCurrentTable() {
        if (!this.view.editable) return;

        const from = this.getCurrentTablePos();
        const tableNode = this.view.state.doc.nodeAt(from);
        if (!tableNode || tableNode.type.name !== 'table') return;

        let tr = this.view.state.tr.delete(from, from + tableNode.nodeSize);
        if (tr.doc.childCount === 0) {
            const paragraph = this.view.state.schema.nodes.paragraph?.createAndFill();
            if (paragraph) tr = tr.insert(0, paragraph);
        }

        const cursorPos = Math.min(from, tr.doc.content.size);
        tr.setSelection(TextSelection.near(tr.doc.resolve(cursorPos), -1));
        this.view.dispatch(tr.scrollIntoView());
        this.view.focus();
    }

    override destroy() {
        this.controlsObserver.disconnect();
        super.destroy();
    }
}
