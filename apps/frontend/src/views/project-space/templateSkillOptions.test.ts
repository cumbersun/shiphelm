import assert from 'node:assert/strict';
import test from 'node:test';
import { templateSkillOptions, templateSkillVisibilityLabel } from './templateSkillOptions';

test('templateSkillOptions keeps SkillHub returned skills', () => {
    const skills = templateSkillOptions([
        {
            skillId: 'skill-1',
            skillKey: 'gate-zh-precision-lark-audit',
            name: 'gate-zh-precision-lark-audit',
            displayName: 'Lark Audit',
            visibility: 'USERS_GRANTS',
        },
        {
            skillId: 'skill-2',
            skillKey: 'private-skill',
            name: 'private-skill',
            displayName: 'Private Skill',
            visibility: 'PRIVATE',
        },
    ]);

    assert.deepEqual(skills.map((skill) => skill.skillKey), ['gate-zh-precision-lark-audit', 'private-skill']);
    assert.equal(skills[0].id, 'skill-1');
});

test('templateSkillOptions also accepts legacy /api/skills ids', () => {
    const skills = templateSkillOptions([
        {
            id: 'legacy-skill-1',
            skillKey: 'legacy-public-skill',
            name: 'Legacy Public Skill',
            visibility: 'PUBLIC',
        },
    ]);

    assert.deepEqual(skills.map((skill) => skill.id), ['legacy-skill-1']);
});

test('templateSkillVisibilityLabel maps skill visibility to maturity labels', () => {
    assert.equal(templateSkillVisibilityLabel('PRIVATE'), '个人级');
    assert.equal(templateSkillVisibilityLabel('USERS_GRANTS'), '个人级');
    assert.equal(templateSkillVisibilityLabel('PUBLIC'), '组织级');
    assert.equal(templateSkillVisibilityLabel('UNKNOWN'), '');
    assert.equal(templateSkillVisibilityLabel(undefined), '');
});
