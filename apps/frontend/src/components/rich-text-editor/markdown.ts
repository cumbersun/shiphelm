import { unified } from 'unified';
import remarkParse from 'remark-parse';
import remarkGfm from 'remark-gfm';
import remarkRehype from 'remark-rehype';
import rehypeStringify from 'rehype-stringify';

const processor = unified().use(remarkParse).use(remarkGfm).use(remarkRehype).use(rehypeStringify);
export function pastedMarkdownHtml(text: string): string | null {
    if (!/^ {0,3}(#{1,6} |[-*+] |\d+\. |> |```|!\[)/m.test(text) && !(/^\|.+\|/m.test(text) && /^\|?[ :|-]*-{3,}[ :|-]*\|?\s*$/m.test(text))) return null;
    return String(processor.processSync(text));
}

type MdNode = { type: string; value?: string; children?: MdNode[] };
const parser = unified().use(remarkParse).use(remarkGfm);
// 编辑器读写 Markdown 时会改写或丢失的语法；<br> 会转成硬换行，可安全编辑。
const UNSUPPORTED: Record<string, string> = {
    html: 'HTML', footnoteReference: '脚注', footnoteDefinition: '脚注',
    definition: '引用式链接', linkReference: '引用式链接', imageReference: '引用式链接',
};
/** 返回文档中编辑器无法原样保存的语法名称；为空表示可以在线编辑。 */
export function findUnsupportedMarkdown(markdown: string): string[] {
    const found = new Set<string>();
    if (/^---\r?\n[\s\S]*?\r?\n---\s*(\r?\n|$)/.test(markdown) || /^\+\+\+\r?\n/.test(markdown)) found.add('Front Matter');
    if (/^\s*\$\$/m.test(markdown)) found.add('公式');
    const walk = (node: MdNode) => {
        const label = UNSUPPORTED[node.type];
        if (label && !(node.type === 'html' && /^<br\s*\/?>$/i.test(node.value?.trim() ?? ''))) found.add(label);
        node.children?.forEach(walk);
    };
    walk(parser.parse(markdown) as MdNode);
    return [...found];
}
