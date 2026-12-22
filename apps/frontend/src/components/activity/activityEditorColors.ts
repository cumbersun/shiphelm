import type { Editor } from '@domternal/core';
import { parseActivityColorHref, type ActivityColorAttrs } from './activityColorMarkdown';

/**
 * Turns reserved activity-color Markdown links back into `textStyle` marks.
 * Mirrors {@link hydrateActivityMentions}: `setMarkdownContent` first parses
 * the reserved link as an ordinary `link` mark, then we swap it for the
 * structured color mark in one transaction.
 */
export function hydrateActivityColors(editor: Editor): boolean {
    const textStyleType = editor.schema.marks.textStyle;
    const linkType = editor.schema.marks.link;
    if (!textStyleType || !linkType) return false;

    const replacements: Array<{ from: number; to: number; attrs: ActivityColorAttrs }> = [];
    editor.state.doc.descendants((node, pos) => {
        if (!node.isText || node.marks.length === 0) return;
        const link = node.marks.find((mark) => mark.type === linkType);
        const href = typeof link?.attrs.href === 'string' ? link.attrs.href : '';
        const attrs = parseActivityColorHref(href);
        if (!attrs) return;
        replacements.push({ from: pos, to: pos + node.nodeSize, attrs });
    });
    if (replacements.length === 0) return false;

    let tr = editor.state.tr;
    for (const replacement of replacements) {
        tr = tr.removeMark(replacement.from, replacement.to, linkType);
        tr = tr.addMark(
            replacement.from,
            replacement.to,
            textStyleType.create({
                color: replacement.attrs.color ?? null,
                colorToken: replacement.attrs.colorToken ?? null,
                backgroundColor: replacement.attrs.backgroundColor ?? null,
                backgroundColorToken: replacement.attrs.backgroundColorToken ?? null,
            }),
        );
    }
    editor.view.dispatch(tr);
    return true;
}
