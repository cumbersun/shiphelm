import { describe, expect, it } from 'vitest';
import {
    BUG_ATTACHMENT_ACCEPT,
    BUG_ATTACHMENT_FORMAT_HINT,
    BUG_ATTACHMENT_MAX_BYTES,
    getBugAttachmentKind,
    validateBugAttachmentFile,
} from './bugAttachmentRules';

function makeFile(name: string, type = '', size = 1024): File {
    const file = new File(['x'], name, { type });
    Object.defineProperty(file, 'size', { value: size });
    return file;
}

describe('validateBugAttachmentFile', () => {
    it('accepts image, mp4, mov, txt, md and archives', () => {
        for (const file of [
            makeFile('a.png', 'image/png'),
            makeFile('a.mp4', 'video/mp4'),
            makeFile('a.mov', 'video/quicktime'),
            makeFile('a.MOV', ''),
            makeFile('a.txt', 'text/plain'),
            makeFile('a.md', ''),
            makeFile('a.zip', 'application/zip'),
            makeFile('a.rar', ''),
            makeFile('a.7z', 'application/octet-stream'),
        ]) {
            expect(validateBugAttachmentFile(file), file.name).toBeNull();
        }
    });

    it('rejects unsupported formats with a format hint', () => {
        expect(validateBugAttachmentFile(makeFile('a.exe', 'application/octet-stream'))).toBe(`「a.exe」格式不支持，仅支持${BUG_ATTACHMENT_FORMAT_HINT}`);
        expect(validateBugAttachmentFile(makeFile('a.avi', 'video/x-msvideo'))).not.toBeNull();
    });

    it('rejects files over 50MB before any upload request', () => {
        expect(BUG_ATTACHMENT_MAX_BYTES).toBe(50 * 1024 * 1024);
        expect(validateBugAttachmentFile(makeFile('a.zip', 'application/zip', BUG_ATTACHMENT_MAX_BYTES))).toBeNull();
        expect(validateBugAttachmentFile(makeFile('a.zip', 'application/zip', BUG_ATTACHMENT_MAX_BYTES + 1))).toBe('「a.zip」超过 50MB，请重新上传');
    });

    it('accept attribute covers mov and archives', () => {
        for (const token of ['.mov', 'video/quicktime', '.zip', '.rar', '.7z']) {
            expect(BUG_ATTACHMENT_ACCEPT).toContain(token);
        }
    });
});

describe('getBugAttachmentKind', () => {
    it('classifies mov as video and archives as archive', () => {
        expect(getBugAttachmentKind('https://cdn/x/screen.mov?sig=1')).toBe('video');
        expect(getBugAttachmentKind('https://cdn/x/bug.zip')).toBe('archive');
        expect(getBugAttachmentKind('https://cdn/x/bug.RAR')).toBe('archive');
        expect(getBugAttachmentKind('https://cdn/x/bug.7z')).toBe('archive');
        expect(getBugAttachmentKind('https://cdn/x/bug.exe')).toBe('unsupported');
    });
});
