import { describe, expect, it } from 'vitest';
import { extractFilesFromClipboard } from './extractFilesFromClipboard';

describe('extractFilesFromClipboard', () => {
    it('prefers clipboardData.files', () => {
        const file = new File(['png'], 'shot.png', { type: 'image/png' });
        const result = extractFilesFromClipboard({
            files: [file],
            items: [],
            types: ['Files'],
            getData: () => '',
        } as unknown as DataTransfer);
        expect(result).toEqual([file]);
    });

    it('falls back to file items when files list is empty', () => {
        const file = new File(['png'], 'shot.png', { type: 'image/png' });
        const result = extractFilesFromClipboard({
            files: [],
            items: [{ kind: 'file', type: 'image/png', getAsFile: () => file }],
            types: ['Files'],
            getData: () => '',
        } as unknown as DataTransfer);
        expect(result).toEqual([file]);
    });

    it('returns empty array for text-only clipboard', () => {
        const result = extractFilesFromClipboard({
            files: [],
            items: [{ kind: 'string', type: 'text/plain', getAsFile: () => null }],
            types: ['text/plain'],
            getData: (type: string) => (type === 'text/plain' ? 'hello' : ''),
        } as unknown as DataTransfer);
        expect(result).toEqual([]);
    });
});
