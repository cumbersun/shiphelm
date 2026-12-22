import rehypeStringify from 'rehype-stringify';
import remarkGfm from 'remark-gfm';
import remarkParse from 'remark-parse';
import remarkRehype from 'remark-rehype';
import { unified } from 'unified';

/**
 * 粘贴纯文本时，判断这段文本是不是 markdown。
 *
 * 只认块级结构，不认 `**粗体**`、`` `code` `` 这类行内语法——普通中文里出现
 * 星号和反引号太常见，只靠行内语法判定会把正常文字整段转掉。
 */
const MARKDOWN_BLOCK_PATTERNS = [
    /^ {0,3}#{1,6} \S/m,              // 标题
    /^ {0,3}[-*+] \S/m,               // 无序列表
    /^ {0,3}\d+\. \S/m,               // 有序列表
    /^ {0,3}> /m,                     // 引用
    /^ {0,3}```/m,                    // 代码块
    /^ {0,3}!\[[^\]]*\]\([^)]+\)/m,   // 图片
];

/** GFM 表格要同时有单元格行和表头分隔行，只有一行 `---` 不算 */
const TABLE_ROW = /^ {0,3}\|.*\|/m;
const TABLE_DELIMITER = /^ {0,3}\|?[ :|-]*-{3,}[ :|-]*\|?\s*$/m;

export function looksLikeMarkdown(text: string): boolean {
    if (!text.trim()) return false;
    if (MARKDOWN_BLOCK_PATTERNS.some((re) => re.test(text))) return true;
    return TABLE_ROW.test(text) && TABLE_DELIMITER.test(text);
}

interface HastNode {
    type: string;
    tagName?: string;
    children?: HastNode[];
}

/**
 * 把标准 HTML 收敛到 WangEditor 认得的节点上：
 * - h6 降级成 h5：编辑器只有 header1~header5，h6 会被整段丢掉
 * - 去掉 GFM 任务列表的 <input>：编辑器的 todo 是自有节点结构，
 *   插入 <input> 不会变成待办项，反而会把同一行的文字一起吃掉
 */
function normalizeForWangEditor() {
    const walk = (node: HastNode) => {
        if (!node.children) return;
        node.children = node.children.filter(
            (child) => !(child.type === 'element' && child.tagName === 'input'),
        );
        for (const child of node.children) {
            if (child.type === 'element' && child.tagName === 'h6') child.tagName = 'h5';
            walk(child);
        }
    };
    return (tree: unknown) => {
        walk(tree as HastNode);
    };
}

const processor = unified()
    .use(remarkParse)
    .use(remarkGfm)
    .use(remarkRehype)
    .use(normalizeForWangEditor)
    .use(rehypeStringify);

/**
 * markdown → 可直接交给 editor.dangerouslyInsertHtml 的 HTML。
 * 调用方仍要过一遍 sanitizeRichTextHtml：这里只做结构归一，不负责净化。
 */
export function markdownToEditorHtml(markdown: string): string {
    return String(processor.processSync(markdown));
}
