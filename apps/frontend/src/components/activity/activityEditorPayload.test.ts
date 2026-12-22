import { describe, expect, it, vi } from 'vitest';
import type { Editor } from '@domternal/core';
import {
    createActivityEditorPayload,
    getActivityContentLength,
    getActivityMentionedUserIds,
    getEditorMediaAttachments,
    isActivityImageUpload,
} from './activityEditorPayload';

vi.mock('@domternal/extension-markdown', () => ({
    getMarkdown: (editor: { __markdown?: string }) => ({
        markdown: editor.__markdown ?? '请 @Alice',
        warnings: [],
    }),
}));

function createEditorStub(overrides: Partial<Editor> & { __markdown?: string; getText?: () => string } = {}) {
    return {
        __markdown: '请 @Alice',
        getText: () => '  请 @Alice  ',
        storage: {
            mention: {
                findMentions: () => [
                    { id: 'user-1', label: 'Alice' },
                    { id: 'user-2', label: 'Bob' },
                    { id: 'user-1', label: 'Alice' },
                    { id: 'user-3', label: 'Carol' },
                ],
            },
        },
        state: {
            doc: {
                descendants: () => undefined,
            },
        },
        ...overrides,
    } as unknown as Editor;
}

describe('activityEditorPayload', () => {
    it('treats image MIME types and extensions as in-editor images', () => {
        expect(isActivityImageUpload({ name: 'shot.png', type: 'image/png' })).toBe(true);
        expect(isActivityImageUpload({ name: 'shot.PNG', type: '' })).toBe(true);
        expect(isActivityImageUpload({ name: 'spec.pdf', type: 'application/pdf' })).toBe(false);
        expect(isActivityImageUpload({ name: 'photo', type: '' }, 'image/jpeg')).toBe(true);
    });

    it('derives distinct mention IDs from structured Domternal mention nodes', () => {
        expect(getActivityMentionedUserIds(createEditorStub())).toEqual(['user-1', 'user-2', 'user-3']);
    });

    it('marks blank and over-limit markdown content as not submittable', () => {
        const blankEditor = createEditorStub({ __markdown: '  \n ', getText: () => 'visible text ignored by backend parity' });
        const overLimitEditor = createEditorStub({ __markdown: '**超出限制**', getText: () => '超出限制' });

        expect(createActivityEditorPayload(blankEditor, 100).canSubmit).toBe(false);
        expect(createActivityEditorPayload(blankEditor, 100).isEmpty).toBe(true);
        expect(createActivityEditorPayload(overLimitEditor, 8)).toMatchObject({
            plainTextLength: 8,
            isEmpty: false,
            isOverLimit: false,
            canSubmit: true,
        });
        expect(createActivityEditorPayload(overLimitEditor, 7)).toMatchObject({
            plainTextLength: 8,
            isOverLimit: true,
            canSubmit: false,
        });
    });

    it('allows an attachment-only comment to be submitted', () => {
        const blankEditor = createEditorStub({ __markdown: '  \n ', getText: () => '  \n ' });

        expect(createActivityEditorPayload(blankEditor, 100, [{
            storageObjectId: 'storage-1',
            fileName: 'design.png',
            fileSize: 42,
            contentType: 'image/png',
        }])).toMatchObject({
            attachments: [{
                storageObjectId: 'storage-1',
                fileName: 'design.png',
            }],
            isEmpty: false,
            canSubmit: true,
        });
    });

    it('treats embedded media as submittable without returning it as a file attachment', () => {
        const imageEditor = createEditorStub({
            __markdown: '',
            state: {
                doc: {
                    descendants: (visitor: (node: { type: { name: string }; attrs: { src: string }; marks: [] }) => void) => {
                        visitor({
                            type: { name: 'image' },
                            attrs: { src: 'https://files.example/photo.png' },
                            marks: [],
                        });
                    },
                },
            } as unknown as Editor['state'],
        });

        expect(createActivityEditorPayload(imageEditor, 100, [], true)).toMatchObject({
            attachments: [],
            limenMediaAttachments: [],
            isEmpty: false,
            canSubmit: true,
        });
    });

    it('resolves inline media attachments from editor image URLs for limen upload', () => {
        const imageEditor = createEditorStub({
            state: {
                doc: {
                    descendants: (visitor: (node: { type: { name: string }; attrs: { src: string }; marks: [] }) => void) => {
                        visitor({
                            type: { name: 'image' },
                            attrs: { src: 'https://files.example/photo.png' },
                            marks: [],
                        });
                    },
                },
            } as unknown as Editor['state'],
        });
        const localFile = new File(['png'], 'photo.png', { type: 'image/png' });
        const uploadedByUrl = new Map([
            ['https://files.example/photo.png', {
                storageObjectId: 'so-img',
                fileName: 'photo.png',
                fileSize: 3,
                contentType: 'image/png',
                downloadUrl: 'https://files.example/photo.png',
                localFile,
            }],
        ]);

        expect(getEditorMediaAttachments(imageEditor, uploadedByUrl)).toEqual([{
            storageObjectId: 'so-img',
            fileName: 'photo.png',
            fileSize: 3,
            contentType: 'image/png',
            downloadUrl: 'https://files.example/photo.png',
            localFile,
        }]);
    });


    it('serializes Markdown and counts backend-equivalent markdown runes', () => {
        expect(createActivityEditorPayload(createEditorStub({ __markdown: '  **请 @Alice** 😄  ' }))).toEqual({
            content: '  **请 @Alice** 😄  ',
            contentFormat: 'markdown',
            mentionedUserIds: ['user-1', 'user-2', 'user-3'],
            attachments: [],
            limenMediaAttachments: [],
            plainTextLength: 14,
            isEmpty: false,
            isOverLimit: false,
            canSubmit: true,
        });
        expect(getActivityContentLength('😄')).toBe(1);
    });
});
