import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const pageSource = readFileSync(new URL('./CreateRequirementPage.tsx', import.meta.url), 'utf8');
const sidebarSource = readFileSync(new URL('./CreateRequirementSidebar.tsx', import.meta.url), 'utf8');

test('hides the remove action and blocks deletion for required requirement roles', () => {
    assert.match(
        sidebarSource,
        /onDelete=\{isRequirementParticipantRoleRemovable\(participantRole\)[\s\S]*?\? \(\) => onRemoveParticipantRole\(participantRole\.role\)[\s\S]*?: undefined\}/,
    );
    assert.match(
        pageSource,
        /if \(participantRole && !isRequirementParticipantRoleRemovable\(participantRole\)\) return;/,
    );
});

test('validates required participant roles before creating a requirement', () => {
    assert.match(
        sidebarSource,
        /rules=\{participantRole\.required[\s\S]*?请选择 \$\{getRequirementParticipantRoleLabel\(participantRole\.role\)\} 参与人/,
    );
    assert.match(
        pageSource,
        /findMissingRequiredRequirementParticipantRole\(values\.participants \?\? \{\}\)/,
    );
});
