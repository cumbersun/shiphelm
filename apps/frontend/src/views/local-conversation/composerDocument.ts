import { Schema, type Node as DocumentNode } from '@domternal/pm/model';
import type { HubItem } from './RequestContextPicker';

export const composerSchema = new Schema({ nodes: {
    doc: { content: 'inline*' },
    text: { group: 'inline' },
    skill: {
        inline: true, group: 'inline', atom: true, selectable: true,
        attrs: { item: {} },
        // Clipboard HTML must not create trusted resource selections.
        toDOM: (node) => ['span', { class: 'cli-inline-skill', contenteditable: 'false', 'data-skill-id': node.attrs.item.id, 'aria-label': `Skill ${node.attrs.item.displayName || node.attrs.item.name}` },
            ['http://www.w3.org/2000/svg svg', { class: 'cli-inline-skill-icon', 'aria-hidden': 'true', viewBox: '0 0 24 24', fill: 'none', stroke: 'currentColor', 'stroke-width': '1.8', 'stroke-linejoin': 'round' }, ['http://www.w3.org/2000/svg path', { d: 'm12 3 9 5v9l-9 5-9-5V8Zm-9 5 9 5 9-5m-9 5v9' }]], node.attrs.item.displayName || node.attrs.item.name],
        leafText: () => '',
    },
} });

export function readComposerDocument(doc: DocumentNode) {
    let text = '';
    const skills: HubItem[] = [];
    doc.forEach((node) => {
        if (node.isText) text += node.text;
        else if (node.type.name === 'skill') skills.push({ ...node.attrs.item, inlineOffset: text.length });
    });
    return { text, skills };
}

export function createComposerDocument(text: string, skills: HubItem[], fallbackOffset = 0) {
    const nodes: DocumentNode[] = [];
    let offset = 0;
    const positioned = skills.map((item) => ({ item, offset: Number.isFinite(item.inlineOffset) ? Math.min(text.length, Math.max(0, Math.floor(item.inlineOffset!))) : fallbackOffset })).sort((a, b) => a.offset - b.offset);
    for (const entry of positioned) {
        if (entry.offset > offset) nodes.push(composerSchema.text(text.slice(offset, entry.offset)));
        nodes.push(composerSchema.nodes.skill.create({ item: entry.item }));
        offset = entry.offset;
    }
    if (offset < text.length) nodes.push(composerSchema.text(text.slice(offset)));
    return composerSchema.nodes.doc.create(null, nodes);
}
