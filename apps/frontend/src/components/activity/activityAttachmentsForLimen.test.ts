import { afterEach, describe, expect, it, vi } from 'vitest';
import type { ActivityAttachment, ActivityAttachmentInput } from '@/api/activityApi';
import {
    mergeActivityAttachmentsForLimen,
    stripAttachmentClientFields,
    uploadActivityAttachmentsToLimen,
    uploadRetainedActivityAttachmentsToLimen,
} from './activityAttachmentsForLimen';

const uploadLimenFiles = vi.fn();
const fetchActivityAttachmentContentAsFile = vi.fn();
const fetchActivityAttachmentDownloadURL = vi.fn();

vi.mock('@/api/limen/uploads', () => ({
    uploadLimenFiles: (...args: unknown[]) => uploadLimenFiles(...args),
}));

vi.mock('@/api/activityApi', () => ({
    fetchActivityAttachmentContentAsFile: (...args: unknown[]) => fetchActivityAttachmentContentAsFile(...args),
    fetchActivityAttachmentDownloadURL: (...args: unknown[]) => fetchActivityAttachmentDownloadURL(...args),
}));

describe('mergeActivityAttachmentsForLimen', () => {
    it('merges file attachments and inline media without duplicates', () => {
        const fileAttachment: ActivityAttachmentInput = {
            storageObjectId: 'so-file',
            fileName: 'spec.pdf',
            fileSize: 10,
            contentType: 'application/pdf',
        };
        const mediaAttachment: ActivityAttachmentInput = {
            storageObjectId: 'so-img',
            fileName: 'shot.png',
            fileSize: 3,
            contentType: 'image/png',
        };
        expect(mergeActivityAttachmentsForLimen([fileAttachment], [mediaAttachment])).toEqual([
            fileAttachment,
            mediaAttachment,
        ]);
        expect(mergeActivityAttachmentsForLimen([fileAttachment], [fileAttachment])).toEqual([fileAttachment]);
    });
});

describe('stripAttachmentClientFields', () => {
    it('removes frontend-only fields before activity API submission', () => {
        const attachments: ActivityAttachmentInput[] = [{
            storageObjectId: 'so-1',
            fileName: 'bugs.csv',
            fileSize: 100,
            contentType: 'text/csv',
            downloadUrl: 'https://cdn.example/bugs.csv',
            localFile: new File(['a,b'], 'bugs.csv', { type: 'text/csv' }),
        }];
        expect(stripAttachmentClientFields(attachments)).toEqual([{
            storageObjectId: 'so-1',
            fileName: 'bugs.csv',
            fileSize: 100,
            contentType: 'text/csv',
        }]);
    });
});

describe('uploadActivityAttachmentsToLimen', () => {
    afterEach(() => {
        uploadLimenFiles.mockReset();
    });

    it('uploads local files directly to limen without fetching downloadUrl', async () => {
        const fetchMock = vi.fn();
        vi.stubGlobal('fetch', fetchMock);
        const localFile = new File(['a,b'], 'bugs.csv', { type: 'text/csv' });
        uploadLimenFiles.mockResolvedValue({
            file_ids: [{
                file_id: 'limen-file-1',
                filename: 'bugs.csv',
                size: 4,
                path: '/tmp/bugs.csv',
                virtual_path: '/mnt/user-data/uploads/bugs.csv',
                extension: '.csv',
                is_current_turn_upload: true,
                is_file_id_consumed: false,
            }],
        });

        const files = await uploadActivityAttachmentsToLimen([{
            storageObjectId: 'so-1',
            fileName: 'bugs.csv',
            fileSize: 4,
            contentType: 'text/csv',
            downloadUrl: 'https://cdn.example/bugs.csv',
            localFile,
        }]);

        expect(fetchMock).not.toHaveBeenCalled();
        expect(uploadLimenFiles).toHaveBeenCalledWith([localFile]);
        expect(files).toEqual([{
            file_id: 'limen-file-1',
            filename: 'bugs.csv',
            size: 4,
            path: '/tmp/bugs.csv',
            virtual_path: '/mnt/user-data/uploads/bugs.csv',
            extension: '.csv',
            is_current_turn_upload: true,
            is_file_id_consumed: false,
        }]);
        vi.unstubAllGlobals();
    });

    it('includes platform_url for image attachments from pre-upload URL', async () => {
        const localFile = new File(['png'], 'shot.png', { type: 'image/png' });
        uploadLimenFiles.mockResolvedValue({
            file_ids: [{
                file_id: 'limen-img-1',
                filename: 'shot.png',
                size: 3,
                virtual_path: '/mnt/user-data/uploads/shot.png',
                extension: '.png',
            }],
        });

        const files = await uploadActivityAttachmentsToLimen([{
            storageObjectId: 'so-img',
            fileName: 'shot.png',
            fileSize: 3,
            contentType: 'image/png',
            downloadUrl: 'https://cdn.example/shot.png',
            localFile,
        }]);

        expect(files[0]?.platform_url).toBe('https://cdn.example/shot.png');
    });

    it('fails fast when localFile is missing', async () => {
        await expect(uploadActivityAttachmentsToLimen([{
            storageObjectId: 'so-1',
            fileName: 'bugs.csv',
            fileSize: 4,
            contentType: 'text/csv',
            downloadUrl: 'https://cdn.example/bugs.csv',
        }])).rejects.toThrow(/缺少本地文件/);
        expect(uploadLimenFiles).not.toHaveBeenCalled();
    });
});

