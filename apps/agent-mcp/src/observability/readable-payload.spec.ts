import { describe, expect, it } from 'vitest';
import { formatReadablePayload } from './readable-payload';

describe('formatReadablePayload signed URL redaction', () => {
    it('redacts artifact download URLs without hiding ordinary source URLs', () => {
        const output = formatReadablePayload({
            result: {
                download: { url: 'https://objects.example/file?signature=secret' },
                download_url: 'https://objects.example/other?signature=secret',
                signed_url: 'https://objects.example/signed?signature=secret',
                source_url: 'https://docs.example/spec',
            },
        });

        expect(output).not.toContain('signature=secret');
        expect(output).toContain('https://docs.example/spec');
        expect(output.match(/\[REDACTED\]/g)?.length).toBe(3);
    });
});
