import { describe, expect, it, vi, beforeEach } from 'vitest';
import type { ActivityAttachmentInput } from '@/api/activityApi';
import {
    buildLimenFilesFromActivityAttachments,
    extractMarkdownImageUrls,
    toActivityAttachmentApiPayload,
} from './activityAbeeLimenFiles';
import { uploadLimenFiles } from '@/api/limen/uploads';
import { uploadProjectMaterial } from '@/api/projectMaterialsApi';

vi.mock('@/api/limen/uploads', () => ({
    uploadLimenFiles: vi.fn(),
}));

vi.mock('@/api/projectMaterialsApi', () => ({
    uploadProjectMaterial: vi.fn(),
}));

describe('activityAbeeLimenFiles', () => {
    beforeEach(() => {
        vi.mocked(uploadLimenFiles).mockReset();
        vi.mocked(uploadProjectMaterial).mockReset();
        vi.stubGlobal('fetch', vi.fn());
    });

    it('extractMarkdownImageUrls parses markdown image syntax', () => {
        expect(extractMarkdownImageUrls('请看 ![截图](https://cdn.example/a.png)')).toEqual([
            'https://cdn.example/a.png',
        ]);
    });

    it('toActivityAttachmentApiPayload strips client-only sourceUrl', () => {
        const attachments: ActivityAttachmentInput[] = [{
            storageObjectId: 'storage-1',
            fileName: 'spec.pdf',
            fileSize: 100,
            contentType: 'application/pdf',
            sourceUrl: 'https://cdn.example/spec.pdf',
        }];
        expect(toActivityAttachmentApiPayload(attachments)).toEqual([{
            storageObjectId: 'storage-1',
            fileName: 'spec.pdf',
            fileSize: 100,
            contentType: 'application/pdf',
        }]);
    });

    it('buildLimenFilesFromActivityAttachments uploads inline images to limen', async () => {
        const blob = new Blob(['png'], { type: 'image/png' });
        vi.mocked(fetch).mockResolvedValue({
            ok: true,
            blob: async () => blob,
        } as Response);
        vi.mocked(uploadLimenFiles).mockResolvedValue({
            file_ids: [{
                file_id: 'limen-file-1',
                filename: 'shot.png',
                size: 3,
                path: '/mnt/user-data/uploads/shot.png',
                virtual_path: '/mnt/user-data/uploads/shot.png',
                extension: '.png',
                is_current_turn_upload: true,
                is_file_id_consumed: false,
            }],
        });
        vi.mocked(uploadProjectMaterial).mockResolvedValue({
            url: 'https://cdn.example/shot.png',
            object_key: 'k',
            bucket: 'b',
            file_name: 'shot.png',
            content_type: 'image/png',
            size_bytes: 3,
            checksum: 'c',
            storage_object_id: 's',
            project_id: 'p',
        });

        const files = await buildLimenFilesFromActivityAttachments(
            '![截图](https://cdn.example/inline.png)',
            [],
        );

        expect(uploadLimenFiles).toHaveBeenCalledOnce();
        expect(files).toEqual([expect.objectContaining({
            file_id: 'limen-file-1',
            filename: 'shot.png',
            platform_url: 'https://cdn.example/shot.png',
        })]);
    });
});
