import type { Editor } from '@domternal/core';
import { parseActivityMentionHref } from './activityMentionMarkdown';

/** Turns reserved mention Markdown links back into structured mention nodes. */
export function hydrateActivityMentions(editor: Editor) {
    const mentionType = editor.schema.nodes.mention;
    if (!mentionType) return false;

    const replacements: Array<{ from: number; to: number; id: string; label: string }> = [];
    editor.state.doc.descendants((node, pos) => {
        if (!node.isText || node.marks.length === 0) return;
        const link = node.marks.find((mark) => mark.type.name === 'link');
        const href = typeof link?.attrs.href === 'string' ? link.attrs.href : '';
        const id = parseActivityMentionHref(href);
        if (!id) return;
        replacements.push({
            from: pos,
            to: pos + node.nodeSize,
            id,
            label: (node.text ?? '').replace(/^@/, ''),
        });
    });
    if (replacements.length === 0) return false;

    let tr = editor.state.tr;
    for (const replacement of replacements.reverse()) {
        tr = tr.replaceWith(
            replacement.from,
            replacement.to,
            mentionType.create({
                id: replacement.id,
                label: replacement.label,
                type: 'user',
            }),
        );
    }
    editor.view.dispatch(tr);
    return true;
}
