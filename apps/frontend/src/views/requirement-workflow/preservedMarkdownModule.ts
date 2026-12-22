import { Boot, type IModuleConf, type SlateElement } from '@wangeditor/editor';
import { sanitizeRichTextHtml } from '@/components/richTextHtml';
import { preservedMarkdownHtml, preservedMarkdownSource, preservedMarkdownType } from './preservedMarkdown';

type PreservedElement = SlateElement & { type: string; source: string };
type VNode = ReturnType<NonNullable<IModuleConf['renderElems']>[number]['renderElem']>;
const vnode = (sel: string, data: VNode['data'], children?: VNode[], text?: string): VNode => ({ sel, data, children, text, elm: undefined, key: undefined });
const module: Partial<IModuleConf> = {
    editorPlugin: editor => {
        const isVoid = editor.isVoid;
        editor.isVoid = element => (element as PreservedElement).type === preservedMarkdownType || isVoid(element);
        return editor;
    },
    renderElems: [{
        type: preservedMarkdownType,
        renderElem: element => {
            const { source } = element as PreservedElement;
            const html = /^\s*</.test(source);
            return vnode('div', { attrs: { contenteditable: 'false' }, style: { border: '1px solid var(--app-border)', padding: '12px', borderRadius: '8px' } }, [
                vnode('div', { style: { fontSize: '12px', color: 'var(--app-text-secondary)' } }, undefined, '原文保留块 · 保存时保留原始格式'),
                html ? vnode('div', { props: { innerHTML: sanitizeRichTextHtml(source) } }) : vnode('pre', { style: { whiteSpace: 'pre-wrap' } }, undefined, source),
            ]);
        },
    }],
    elemsToHtml: [{ type: preservedMarkdownType, elemToHtml: element => preservedMarkdownHtml((element as PreservedElement).source) }],
    parseElemsHtml: [{ selector: `div[data-w-e-type="${preservedMarkdownType}"]`, parseElemHtml: element => ({ type: preservedMarkdownType, source: preservedMarkdownSource(element), children: [{ text: '' }] }) }],
};
const flag = '__workflowPreservedMarkdownRegistered__';
const scope = globalThis as Record<string, unknown>;
if (!scope[flag]) { Boot.registerModule(module); scope[flag] = true; }
