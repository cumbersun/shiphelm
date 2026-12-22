import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./project-manage/detail/tabs/ProjectMembersPanel.tsx', import.meta.url), 'utf8');

test('keeps selected project members in Gate UI data while role and search options change', () => {
    assert.match(source, /memberType !== 'PARTICIPANT' && memberType !== 'WATCHER'/);
    assert.match(source, /options\.set\(userId/);
    assert.match(source, /data=\{pickerOptions\.dataOptions\.map/);
    assert.match(source, /visibleOptionIds\.has/);
    assert.match(source, /optionById\.get\(userId\) \?\? \{ value: userId, label: userId \}/);
});

test('keeps member picker dropdown open after selecting a person', () => {
    assert.match(source, /dropdownOpened=\{dropdownOpened\}/);
    assert.match(source, /setDropdownOpened\(true\)/);
    assert.doesNotMatch(source, /resetKey=/);
});
