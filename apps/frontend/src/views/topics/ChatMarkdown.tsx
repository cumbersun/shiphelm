import { memo, useMemo, type CSSProperties } from 'react';
import ReactMarkdown, { type Components } from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { MarkdownCodeBlock } from './MarkdownCodeBlock';

type HastNode = { type: string; tagName?: string; value?: string; properties?: Record<string, unknown>; children?: HastNode[] };

// rehype 插件工厂：把正文里 @<显示名> 的提及包成 <span class="topic-mention">，渲染成类似行内代码的高亮 chip。
// 跳过 code/pre/a 子树，避免破坏代码块与链接；@后紧跟文字（中文无空格）也只高亮名字本身。
function makeRehypeMentions(names: string[]) {
    const valid = [...new Set(names.filter((n) => n && n.trim()))].sort((a, b) => b.length - a.length);
    const escaped = valid.map((n) => n.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'));
    const re = new RegExp(`@(?:${escaped.join('|')})`, 'g');
    const SKIP = new Set(['code', 'pre', 'a']);
    const split = (value: string): HastNode[] => {
        const nodes: HastNode[] = [];
        let last = 0;
        re.lastIndex = 0;
        let m: RegExpExecArray | null;
        while ((m = re.exec(value)) !== null) {
            if (m.index > last) nodes.push({ type: 'text', value: value.slice(last, m.index) });
            nodes.push({ type: 'element', tagName: 'span', properties: { className: ['topic-mention'] }, children: [{ type: 'text', value: m[0] }] });
            last = m.index + m[0].length;
        }
        if (nodes.length === 0) return [{ type: 'text', value }];
        if (last < value.length) nodes.push({ type: 'text', value: value.slice(last) });
        return nodes;
    };
    const walk = (node: HastNode) => {
        if (!node || !Array.isArray(node.children)) return;
        const next: HastNode[] = [];
        for (const child of node.children) {
            if (child.type === 'element' && SKIP.has(child.tagName ?? '')) {
                next.push(child);
            } else if (child.type === 'element') {
                walk(child);
                next.push(child);
            } else if (child.type === 'text' && typeof child.value === 'string' && child.value.includes('@')) {
                next.push(...split(child.value));
            } else {
                next.push(child);
            }
        }
        node.children = next;
    };
    return () => (tree: HastNode) => walk(tree);
}

// 聊天 Markdown（移植 Pilot Markdown.tsx）：remark-gfm + 代码块走 shiki MarkdownCodeBlock；
// 其余元素样式由 .agent-markdown / .agent-markdown-chat（index.css）控制，字号用 em 相对缩放。
const COMPONENTS: Components = {
    code({ className, children, ...props }) {
        const content = String(children ?? '');
        const match = /language-([\w-]+)/.exec(className ?? '');
        const isBlock = content.includes('\n') || Boolean(match);
        if (!isBlock) {
            return <code className={className} {...props}>{children}</code>;
        }
        return <MarkdownCodeBlock code={content} lang={match?.[1]} />;
    },
    // 去掉外层 <pre>，由 MarkdownCodeBlock 自己渲染容器
    pre({ children }) {
        return <>{children}</>;
    },
    // 链接新窗口打开
    a({ children, href }) {
        return <a href={href} target="_blank" rel="noreferrer noopener">{children}</a>;
    },
};

function ChatMarkdownInner({ content, style, className, mentionNames }: { content: string; style?: CSSProperties; className?: string; mentionNames?: string[] }) {
    // 提及名列表存在时挂上 rehype 插件，把 @角色/用户 高亮成 chip；为空则不挂，零开销。
    const rehypePlugins = useMemo(() => (mentionNames && mentionNames.length > 0 ? [makeRehypeMentions(mentionNames)] : []), [mentionNames]);
    return (
        <div className={`agent-markdown agent-markdown-chat ${className ?? ''}`} style={style}>
            <ReactMarkdown remarkPlugins={[remarkGfm]} rehypePlugins={rehypePlugins} components={COMPONENTS}>{content}</ReactMarkdown>
        </div>
    );
}

// memo：流式父级频繁重渲时，内容不变则跳过整棵 markdown 重建。
export const ChatMarkdown = memo(ChatMarkdownInner);
