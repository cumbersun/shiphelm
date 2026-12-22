import { nodesCtx } from '@milkdown/core';
import type { MilkdownPlugin } from '@milkdown/ctx';

/** Keep list spread boolean at the Milkdown 7.21.2 / ProseMirror 1.25.12 boundary. */
export const milkdownListSpread: MilkdownPlugin = (ctx) => () => {
    // Adapt the registered schemas, including GFM's task-item extension, before Milkdown builds the parser.
    ctx.update(nodesCtx, (nodes) => nodes.map(([name, schema]) => {
        const item = name === 'list_item';
        const ordered = name === 'ordered_list';
        if (!item && !ordered && name !== 'bullet_list') return [name, schema];

        return [name, {
            ...schema,
            parseDOM: schema.parseDOM?.map((rule) => {
                if (!('tag' in rule) || !rule.getAttrs) return rule;
                const getAttrs = rule.getAttrs;
                return {
                    ...rule,
                    getAttrs: (dom: HTMLElement) => {
                        const attrs = getAttrs(dom);
                        // The ordered-list and GFM task DOM readers return data-spread as a string.
                        return attrs && typeof attrs.spread === 'string'
                            ? { ...attrs, spread: attrs.spread === 'true' }
                            : attrs;
                    },
                };
            }),
            parseMarkdown: {
                ...schema.parseMarkdown,
                runner: (state, node, type) => {
                    const spread = node.spread ?? (item || ordered);
                    const attrs = item ? {
                        spread,
                        label: node.label == null ? '•' : `${node.label}.`,
                        listType: node.label == null ? 'bullet' : 'ordered',
                        checked: node.checked ?? null,
                    } : ordered ? { spread, order: node.start ?? 1 } : { spread };
                    state.openNode(type, attrs).next(node.children).closeNode();
                },
            },
            toMarkdown: {
                ...schema.toMarkdown,
                runner: (state, node) => {
                    const { spread, checked, order } = node.attrs;
                    // Only the ordered-list and checked-task serializers compare spread to the string 'true'.
                    if (ordered) {
                        state.openNode('list', undefined, { ordered: true, start: order, spread })
                            .next(node.content).closeNode();
                    } else if (item && checked != null) {
                        state.openNode('listItem', undefined, { checked, spread }).next(node.content).closeNode();
                    } else {
                        schema.toMarkdown.runner(state, node);
                    }
                },
            },
        }];
    }));
};
