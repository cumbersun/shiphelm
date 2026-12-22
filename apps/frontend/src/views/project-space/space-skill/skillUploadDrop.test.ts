import assert from 'node:assert/strict';
import test from 'node:test';
import { resolveSkillDropUploadMode, skillUploadDisplayName } from './skillUploadDrop';

test('treats dropped folder files as folder upload instead of zip-only validation', () => {
    assert.equal(resolveSkillDropUploadMode([
        { name: 'SKILL.md' },
        { name: 'scripts/run.sh' },
    ]), 'folder');
});

test('treats a single dropped zip as zip upload', () => {
    assert.equal(resolveSkillDropUploadMode([{ name: 'demo.zip' }]), 'zip');
});

test('ignores empty drops', () => {
    assert.equal(resolveSkillDropUploadMode([]), null);
});

test('folder upload display name hides generated zip suffix', () => {
    assert.equal(skillUploadDisplayName({
        mode: 'folder',
        fileName: 'audit-skill.zip',
        folderName: 'audit-skill',
        rootDir: 'audit-skill',
    }), 'audit-skill');
});

test('zip upload display name keeps uploaded zip filename', () => {
    assert.equal(skillUploadDisplayName({
        mode: 'zip',
        fileName: 'audit-skill.zip',
        folderName: 'audit-skill',
        rootDir: 'audit-skill',
    }), 'audit-skill.zip');
});
