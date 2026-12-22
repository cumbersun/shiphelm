import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./BusinessRepositoryModal.tsx', import.meta.url), 'utf8');

test('repository role selector hides aggregate and TO roles', () => {
    assert.match(source, /EXCLUDED_REPOSITORY_ROLE_KEYS = new Set\(\['DEV', 'APP', 'TO'\]\)/);
    assert.match(source, /!EXCLUDED_REPOSITORY_ROLE_KEYS\.has\(option\.value\)/);
});

test('repository role selector uses the development endpoint label', () => {
    assert.match(source, /研发所属端/);
    assert.doesNotMatch(source, /研发 Tag/);
});
