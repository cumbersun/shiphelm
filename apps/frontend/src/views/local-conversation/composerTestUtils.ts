import { beforeEach } from 'vitest';
import { act, fireEvent } from '@testing-library/react';

// Exercise the browser DOM-edit boundary; ProseMirror observes the mutation.
export async function editComposer(input: HTMLElement, text: string) {
    await act(async () => {
        input.focus();
        input.textContent = text;
        const selection = window.getSelection()!;
        const range = document.createRange(); range.selectNodeContents(input); range.collapse(false);
        selection.removeAllRanges(); selection.addRange(range);
        fireEvent.input(input, { inputType: 'insertText', data: text });
        await new Promise((resolve) => setTimeout(resolve, 0));
    });
}

beforeEach(() => {
    // jsdom has no layout; only supply geometry at the DOM boundary.
    if (!Range.prototype.getClientRects) Object.defineProperty(Range.prototype, 'getClientRects', { configurable: true, value: () => [] });
    if (!Range.prototype.getBoundingClientRect) Object.defineProperty(Range.prototype, 'getBoundingClientRect', { configurable: true, value: () => new DOMRect() });
});

export async function appendComposerText(input: HTMLElement, text: string) {
    await act(async () => {
        input.focus();
        input.append(document.createTextNode(text));
        const range = document.createRange(); range.selectNodeContents(input); range.collapse(false);
        window.getSelection()!.removeAllRanges(); window.getSelection()!.addRange(range);
        fireEvent.input(input, { inputType: 'insertText', data: text });
        await new Promise((resolve) => setTimeout(resolve, 0));
    });
}
