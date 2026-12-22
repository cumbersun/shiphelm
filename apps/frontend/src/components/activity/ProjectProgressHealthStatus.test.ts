import assert from 'node:assert/strict';
import test from 'node:test';
import { getProjectProgressHealthMeta } from './ProjectProgressHealthStatus';

test('maps persisted project progress risk types to the shared display labels', () => {
    assert.deepEqual(getProjectProgressHealthMeta('normal'), { label: '进展正常', color: '#2BC235' });
    assert.deepEqual(getProjectProgressHealthMeta('at_risk'), { label: '存在风险', color: '#FF9447' });
    assert.equal(getProjectProgressHealthMeta('unknown'), undefined);
});
