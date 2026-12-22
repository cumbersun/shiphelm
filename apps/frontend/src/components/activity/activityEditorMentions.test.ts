import { describe, expect, it, vi } from 'vitest';
import type { Editor } from '@domternal/core';
import { hydrateActivityMentions } from './activityEditorMentions';
import { createActivityMentionHref } from './activityMentionMarkdown';

describe('hydrateActivityMentions', () => {
    it('replaces reserved mention links with mention nodes from the end of the document', () => {
        const replaceWith = vi.fn().mockReturnThis();
        const dispatch = vi.fn();
        const mentionType = {
            create: vi.fn((attrs: { id: string; label: string; type: string }) => ({ type: 'mention', attrs })),
        };
        const editor = {
            schema: { nodes: { mention: mentionType } },
            state: {
                tr: { replaceWith },
                doc: {
                    descendants(visitor: (node: {
                        isText: boolean;
                        marks: Array<{ type: { name: string }; attrs: { href?: string } }>;
                        text?: string;
                        nodeSize: number;
                    }, pos: number) => void) {
                        visitor({
                            isText: true,
                            marks: [{ type: { name: 'link' }, attrs: { href: createActivityMentionHref('user-1') } }],
                            text: '@Alice',
                            nodeSize: 6,
                        }, 1);
                        visitor({
                            isText: true,
                            marks: [{ type: { name: 'link' }, attrs: { href: 'https://example.com' } }],
                            text: 'site',
                            nodeSize: 4,
                        }, 8);
                    },
                },
            },
            view: { dispatch },
        } as unknown as Editor;

        expect(hydrateActivityMentions(editor)).toBe(true);
        expect(mentionType.create).toHaveBeenCalledWith({
            id: 'user-1',
            label: 'Alice',
            type: 'user',
        });
        expect(replaceWith).toHaveBeenCalledWith(1, 7, {
            type: 'mention',
            attrs: { id: 'user-1', label: 'Alice', type: 'user' },
        });
        expect(dispatch).toHaveBeenCalledOnce();
    });

    it('does nothing when the document has no reserved mention links', () => {
        const dispatch = vi.fn();
        const editor = {
            schema: { nodes: { mention: { create: vi.fn() } } },
            state: {
                tr: { replaceWith: vi.fn() },
                doc: {
                    descendants(visitor: (node: {
                        isText: boolean;
                        marks: Array<{ type: { name: string }; attrs: { href?: string } }>;
                        nodeSize: number;
                    }, pos: number) => void) {
                        visitor({
                            isText: true,
                            marks: [{ type: { name: 'link' }, attrs: { href: 'https://example.com' } }],
                            nodeSize: 4,
                        }, 1);
                    },
                },
            },
            view: { dispatch },
        } as unknown as Editor;

        expect(hydrateActivityMentions(editor)).toBe(false);
        expect(dispatch).not.toHaveBeenCalled();
    });
});
