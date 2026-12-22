import assert from 'node:assert/strict';
import test from 'node:test';
import { formatAttachmentsBlock, formatUploadedFilesBlock, stripAttachmentsBlock } from './limenAttachments';
import type { FileInMessage } from '@/hooks/useLimenThreadStream';

function file(overrides: Partial<FileInMessage>): FileInMessage {
    return {
        file_id: 'f1',
        filename: 'a.xls',
        size: 100,
        path: '/mnt/user-data/uploads/a.xls',
        virtual_path: '/mnt/user-data/uploads/a.xls',
        extension: '.xls',
        is_current_turn_upload: true,
        is_file_id_consumed: false,
        ...overrides,
    };
}

// T103（插队bug：上传 xls + 说"创建bug"，AI 完全不知道有附件）：非图片附件没有
// platform_url，之前完全没有文本信号能让模型意识到"这轮有文件"。

test('formatUploadedFilesBlock 报告本轮上传但没有 platform_url 的文件', () => {
    const block = formatUploadedFilesBlock([file({ filename: '随机表头字段样例.xls' })]);
    assert.match(block, /<uploaded_files>/);
    assert.match(block, /随机表头字段样例\.xls/);
});

// T106（插队bug：截图批量建需求完全无响应）：图片曾经被排除在这个块外，导致"按图建需求"
// 场景下模型对图片也完全无感（<attachments>块被system_prompt指示"无建Bug意图时忽略"）。
// 现在两个块各司其职、同一张图可以同时出现在两处，不再互斥。
test('formatUploadedFilesBlock 也报告带 platform_url 的图片（不再与 attachments 块互斥）', () => {
    const block = formatUploadedFilesBlock([file({ filename: 'pic.png', platform_url: 'https://cdn/pic.png' })]);
    assert.match(block, /<uploaded_files>/);
    assert.match(block, /pic\.png/);
});

test('formatUploadedFilesBlock 排除非本轮上传的历史文件', () => {
    const block = formatUploadedFilesBlock([file({ is_current_turn_upload: false })]);
    assert.equal(block, '');
});

test('formatUploadedFilesBlock 无文件时返回空字符串', () => {
    assert.equal(formatUploadedFilesBlock([]), '');
});

test('stripAttachmentsBlock 同时剥掉 attachments 和 uploaded_files 两种块', () => {
    const raw = `创建bug${formatAttachmentsBlock([file({ filename: 'pic.png', platform_url: 'https://cdn/pic.png' })])}${formatUploadedFilesBlock([file({})])}`;
    assert.equal(stripAttachmentsBlock(raw).trim(), '创建bug');
});
