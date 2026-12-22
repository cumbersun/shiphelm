import test from 'node:test';
import assert from 'node:assert/strict';
import JSZip from 'jszip';
import { createSkillCoverageWorkbook } from './skillCoverageDetails';

test('coverage export includes deduplicated tasks, coverage status and requirement link', async () => {
    const blob = await createSkillCoverageWorkbook([{ workItemId: 'w1', taskTitle: '=task', requirementId: 'r1', requirementTitle: '需求', requirementNo: 'REQ-1', requirementUrl: '/requirements/r1', nodeCode: 'development', completedAt: '2026-09-01T00:00:00Z', covered: true, runs: 2 }]);
    const zip = await JSZip.loadAsync(await blob.arrayBuffer());
    const xml = await zip.file('xl/worksheets/sheet1.xml')!.async('string');
    for (const value of ['已覆盖', '需求开发', '执行次数', 'w1', '/requirements/r1', '=task']) assert.ok(xml.includes(value));
    assert.doesNotMatch(xml, /<f>/);
});
