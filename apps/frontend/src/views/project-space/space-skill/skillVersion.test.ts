import assert from 'node:assert/strict';
import test from 'node:test';
import { isSkillVersionInputValid, nextSkillVersion, normalizeSkillVersion, skillVersionLabel } from './skillVersion';

test('normalizes skill versions to v-prefixed two numeric parts', () => {
    assert.equal(normalizeSkillVersion('1.1'), 'v1.1');
    assert.equal(normalizeSkillVersion('v1.1'), 'v1.1');
    assert.equal(normalizeSkillVersion('1.0.1'), 'v1.1');
    assert.equal(normalizeSkillVersion('v1.0.5'), 'v1.5');
    assert.equal(normalizeSkillVersion('v2.1.0'), 'v2.1');
    assert.equal(normalizeSkillVersion(''), 'v1.0');
});

test('increments skill versions by second segment', () => {
    assert.equal(nextSkillVersion('v1.0'), 'v1.1');
    assert.equal(nextSkillVersion('v1.9'), 'v1.10');
    assert.equal(nextSkillVersion('v1.0.1'), 'v1.2');
    assert.equal(nextSkillVersion('v1.0.5'), 'v1.6');
    assert.equal(nextSkillVersion('v2.1.0'), 'v2.2');
    assert.equal(nextSkillVersion('v1.99'), 'v2.0');
});

test('uses the same normalized version label in cards and details', () => {
    assert.equal(skillVersionLabel('1.1'), 'v1.1');
    assert.equal(skillVersionLabel('v1.0.1'), 'v1.1');
});

test('rejects overlong skill version input before it reaches version history', () => {
    assert.equal(isSkillVersionInputValid('v1.0'), true);
    assert.equal(isSkillVersionInputValid('v1.10'), true);
    assert.equal(isSkillVersionInputValid('1.0'), false);
    assert.equal(isSkillVersionInputValid('1.0.1'), false);
    assert.equal(isSkillVersionInputValid('v1.100'), false);
    assert.equal(isSkillVersionInputValid('v100.0'), false);
    assert.equal(isSkillVersionInputValid('v1234.0'), false);
    assert.equal(isSkillVersionInputValid(`v${'9'.repeat(80)}.0`), false);
    assert.equal(isSkillVersionInputValid('随便输入一段很长很长的版本号'), false);
});

test('keeps labels short for malformed historical skill versions', () => {
    assert.equal(skillVersionLabel(`v${'9'.repeat(80)}.0.1`), 'v1.1');
    assert.ok(skillVersionLabel(`v${'9'.repeat(80)}.${'8'.repeat(80)}.${'7'.repeat(80)}`).length <= 8);
});
