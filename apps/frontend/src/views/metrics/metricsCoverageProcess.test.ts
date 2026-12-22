import assert from 'node:assert/strict';
import test from 'node:test';
import { buildCoverageRoles, buildCoverageStructure, buildCoverageActions } from './metricsCoverageProcess.ts';
const counts = { totalTasks: 4, coveredTasks: 2, runs: 5, successfulRuns: 1, inProgressRuns: 1 };
test('structure separates tasks, executions and unfinished runs', () => {
    const rows = buildCoverageStructure(counts);
    assert.deepEqual(rows.map(row => row.value), [4, 2, 5, 1, 1, 3, 2]);
});
test('four node roles include zero samples, exact threshold and valid waiting ranks', () => {
    const rows = buildCoverageRoles([{ ...counts, nodeCode: 'development' }, { ...counts, totalTasks: 5, nodeCode: 'testing' }], [
        { nodeCode: 'development', title: '需求开发', count: 1, avgSeconds: 864000, avgWaitingSeconds: 432000, avgExecutionSeconds: 432000 },
        { nodeCode: 'testing', title: '需求测试', count: 0, avgSeconds: 0 },
    ]);
    assert.deepEqual(rows.map(row => row.role), ['PD', 'UI', '研发', 'QC']);
    assert.equal(rows[0].coverage, null);
    assert.equal(rows[2].waitingDays, 5);
    assert.equal(rows[2].waitingRank, 1);
    assert.equal(rows[3].waitingDays, null);
    assert.equal(rows[3].status, '渗透达标');
});
test('actions use current window evidence, with no fabricated improvement or failure causes', () => {
    const roles = buildCoverageRoles([{ ...counts, totalTasks: 10, nodeCode: 'development' }], []);
    const rows = buildCoverageActions(counts, roles);
    assert.equal(rows[0].status, '未达标');
    assert.ok(rows.some(row => row.finding.includes('研发')));
    assert.ok(rows.every(row => !row.status.includes('方向正确')));
    const empty = buildCoverageActions({ totalTasks: 0, coveredTasks: 0, runs: 0, successfulRuns: 0, inProgressRuns: 0 }, buildCoverageRoles([], []));
    assert.equal(empty[0].status, '暂无执行');
    assert.ok(!empty.some(row => row.status === '达标'));
});
