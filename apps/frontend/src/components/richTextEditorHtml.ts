const CELL_TAGS = new Set(['TD', 'TH']);
const CELL_BLOCK_TAGS = new Set([
    'P', 'DIV', 'TABLE', 'THEAD', 'TBODY', 'TFOOT', 'TR', 'TD', 'TH',
    'UL', 'OL', 'LI', 'H1', 'H2', 'H3', 'H4', 'H5', 'BLOCKQUOTE', 'PRE',
]);

/** WangEditor cells hold inline content only; block children are dropped, so flatten them with line breaks. */
function flattenCellBlocks(parent: Element): boolean {
    let changed = false;
    for (const child of Array.from(parent.children)) {
        if (!CELL_BLOCK_TAGS.has(child.tagName)) continue;
        flattenCellBlocks(child);
        const previous = child.previousSibling;
        if (previous && !(previous instanceof Element && previous.tagName === 'BR')) {
            child.before(document.createElement('br'));
        }
        child.replaceWith(...Array.from(child.childNodes));
        changed = true;
    }
    return changed;
}

const VOID_TAGS = new Set(['AREA', 'BR', 'COL', 'EMBED', 'HR', 'IMG', 'INPUT', 'SOURCE', 'TRACK', 'WBR']);
const WRAPPED_CELL = '#wrapped-cell';

/**
 * Wrap elements sitting directly in <tr> into <td> before the HTML parser sees them.
 * The parser would otherwise foster-parent them out of the table and split it apart,
 * so this has to run on the string: once parsed, the original cell layout is gone.
 */
function wrapRowChildrenInCells(html: string): string {
    const stack: string[] = [];
    let output = '';
    let cursor = 0;
    for (const match of html.matchAll(/<(\/?)([a-zA-Z][\w-]*)(?:\s+[^\s"'>/=]+(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s"'>]+))?)*\s*(\/?)>/g)) {
        const [tag, closing, rawName, selfClosing] = match;
        const name = rawName.toUpperCase();
        output += html.slice(cursor, match.index);
        cursor = match.index + tag.length;
        if (closing) {
            const index = stack.lastIndexOf(name);
            if (index === -1) { output += tag; continue; }
            output += tag;
            stack.length = index;
            if (stack[stack.length - 1] === WRAPPED_CELL) { output += '</td>'; stack.pop(); }
            continue;
        }
        const insideRow = stack[stack.length - 1] === 'TR';
        const isVoid = VOID_TAGS.has(name) || Boolean(selfClosing);
        if (insideRow && !CELL_TAGS.has(name)) {
            if (isVoid) { output += `<td>${tag}</td>`; continue; }
            output += '<td>';
            stack.push(WRAPPED_CELL);
        }
        output += tag;
        if (!isVoid) stack.push(name);
    }
    return output + html.slice(cursor);
}

/** Rows whose children are not cells crash WangEditor's table normalization on load. */
function normalizeTables(root: DocumentFragment): boolean {
    let changed = false;
    for (const cell of Array.from(root.querySelectorAll('td, th'))) {
        if (flattenCellBlocks(cell)) changed = true;
    }
    return changed;
}

/** WangEditor treats images as inline Slate nodes, so root images need a block. */
export function normalizeRichTextEditorHtml(value?: string): string {
    if (!value) return '';
    if (!/<[a-z][\s\S]*>/i.test(value)) {
        const paragraph = document.createElement('p');
        paragraph.textContent = value;
        return paragraph.outerHTML;
    }
    const wrapped = /<tr[\s>]/i.test(value) ? wrapRowChildrenInCells(value) : value;
    const template = document.createElement('template');
    template.innerHTML = wrapped;
    let changed = wrapped !== value;
    if (normalizeTables(template.content)) changed = true;
    const images = Array.from(template.content.children).filter((node) => node.tagName === 'IMG');
    for (const image of images) {
        const paragraph = document.createElement('p');
        image.replaceWith(paragraph);
        paragraph.appendChild(image);
        changed = true;
    }
    return changed ? template.innerHTML : value;
}
