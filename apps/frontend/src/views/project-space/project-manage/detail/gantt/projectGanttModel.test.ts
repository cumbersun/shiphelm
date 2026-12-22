import assert from 'node:assert/strict';
import test from 'node:test';
import { buildProjectGanttRows } from './projectGanttModel';

const requirements = [{
    id: 'requirement-1',
    title: '需求 A',
    plannedStartAt: '2026-09-01',
    plannedEndAt: '2026-09-05',
    nodeSchedules: [
        { nodeId: 'node-1', nodeTitle: '已排期节点', plannedStartAt: '2026-09-02', plannedEndAt: '2026-09-03' },
        { nodeId: 'node-2', nodeTitle: '未排期节点' },
    ],
}];

test('project gantt keeps every node beneath its expandable requirement row', () => {
    const collapsedRows = buildProjectGanttRows(requirements, new Set());
    assert.deepEqual(collapsedRows.map((row) => row.type), ['requirement']);

    const expandedRows = buildProjectGanttRows(requirements, new Set(['requirement-1']));
    assert.deepEqual(expandedRows.map((row) => row.type), ['requirement', 'node', 'node']);
    assert.equal(expandedRows[2].type === 'node' && expandedRows[2].node.nodeTitle, '未排期节点');
    assert.equal(expandedRows[2].type === 'node' && expandedRows[2].range, null);
});
