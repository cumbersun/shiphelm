import assert from 'node:assert/strict';
import test from 'node:test';
import JSZip from 'jszip';

import { createQualityReviewWorkbook } from './qualityReviewExport';

test('exports rejection reasons and all visible audit fields to a real xlsx workbook', async () => {
    const blob = await createQualityReviewWorkbook([{
        requirementId: 'req-1', requirementNo: 'REQ-1', requirementTitle: '导出需求', requirementUrl: 'https://example.com/req-1',
        findingTitle: '检查项', suggestion: '修改建议', itemLabel: '产品完整性', severity: 'improvement',
        action: 'not_applicable', valid: false, adopted: false, exclusionReason: '已标记不适用',
        resolutionReason: '本需求不涉及该标准', roundNo: 2, roundCreatedAt: '2026-09-03T08:25:00Z',
    }], 'suggestion');

    assert.equal(blob.type, 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet');
    const zip = await JSZip.loadAsync(await blob.arrayBuffer());
    const sheet = await zip.file('xl/worksheets/sheet1.xml')?.async('string');
    assert.ok(sheet);
    assert.match(sheet, /不采纳理由/);
    assert.match(sheet, /本需求不涉及该标准/);
    assert.match(sheet, /REQ-1/);
});
