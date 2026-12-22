import { describe, expect, it } from 'vitest';
import {
    hasBlockingCommandPaletteDialog,
    isCommandPaletteShortcut,
} from './commandPaletteShortcut';

describe('command palette shortcut guard', () => {
    it('keeps the shortcut macOS-only', () => {
        expect(isCommandPaletteShortcut(new KeyboardEvent('keydown', { key: 'k', metaKey: true }))).toBe(true);
        expect(isCommandPaletteShortcut(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true }))).toBe(false);
    });

    it('blocks opening while an explicit blocking confirmation is visible', () => {
        const confirmation = document.createElement('div');
        confirmation.dataset.commandPaletteBlocking = 'true';
        document.body.appendChild(confirmation);

        expect(hasBlockingCommandPaletteDialog(document)).toBe(true);

        confirmation.remove();
        expect(hasBlockingCommandPaletteDialog(document)).toBe(false);
    });
});
