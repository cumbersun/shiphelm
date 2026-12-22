import assert from 'node:assert/strict';
import test from 'node:test';
import { skillUploaderName } from './skillUploader';

test('skillUploaderName falls back to system upload', () => {
    assert.equal(skillUploaderName({}), '系统上传');
    assert.equal(skillUploaderName({ createdByName: '   ', createdBy: '' }), '系统上传');
});

test('skillUploaderName prefers display name then creator id', () => {
    assert.equal(skillUploaderName({ createdByName: 'Tyler', createdBy: 'user-id' }), 'Tyler');
    assert.equal(skillUploaderName({ createdBy: 'user-id' }), 'user-id');
});
