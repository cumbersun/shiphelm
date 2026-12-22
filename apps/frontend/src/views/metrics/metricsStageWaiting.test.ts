import assert from 'node:assert/strict';
import test from 'node:test';
import { buildStageWaitingRows } from './metricsStageWaiting.ts';
const stage = { nodeCode: 'development', title: '需求开发', count: 2, avgSeconds: 864000, avgWaitingSeconds: 604800, avgExecutionSeconds: 259200 };
test('stage table calculates days, waiting share and length against longest cycle', () => {
    const rows = buildStageWaitingRows([stage, {...stage, nodeCode: 'testing', avgSeconds: 432000, avgWaitingSeconds: 86400, avgExecutionSeconds: 345600}]);
    assert.equal(rows[0].cycleDays, 10);
    assert.equal(rows[0].waitingDays, 7);
    assert.equal(rows[0].waitingShare, .7);
    assert.equal(rows[0].barPercent, 100);
    assert.equal(rows[1].barPercent, 50);
});
test('absent samples and invalid time decomposition show no waiting metric', () => {
    const rows = buildStageWaitingRows([{...stage,count:0}, {...stage,avgWaitingSeconds:undefined}, {...stage,avgWaitingSeconds:900000}]);
    assert.equal(rows[0].cycleDays, null);
    assert.equal(rows[0].waitingShare, null);
    assert.equal(rows[1].waitingDays, null);
    assert.equal(rows[2].waitingDays, null);
    assert.deepEqual(buildStageWaitingRows(undefined), []);
});
test('stacked waiting and execution preserve each stage total length', () => {
    const rows = buildStageWaitingRows([stage, {...stage, avgSeconds:432000, avgWaitingSeconds:86400, avgExecutionSeconds:345600}]);
    assert.equal(rows[0].executionDays, 3);
    assert.equal(rows[0].waitingBarPercent, 70);
    assert.equal(rows[0].executionBarPercent, 30);
    assert.equal(rows[1].waitingBarPercent, 10);
    assert.equal(rows[1].executionBarPercent, 40);
    for (const row of rows) assert.equal(row.waitingBarPercent! + row.executionBarPercent!, row.barPercent);
});
test('all waiting, all execution and missing breakdown stay distinct', () => {
    const rows = buildStageWaitingRows([
        {...stage, avgWaitingSeconds:864000, avgExecutionSeconds:0},
        {...stage, avgWaitingSeconds:0, avgExecutionSeconds:864000},
        {...stage, avgExecutionSeconds:undefined},
    ]);
    assert.equal(rows[0].executionBarPercent, 0);
    assert.equal(rows[1].waitingBarPercent, 0);
    assert.equal(rows[1].executionBarPercent, 100);
    assert.equal(rows[2].waitingBarPercent, null);
    assert.equal(rows[2].executionBarPercent, null);
});
