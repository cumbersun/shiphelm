import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./BoardPageV5.tsx', import.meta.url), 'utf8');

test('hides and blocks the delete action for the PD role in requirement details', () => {
    assert.match(
        source,
        /!readOnly && isRequirementParticipantRoleRemovable\(roleKey, regularTemplate\)/,
    );
    assert.match(
        source,
        /const handleDeleteParticipantRole = \(roleKey: string\) => \{[\s\S]*?if \(!isRequirementParticipantRoleRemovable\(roleKey, regularTemplate\)\) return;/,
    );
    assert.match(
        source,
        /const removedRequiredRole = [\s\S]*?!isRequirementParticipantRoleRemovable\(roleKey, regularTemplate\)/,
    );
});

test('blocks saving requirement details without a PD participant', () => {
    assert.match(
        source,
        /findMissingRequiredRequirementParticipantRole\([\s\S]*?draftOverride,/,
    );
    assert.match(
        source,
        /请选择 \$\{getRequirementParticipantRoleLabel\(missingRequiredRole\)\} 参与人/,
    );
});

test('lets legacy requirements choose a PD participant before saving the restored role', () => {
    assert.match(
        source,
        /const missingRequiredRole = findMissingRequiredRequirementParticipantRole\(nextDraft\);[\s\S]*?if \(missingRequiredRole === normalizedRoleKey\) \{[\s\S]*?applyParticipantDraftState\(nextDraft, nextVisibleRoles\);[\s\S]*?setEditingParticipantRole\(normalizedRoleKey\);[\s\S]*?setParticipantDropdownRole\(normalizedRoleKey\);[\s\S]*?return;/,
    );
    assert.match(
        source,
        /const hasRoleDelta = [\s\S]*?const hasStructuralChanges = hasRequirementParticipantDraftChanges\([\s\S]*?if \(!hasRoleDelta && !hasStructuralChanges\) \{[\s\S]*?return true;[\s\S]*?\}/,
    );
});
