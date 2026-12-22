import { Extension } from '@domternal/core';
import type { Node as PMNode } from '@domternal/pm/model';
import { Plugin, PluginKey } from '@domternal/pm/state';
import { Decoration, DecorationSet } from '@domternal/pm/view';

export type CodeTokenType = 'comment' | 'string' | 'keyword' | 'boolean' | 'number' | 'type' | 'function';

export type CodeToken = {
    from: number;
    to: number;
    type: CodeTokenType;
};

// High-performance single-pass tokenizer for real-time editor syntax highlighting
const CODE_TOKEN_REGEX = /(\/\/[^\n]*|\/\*[\s\S]*?\*\/|#[^\n]*)|("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|`(?:\\.|[^`\\])*`)|(\b(?:const|let|var|function|return|if|else|for|while|import|export|from|class|interface|type|async|await|def|package|func|struct|SELECT|FROM|WHERE|INSERT|UPDATE|DELETE|JOIN|GROUP|ORDER|BY|switch|case|break|continue|try|catch|finally|throw|new|this|typeof|instanceof|yield|default)\b)|(\b(?:true|false|null|undefined|nil|None|NaN|Infinity)\b)|(\b0x[0-9a-fA-F]+\b|\b\d+(?:\.\d+)?\b)|(\b[A-Z][a-zA-Z0-9_$]*\b)|(\b[a-zA-Z_$][a-zA-Z0-9_$]*(?=\s*\())/g;

export function tokenizeCode(code: string): CodeToken[] {
    const tokens: CodeToken[] = [];
    CODE_TOKEN_REGEX.lastIndex = 0;
    let match: RegExpExecArray | null = CODE_TOKEN_REGEX.exec(code);

    while (match !== null) {
        const text = match[0];
        const from = match.index;
        const to = from + text.length;

        let type: CodeTokenType = 'keyword';
        if (match[1]) type = 'comment';
        else if (match[2]) type = 'string';
        else if (match[3]) type = 'keyword';
        else if (match[4]) type = 'boolean';
        else if (match[5]) type = 'number';
        else if (match[6]) type = 'type';
        else if (match[7]) type = 'function';

        tokens.push({ from, to, type });
        match = CODE_TOKEN_REGEX.exec(code);
    }
    return tokens;
}

export function findCodeBlockDecorations(doc: PMNode): DecorationSet {
    const decorations: Decoration[] = [];
    doc.descendants((node, pos) => {
        if (node.type.name !== 'codeBlock') return;
        const code = node.textContent;
        if (!code) return;
        const tokens = tokenizeCode(code);
        for (const token of tokens) {
            decorations.push(
                Decoration.inline(pos + 1 + token.from, pos + 1 + token.to, {
                    class: `dm-code-token dm-code-token--${token.type}`,
                }),
            );
        }
    });
    return DecorationSet.create(doc, decorations);
}

export const codeHighlightPluginKey = new PluginKey<DecorationSet>('activityCodeHighlight');

export function createCodeHighlightPlugin(): Plugin<DecorationSet> {
    return new Plugin<DecorationSet>({
        key: codeHighlightPluginKey,
        state: {
            init(_, { doc }) {
                return findCodeBlockDecorations(doc);
            },
            apply(tr, oldSet) {
                if (!tr.docChanged) return oldSet;
                return findCodeBlockDecorations(tr.doc);
            },
        },
        props: {
            decorations(state) {
                return this.getState(state);
            },
        },
    });
}

export const ActivityCodeHighlight = Extension.create({
    name: 'activityCodeHighlight',
    addProseMirrorPlugins() {
        return [createCodeHighlightPlugin()];
    },
});