describe('uploadRetainedActivityAttachmentsToLimen', () => {
    afterEach(() => {
        uploadLimenFiles.mockReset();
        fetchActivityAttachmentContentAsFile.mockReset();
        fetchActivityAttachmentDownloadURL.mockReset();
    });

    const retained: ActivityAttachment = {
        id: 'att-1',
        storageObjectId: 'so-1',
        fileName: 'bugs.xls',
        fileSize: 9,
        contentType: 'application/vnd.ms-excel',
        createdAt: 0,
    };

    it('loads bytes via same-origin content proxy and uploads to limen', async () => {
        const file = new File(['xls-bytes'], 'bugs.xls', { type: 'application/vnd.ms-excel' });
        fetchActivityAttachmentContentAsFile.mockResolvedValue(file);
        uploadLimenFiles.mockResolvedValue({
            file_ids: [{
                file_id: 'limen-xls-1',
                filename: 'bugs.xls',
                size: 9,
                virtual_path: '/mnt/user-data/uploads/bugs.xls',
                extension: '.xls',
            }],
        });

        const files = await uploadRetainedActivityAttachmentsToLimen([retained]);

        expect(fetchActivityAttachmentContentAsFile).toHaveBeenCalledWith(
            'att-1',
            'bugs.xls',
            'application/vnd.ms-excel',
        );
        // 非图片不需要签名直链
        expect(fetchActivityAttachmentDownloadURL).not.toHaveBeenCalled();
        expect(uploadLimenFiles).toHaveBeenCalledWith([file]);
        expect(files).toEqual([expect.objectContaining({
            file_id: 'limen-xls-1',
            filename: 'bugs.xls',
        })]);
    });

    it('still requests a signed download url for retained images (platform_url)', async () => {
        const image: ActivityAttachment = {
            id: 'att-img',
            storageObjectId: 'so-img',
            fileName: 'shot.png',
            fileSize: 3,
            contentType: 'image/png',
            createdAt: 0,
        };
        const file = new File(['png'], 'shot.png', { type: 'image/png' });
        fetchActivityAttachmentContentAsFile.mockResolvedValue(file);
        fetchActivityAttachmentDownloadURL.mockResolvedValue({ url: 'https://cdn.example/shot.png?sig=1' });
        uploadLimenFiles.mockResolvedValue({
            file_ids: [{
                file_id: 'limen-img-1',
                filename: 'shot.png',
                size: 3,
                virtual_path: '/mnt/user-data/uploads/shot.png',
                extension: '.png',
            }],
        });

        const files = await uploadRetainedActivityAttachmentsToLimen([image]);

        expect(fetchActivityAttachmentContentAsFile).toHaveBeenCalledWith('att-img', 'shot.png', 'image/png');
        expect(fetchActivityAttachmentDownloadURL).toHaveBeenCalledWith('att-img');
        expect(files[0]?.platform_url).toBe('https://cdn.example/shot.png?sig=1');
    });

    it('fails closed when the same-origin content proxy cannot be read', async () => {
        fetchActivityAttachmentContentAsFile.mockRejectedValue(new Error('network'));

        await expect(uploadRetainedActivityAttachmentsToLimen([retained])).rejects.toThrow(/无法读取/);
        expect(uploadLimenFiles).not.toHaveBeenCalled();
    });
});
