import assert from 'node:assert/strict';
import test from 'node:test';
import JSZip from 'jszip';
import { collectDrilldownPages, createDrilldownWorkbook } from './metricsDrilldownExport.ts';
test('export collects all pages with server-sized offsets', async () => {
    const offsets: number[] = [];
    const rows = await collectDrilldownPages(async page => {
        offsets.push(page.offset);
        return { items: [page.offset], total: 3, hasMore: page.offset < 2 };
    });
    assert.deepEqual(rows, [0, 1, 2]);
    assert.deepEqual(offsets, [0, 1, 2]);
});
test('export rejects incomplete pages instead of downloading a partial file', async () => {
    await assert.rejects(collectDrilldownPages(async () => ({ items: [], total: 2, hasMore: true })));
});
test('workbook contains detail fields and treats formulas as text', async () => {
    const blob = await createDrilldownWorkbook([{ story_id: '1', story_name: '=1+1', segment: 'all', delivery_days: 2, waiting_days: 1 }]);
    const zip = await JSZip.loadAsync(await blob.arrayBuffer());
    const sheet = await zip.file('xl/worksheets/sheet1.xml')!.async('string');
    assert.match(sheet, /交付周期/); assert.match(sheet, /等待/); assert.match(sheet, /=1\+1/); assert.doesNotMatch(sheet, /<f>/);
});
test('throughput export includes all requirement records without cycle or anomaly columns', async () => {
    const blob = await createDrilldownWorkbook([
        { story_id: '1', story_name: '进行中的需求', segment: 'created', status: 'IN_PROGRESS', create_at: '2026-10-01', delivery_days: null },
        { story_id: '2', story_name: '已完成的需求', segment: 'created', status: 'DONE', create_at: '2026-10-02', finish_time: '2026-10-03' },
    ], 'throughput');
    const zip = await JSZip.loadAsync(await blob.arrayBuffer());
    const sheet = await zip.file('xl/worksheets/sheet1.xml')!.async('string');
    assert.match(sheet, /进行中的需求/); assert.match(sheet, /已完成的需求/); assert.match(sheet, /创建时间/); assert.match(sheet, /完成时间/);
    assert.doesNotMatch(sheet, /交付周期|交付起点|等待|执行|异常/);
});
