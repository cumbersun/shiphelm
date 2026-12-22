import { describe, expect, it, vi } from 'vitest';
import { AbeeDailySummariesTool } from './abee-daily-summaries.tool';

describe('codrive.abee.daily_summaries', () => {
    it('preserves the actual send time without substituting the processing window', async () => {
        const page = { start_date: '2026-10-29', end_date: '2026-10-29', items: [
            { local_date: '2026-10-29', run_kind: 'debug', window_start: '2026-10-29T16:40:00+08:00', window_end: '2026-10-29T16:50:00+08:00', sent_at: '2026-10-29T20:20:30+08:00', text: '原卡终稿', message_id: 'om_late', record_type: 'published' },
        ] };
        const tool = new AbeeDailySummariesTool({ request: vi.fn().mockResolvedValue(page) } as never);
        const result = await tool.handle({ start_date: '2026-10-29', end_date: '2026-10-29', record_type: 'published' });
        expect(result.isError).toBeUndefined();
        expect(JSON.parse(String(result.content[0]?.text)).result).toEqual(page);
    });
    it('reads a range without accepting a model-supplied group ID', async () => {
        const api = { request: vi.fn().mockResolvedValue({
            start_date: '2026-10-05', end_date: '2026-10-11',
            items: [
                {local_date:'2026-10-08',run_kind:'debug',window_start:'2026-10-08T09:00:00+08:00',window_end:'2026-10-08T09:05:00+08:00',text:'短窗口正文',message_id:'om_card',record_type:'published'},
                {local_date:'2026-10-08',run_kind:'debug',window_start:'2026-10-08T09:05:00+08:00',window_end:'2026-10-08T09:10:00+08:00',text:'',message_id:'',record_type:'processing',status:'NO_CHANGE',reason:'AGENT_SKIPPED',count:1},
            ],
        }) };
        const tool = new AbeeDailySummariesTool(api as never);
        const result = await tool.handle({start_date:'2026-10-05',end_date:'2026-10-11'});
        expect(result.isError).toBeUndefined();
        expect(api.request).toHaveBeenCalledWith('GET','/api/agent/abee-daily-summaries?start_date=2026-10-05&end_date=2026-10-11');
        expect(String(result.content[0]?.text)).toContain('短窗口正文');
        expect(String(result.content[0]?.text)).toContain('2026-10-08T09:05:00+08:00');
        expect(String(result.content[0]?.text)).toContain('AGENT_SKIPPED');
        const forged = await tool.handle({start_date:'2026-10-05',end_date:'2026-10-11',chat_id:'oc_other'});
        expect(forged.isError).toBe(true);
        expect(api.request).toHaveBeenCalledTimes(1);
    });

    it('forwards an exact time window without changing natural-day queries', async () => {
        const api = { request: vi.fn().mockResolvedValue({start_date:'2026-10-11',end_date:'2026-10-11',items:[]}) };
        const tool = new AbeeDailySummariesTool(api as never);
        await tool.handle({start_date:'2026-10-11',end_date:'2026-10-11',start_time:'2026-10-11T10:40:00+08:00',end_time:'2026-10-11T10:55:00+08:00'});
        expect(api.request).toHaveBeenCalledWith('GET','/api/agent/abee-daily-summaries?start_date=2026-10-11&end_date=2026-10-11&start_time=2026-10-11T10%3A40%3A00%2B08%3A00&end_time=2026-10-11T10%3A55%3A00%2B08%3A00');
        const invalid = await tool.handle({start_date:'2026-10-11',end_date:'2026-10-11',start_time:'2026-10-11T10:40:00+08:00'});
        expect(invalid.isError).toBe(true);
        expect(api.request).toHaveBeenCalledTimes(1);
    });
    it('preserves complete page metadata and explicit oversized-card omission', async () => {
        const page = {start_date:'2026-10-26',end_date:'2026-10-29',total:79,has_more:true,next_cursor:'v1:anchor',content_notice:'部分正文未传输',items:[{local_date:'2026-10-29',run_kind:'debug',window_start:'2026-10-29T10:40:00+08:00',window_end:'2026-10-29T10:50:00+08:00',message_id:'om_card',record_type:'published',text:'',text_omitted:true,preview:'讨论总结 · 原卡标题'}]};
        const api={request:vi.fn().mockResolvedValue(page)};
        const tool=new AbeeDailySummariesTool(api as never);
        const result=await tool.handle({start_date:'2026-10-26',end_date:'2026-10-29',limit:10,record_type:'published',cursor:'v1:anchor'});
        expect(result.isError).toBeUndefined();
        expect(api.request).toHaveBeenCalledWith('GET','/api/agent/abee-daily-summaries?start_date=2026-10-26&end_date=2026-10-29&limit=10&record_type=published&cursor=v1%3Aanchor');
        const envelope=JSON.parse(String(result.content[0]?.text));
        expect(envelope.result).toEqual(page);
        await tool.handle({start_date:'2026-10-26',end_date:'2026-10-29',limit:21});
        expect(api.request).toHaveBeenLastCalledWith('GET','/api/agent/abee-daily-summaries?start_date=2026-10-26&end_date=2026-10-29&limit=21');
    });

});
