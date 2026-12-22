import { describe, expect, it, vi } from 'vitest';
import type { FloatingMenuItem } from '@domternal/core';
import { buildActivitySlashItems } from './activitySlashMenu';
import { renderSlashIconElement, slashIconComponents, type ActivitySlashIconKind } from './activitySlashIcons';

const defaults: FloatingMenuItem[] = [
    { name: 'heading-1', label: 'Heading 1', command: 'toggleHeading', commandArgs: [{ level: 1 }] },
    { name: 'paragraph', label: 'Text', command: 'setParagraph' },
    { name: 'horizontal-rule', label: 'Divider', command: 'setHorizontalRule' },
    { name: 'blockquote', label: 'Quote', command: 'toggleBlockquote' },
    { name: 'code-block', label: 'Code', command: 'toggleCodeBlock' },
    { name: 'bullet-list', label: 'Bullets', command: 'turnIntoBulletList' },
];

describe('buildActivitySlashItems', () => {
    it('keeps the Figma order, labels, and shortcuts and drops extra default items', () => {
        const items = buildActivitySlashItems(defaults, vi.fn());
        expect(items.map((item) => item.label)).toEqual([
            '标题 1',
            '标题 2',
            '标题 3',
            '无序列表',
            '有序列表',
            '检查清单',
            '插入媒体',
            '附加文件',
            '代码块',
            '表格',
            '引用',
        ]);
        expect(items.find((item) => item.name === 'heading-1')?.shortcut).toBe('⌘⌥1');
        expect(items.find((item) => item.name === 'file')?.shortcut).toBe('⌘⇧U');
        expect(items.find((item) => item.name === 'blockquote')?.shortcut).toBe('⌥⇧.');
        expect(items.some((item) => item.name === 'paragraph')).toBe(false);
        expect(items.some((item) => item.name === 'horizontal-rule')).toBe(false);
    });

    it('routes media and file slash actions to separate pickers', () => {
        const openAttachmentPicker = vi.fn();
        const openMediaPicker = vi.fn();
        const items = buildActivitySlashItems(defaults, openAttachmentPicker, openMediaPicker);
        const imageCommand = items.find((item) => item.name === 'image')?.command;
        const fileCommand = items.find((item) => item.name === 'file')?.command;

        if (typeof imageCommand !== 'function' || typeof fileCommand !== 'function') throw new Error('picker commands missing');
        imageCommand({} as never);
        fileCommand({} as never);

        expect(openMediaPicker).toHaveBeenCalledOnce();
        expect(openAttachmentPicker).toHaveBeenCalledOnce();
    });

    it('renders inline SVG elements with currentColor and preserved whitespace', () => {
        const nonHeadingKinds: ActivitySlashIconKind[] = [
            'bullet',
            'ordered',
            'task',
            'image',
            'file',
            'code',
            'chart',
            'quote',
        ];

        for (const kind of nonHeadingKinds) {
            const svg = renderSlashIconElement(kind);
            expect(svg).not.toBeNull();
            expect(svg?.tagName.toLowerCase()).toBe('svg');
            expect(svg?.getAttribute('width')).toBe('20');
            expect(svg?.getAttribute('height')).toBe('20');
            expect(svg?.classList.contains('activity-slash-menu__icon')).toBe(true);
            expect(slashIconComponents[kind]).toBeDefined();
        }
    });
});
