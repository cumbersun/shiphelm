import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const apiSource = readFileSync(new URL('../../../api/spaceSkillApi.ts', import.meta.url), 'utf8');
const tabSource = readFileSync(new URL('./SpaceSkillManagementTab.tsx', import.meta.url), 'utf8');

test('delete skill mutation does not refetch deleted skill detail', () => {
    const deleteHook = apiSource.slice(
        apiSource.indexOf('export function useGlobalDeleteSkillMutation()'),
        apiSource.indexOf('export async function uploadGlobalSkillFiles'),
    );

    assert.match(deleteHook, /removeQueries\(\{ queryKey: globalSkillDetailQueryKey\(skillId\) \}\)/);
    assert.doesNotMatch(deleteHook, /invalidate\(\)/);
});

test('delete action leaves skill detail before sending delete request', () => {
    assert.match(
        tabSource,
        /setSelectedSkillId\(null\);\s+setDetailDrawerOpen\(false\);\s+await deleteSkill\.mutateAsync\(deleteTarget\.skillId\);/,
    );
});

test('closing delete confirmation keeps the Skill detail drawer open', () => {
    assert.match(tabSource, /if \(editTarget \|\| useInTaskSkill \|\| deleteTarget\) return;/);
});
