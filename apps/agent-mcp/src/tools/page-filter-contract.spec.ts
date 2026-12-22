import { expect, it, vi } from 'vitest';
import { ScheduleQueryTool } from './schedule-query.tool';
import { ViewQueryTool } from './view-query.tool';
import { IterationListTool } from './reference-extra.tools';

const view = '86cf9c99-a894-45a6-aa25-79968f59de1e';
const filter = { field: 'keyword', operator: 'contains', value: 'abc' };
it('forwards the resource calendar filter and the requested people page', async () => {
    const api = { request: vi.fn().mockResolvedValue({ scope: 'resource_calendar', view_id: view, people: [], total: 0, page: 2, page_size: 10 }) };
    const args = { scope: 'resource_calendar', view_id: view, filter, page: 2, limit: 10 };
    const result = await new ScheduleQueryTool(api as never).handle(args);
    expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/schedules:query', args);
    expect(result.isError).toBeFalsy();
});
it('executes the mounted saved view with its effective filter and sort', async () => {
    const api = { request: vi.fn().mockResolvedValue({ view: {view_id:view,name:'v',entity:'bug'},columns:[],rows:[],page:2,page_size:10,total:0 }) };
    const effective = { filter, sort: [{ key: 'id', direction: 'asc' }], group_by: [] };
    await new ViewQueryTool(api as never).handle({ view, effective, page: 2, limit: 10 });
    expect(api.request).toHaveBeenCalledWith('POST', '/api/agent/query-views/'+view+':run', { effective, page: 2, limit: 10 });
});
it('forwards both iteration calendar windows independently', async () => {
    const api = { request: vi.fn().mockResolvedValue({iterations:[],total:0}) };
    const calendar = { week: { from: '2026-11-01', to: '2026-11-30', keyword: 'W' }, biweek: {from: '2026-12-01',to:'2026-12-31',source:'manual'} };
    await new IterationListTool(api as never).handle({calendar});
    expect(api.request).toHaveBeenCalledWith('POST','/api/agent/iterations:search',{calendar});
});
