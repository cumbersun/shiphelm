import { describe, expect, it } from 'vitest';
import { formatReadablePayload } from './readable-payload';

// REQ-3560 T23：预签名上传/下载地址是临时 bearer secret，
// 一旦进了日志或工具结果摘要，任何看得到日志的人都能在有效期内往我们的桶里写东西。
describe('artifact upload payload redaction', () => {
    it('redacts the presigned upload URL and its signature headers', () => {
        const output = formatReadablePayload({
            upload_id: 'upload-1',
            expires_at: '2026-09-08T12:00:00Z',
            upload_request: {
                method: 'PUT',
                url: 'https://bucket.s3.amazonaws.com/artifacts/a/b?X-Amz-Signature=deadbeefcafe',
                headers: {
                    'Content-Type': 'application/pdf',
                    'Content-Length': '1048576',
                    'X-Amz-Signature': 'deadbeefcafe',
                    'X-Amz-Credential': 'AKIAEXAMPLE/20260908/us-east-1/s3/aws4_request',
                    'X-Amz-Security-Token': 'FwoGZXIvYXdzE...',
                },
            },
        });

        expect(output).not.toContain('deadbeefcafe');
        expect(output).not.toContain('AKIAEXAMPLE');
        expect(output).not.toContain('FwoGZXIvYXdzE');
        expect(output).not.toContain('bucket.s3.amazonaws.com');
        // 非机密字段必须保留，否则日志会失去排障价值。
        expect(output).toContain('upload-1');
        expect(output).toContain('application/pdf');
        expect(output).toContain('1048576');
    });

    it('redacts the signed download URL returned by artifact.get', () => {
        const output = formatReadablePayload({
            artifact_id: 'artifact-1',
            file_name: 'report.pdf',
            download: { url: 'https://bucket.s3.amazonaws.com/x?X-Amz-Signature=abc123', expires_at: '2026-09-08T12:00:00Z' },
        });
        expect(output).not.toContain('abc123');
        expect(output).not.toContain('bucket.s3.amazonaws.com');
        expect(output).toContain('report.pdf');
    });

    it('redacts flat signed-url fields wherever they appear', () => {
        const output = formatReadablePayload({
            upload_url: 'https://bucket/put?sig=1',
            download_url: 'https://bucket/get?sig=2',
            signed_url: 'https://bucket/any?sig=3',
        });
        expect(output).not.toContain('https://bucket');
    });
});
