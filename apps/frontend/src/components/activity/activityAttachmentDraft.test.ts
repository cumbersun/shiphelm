import { afterEach, describe, expect, it, vi } from 'vitest';
import type { ActivityAttachmentInput } from '@/api/activityApi';
import { ensureActivityAttachmentsAreDraft } from './activityAttachmentDraft';

const fetchActivityStorageObjectStatus = vi.fn();
const uploadActivityAttachment = vi.fn();

vi.mock('@/api/activityApi', async (importOriginal) => {
    const actual = await importOriginal<typeof import('@/api/activityApi')>();
    return {
        ...actual,
        fetchActivityStorageObjectStatus: (...args: unknown[]) => fetchActivityStorageObjectStatus(...args),
    };
});

vi.mock('@/api/projectMaterialsApi', () => ({
    uploadActivityAttachment: (...args: unknown[]) => uploadActivityAttachment(...args),
}));

describe('ensureActivityAttachmentsAreDraft', () => {
    afterEach(() => {
        fetchActivityStorageObjectStatus.mockReset();
        uploadActivityAttachment.mockReset();
    });

    it('keeps draft attachments unchanged', async () => {
        const localFile = new File(['png'], 'a.png', { type: 'image/png' });
        const attachment: ActivityAttachmentInput = {
            storageObjectId: 'so-draft',
            fileName: 'a.png',
            fileSize: 3,
            contentType: 'image/png',
            localFile,
        };
        fetchActivityStorageObjectStatus.mockResolvedValue({ id: 'so-draft', status: 'DRAFT' });

        await expect(ensureActivityAttachmentsAreDraft([attachment], {
            objectType: 'bug',
            objectId: 'bug-1',
        })).resolves.toEqual([attachment]);
        expect(uploadActivityAttachment).not.toHaveBeenCalled();
    });

    it('re-pre-uploads non-draft attachments that still have localFile', async () => {
        const localFile = new File(['png'], 'a.png', { type: 'image/png' });
        const attachment: ActivityAttachmentInput = {
            storageObjectId: 'so-active',
            fileName: 'a.png',
            fileSize: 3,
            contentType: 'image/png',
            localFile,
            downloadUrl: 'https://cdn.example/old.png',
        };
        fetchActivityStorageObjectStatus.mockResolvedValue({ id: 'so-active', status: 'ACTIVE' });
        uploadActivityAttachment.mockResolvedValue({
            storage_object_id: 'so-new-draft',
            file_name: 'a.png',
            size_bytes: 3,
            content_type: 'image/png',
            url: 'https://cdn.example/new.png',
        });

        const result = await ensureActivityAttachmentsAreDraft([attachment], {
            objectType: 'bug',
            objectId: 'bug-1',
        });

        expect(uploadActivityAttachment).toHaveBeenCalledWith(localFile, {
            entityType: 'bug',
            entityId: 'bug-1',
        });
        expect(result).toEqual([{
            storageObjectId: 'so-new-draft',
            fileName: 'a.png',
            fileSize: 3,
            contentType: 'image/png',
            localFile,
            downloadUrl: 'https://cdn.example/new.png',
            sourceUrl: 'https://cdn.example/new.png',
        }]);
    });

    it('rejects non-draft attachments without localFile', async () => {
        fetchActivityStorageObjectStatus.mockResolvedValue({ id: 'so-active', status: 'ACTIVE' });
        await expect(ensureActivityAttachmentsAreDraft([{
            storageObjectId: 'so-active',
            fileName: 'a.png',
            fileSize: 3,
            contentType: 'image/png',
        }])).rejects.toThrow(/请重新上传/);
        expect(uploadActivityAttachment).not.toHaveBeenCalled();
    });

    it('re-pre-uploads when status lookup fails but localFile exists', async () => {
        const localFile = new File(['png'], 'a.png', { type: 'image/png' });
        fetchActivityStorageObjectStatus.mockRejectedValue(new Error('not found'));
        uploadActivityAttachment.mockResolvedValue({
            storage_object_id: 'so-recovered',
            file_name: 'a.png',
            size_bytes: 3,
            content_type: 'image/png',
            url: '',
        });

        const result = await ensureActivityAttachmentsAreDraft([{
            storageObjectId: 'so-missing',
            fileName: 'a.png',
            fileSize: 3,
            contentType: 'image/png',
            localFile,
        }]);

        expect(result[0]?.storageObjectId).toBe('so-recovered');
    });
});
