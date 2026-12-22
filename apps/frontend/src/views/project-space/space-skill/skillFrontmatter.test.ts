import assert from 'node:assert/strict';
import test from 'node:test';
import { parseSkillFrontmatterMetadata } from './skillFrontmatter';

test('parses multiline literal description from SKILL.md frontmatter', () => {
    const content = `---
name: luo-yonghao-perspective
description: |
  罗永浩公开人设中的思维框架：理想主义与商业现实的撕扯、「产品经理式」审美与表达、叙事与注意力、
  自嘲与攻击性并存的话术、失败后公共责任叙事。用于「老罗会怎么说」「罗永浩视角」「理想主义创业者嘴炮」等场景。
  触发词：罗永浩、老罗、龙哥、罗永浩视角、LUO Yonghao perspective。
---

# luo-yonghao-perspective
`;

    const meta = parseSkillFrontmatterMetadata(content);

    assert.equal(meta.name, 'luo-yonghao-perspective');
    assert.equal(
        meta.description,
        '罗永浩公开人设中的思维框架：理想主义与商业现实的撕扯、「产品经理式」审美与表达、叙事与注意力、\n自嘲与攻击性并存的话术、失败后公共责任叙事。用于「老罗会怎么说」「罗永浩视角」「理想主义创业者嘴炮」等场景。\n触发词：罗永浩、老罗、龙哥、罗永浩视角、LUO Yonghao perspective。',
    );
});

test('keeps single-line frontmatter parsing behavior', () => {
    const meta = parseSkillFrontmatterMetadata(`---
name: sqldms-query
display_name: SQL DMS Query
description: "只读 SQL 查询平台技能"
---

body`);

    assert.equal(meta.skillKey, 'sqldms-query');
    assert.equal(meta.name, 'SQL DMS Query');
    assert.equal(meta.description, '只读 SQL 查询平台技能');
});

