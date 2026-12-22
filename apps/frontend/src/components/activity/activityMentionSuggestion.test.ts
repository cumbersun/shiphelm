import { afterEach, describe, expect, it, vi } from 'vitest';
import type { MentionItem, MentionSuggestionProps } from '@domternal/extension-mention';
import { createActivityMentionSuggestionRenderer } from './activityMentionSuggestion';

vi.mock('@domternal/core', async (importOriginal) => ({
    ...await importOriginal<typeof import('@domternal/core')>(),
    positionFloating: vi.fn(() => () => undefined),
}));

function suggestionProps(items: MentionItem[]): MentionSuggestionProps {
    return {
        query: '',
        range: { from: 1, to: 2 },
        items,
        command: vi.fn(),
        clientRect: () => new DOMRect(20, 400, 0, 18),
        element: document.createElement('div'),
    };
}

describe('createActivityMentionSuggestionRenderer', () => {
    afterEach(() => {
        document.querySelectorAll('.activity-mention-suggestion').forEach((node) => node.remove());
    });

    it('renders every match so the list can scroll past the first eight rows', () => {
        const items = Array.from({ length: 12 }, (_, index) => ({
            id: `user-${index}`,
            label: `User ${index}`,
        }));
        const renderer = createActivityMentionSuggestionRenderer()();
        renderer.onStart(suggestionProps(items));

        const panel = document.querySelector('.activity-mention-suggestion') as HTMLElement | null;
        expect(panel).not.toBeNull();
        expect(panel?.getAttribute('role')).toBe('listbox');
        expect(panel?.querySelectorAll('[role="option"]')).toHaveLength(12);
        expect(panel?.classList.contains('dm-mention-suggestion')).toBe(true);
    });

    it('mounts the picker inside its drawer so option clicks are not treated as outside clicks', () => {
        const drawer = document.createElement('div');
        drawer.dataset.rightDrawerContent = '';
        const editor = document.createElement('div');
        drawer.append(editor);
        document.body.append(drawer);
        const props = {
            ...suggestionProps([{ id: 'user-me', label: '当前用户' }]),
            element: editor,
        };
        const renderer = createActivityMentionSuggestionRenderer()();

        renderer.onStart(props);

        const panel = document.querySelector('.activity-mention-suggestion');
        expect(drawer.contains(panel)).toBe(true);
        (panel?.querySelector('[role="option"]') as HTMLButtonElement | null)?.click();
        expect(props.command).toHaveBeenCalledWith({ id: 'user-me', label: '当前用户' });
        renderer.onExit();
        drawer.remove();
    });

    it('does not select a mention while an IME composition is being confirmed', () => {
        const props = suggestionProps([{ id: 'user-1', label: '张三' }]);
        const renderer = createActivityMentionSuggestionRenderer()();
        renderer.onStart(props);

        const handled = renderer.onKeyDown(new KeyboardEvent('keydown', { key: 'Enter', isComposing: true }));

        expect(handled).toBe(false);
        expect(props.command).not.toHaveBeenCalled();
    });

    it('still selects the highlighted mention on a non-composing Enter', () => {
        const props = suggestionProps([{ id: 'user-1', label: '张三' }]);
        const renderer = createActivityMentionSuggestionRenderer()();
        renderer.onStart(props);

        const handled = renderer.onKeyDown(new KeyboardEvent('keydown', { key: 'Enter' }));

        expect(handled).toBe(true);
        expect(props.command).toHaveBeenCalledWith({ id: 'user-1', label: '张三' });
    });

    it('renders a divider under Abee when other candidates follow', () => {
        const renderer = createActivityMentionSuggestionRenderer()();
        renderer.onStart(suggestionProps([
            { id: 'abee', label: 'Abee' },
            { id: 'user-1', label: 'Mikin-UI' },
            { id: 'user-2', label: 'Alen-QC' },
        ]));

        const panel = document.querySelector('.activity-mention-suggestion') as HTMLElement | null;
        const divider = panel?.querySelector('.activity-mention-suggestion__abee-divider');
        expect(divider).not.toBeNull();
        expect(divider?.previousElementSibling?.textContent).toContain('Abee');
        expect(panel?.querySelectorAll('[role="option"]')).toHaveLength(3);
    });

    it('does not render an Abee divider when Abee is the only match', () => {
        const renderer = createActivityMentionSuggestionRenderer()();
        renderer.onStart(suggestionProps([{ id: 'abee', label: 'Abee' }]));

        expect(document.querySelector('.activity-mention-suggestion__abee-divider')).toBeNull();
    });

    it('renders disabled Abee at the top and skips it on Enter', () => {
        const props = suggestionProps([
            { id: 'abee', label: 'Abee', disabled: true },
            { id: 'user-1', label: 'Mikin-UI' },
        ]);
        const renderer = createActivityMentionSuggestionRenderer()();
        renderer.onStart(props);

        const panel = document.querySelector('.activity-mention-suggestion') as HTMLElement | null;
        const abeeOption = panel?.querySelector('[role="option"]') as HTMLButtonElement | null;
        expect(abeeOption?.classList.contains('dm-mention-suggestion-item--disabled')).toBe(true);
        expect(abeeOption?.disabled).toBe(true);

        const handled = renderer.onKeyDown(new KeyboardEvent('keydown', { key: 'Enter' }));
        expect(handled).toBe(true);
        expect(props.command).toHaveBeenCalledWith({ id: 'user-1', label: 'Mikin-UI' });
    });
});
