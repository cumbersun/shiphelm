import { describe, expect, it } from 'vitest';
import { AbeeDailySubmitTool } from './abee-daily-submit.tool';

describe('codrive.abee.daily.submit', () => {
    const tool = new AbeeDailySubmitTool();

    it('accepts Markdown without echoing it in the result', async () => {
        const markdown = '**进展** "quoted"\n[需求](https://example.test) 😄';
        const result = await tool.handle({ decision: 'publish', markdown });
        expect(result.structuredContent).toMatchObject({ ok: true, result: { accepted: true } });
        expect(JSON.stringify(result)).not.toContain(markdown);
    });

    it.each([
        { decision: 'publish', markdown: '' },
        { decision: 'skip', markdown: '不该发' },
        { decision: 'other', markdown: '' },
        { decision: 'skip' },
        { decision: 'skip', markdown: '', extra: 1 },
    ])('rejects malformed delivery %j', async (args) => {
        const result = await tool.handle(args);
        expect(result.structuredContent).toMatchObject({ ok: false });
    });
    const facts = [{ key: 'scope', category: 'important_change', title: '行情范围', conclusion: '本期仅支持手动开关。', source_message_ids: ['om_sync'], synced_message_id: 'om_sync' }];
    it('accepts facts without echoing private evidence', async () => {
        const result = await tool.handle({ decision: 'publish', markdown: '', facts });
        expect(result.structuredContent).toMatchObject({ ok: true, result: { accepted: true } });
        expect(JSON.stringify(result)).not.toContain('om_sync');
    });
    it.each([
        { decision: 'skip', markdown: '', facts },
        { decision: 'publish', markdown: '另一份正文', facts },
        { decision: 'publish', markdown: '', facts: [] },
        { decision: 'publish', markdown: '', facts: [{ ...facts[0], category: 'progress' }] },
        { decision: 'publish', markdown: '', facts: [{ ...facts[0], synced_at: '22:30' }] },
    ])('rejects ambiguous or invented fact fields %j', async (args) => {
        expect((await tool.handle(args)).structuredContent).toMatchObject({ ok: false });
    });

});
