import assert from 'node:assert/strict';
import test from 'node:test';
import { templateDetailVisibilityForMode } from './templateDetailVisibility';

test('template editor and clone source load all configured skills without visibility filtering', () => {
    assert.equal(templateDetailVisibilityForMode('editor'), undefined);
    assert.equal(templateDetailVisibilityForMode('cloneSource'), undefined);
});

test('template preview only loads public skills', () => {
    assert.equal(templateDetailVisibilityForMode('preview'), 'PUBLIC');
});
