import assert from 'node:assert/strict';
import test from 'node:test';
import {
    REQUIREMENT_DESCRIPTION_TEMPLATE,
    isRequirementDescriptionTemplate,
} from './requirementDescriptionTemplate.js';

test('template keeps the agreed headings and bullets', () => {
    const text = REQUIREMENT_DESCRIPTION_TEMPLATE.replace(/<[^>]*>/g, '\n');
    ['背景', '原始需求：', '要解决的问题：', '初步方案', '计划怎么解决：（1～2 句话）']
        .forEach((line) => assert.ok(text.includes(line), `模板缺少「${line}」`));
});

test('recognizes the untouched template as untouched', () => {
    assert.equal(isRequirementDescriptionTemplate(REQUIREMENT_DESCRIPTION_TEMPLATE), true);
    // 编辑器回写的 HTML 会带上自己的属性和空白，比较要落到纯文本
    assert.equal(
        isRequirementDescriptionTemplate(
            REQUIREMENT_DESCRIPTION_TEMPLATE.replace(/<p>/g, '<p data-slate-node="element">'),
        ),
        true,
    );
    assert.equal(isRequirementDescriptionTemplate(''), false);
});

test('any real content makes it no longer the template', () => {
    assert.equal(
        isRequirementDescriptionTemplate(`${REQUIREMENT_DESCRIPTION_TEMPLATE}<p>补充了背景</p>`),
        false,
    );
    // 只在某一条后面补了内容也算填过
    assert.equal(
        isRequirementDescriptionTemplate(REQUIREMENT_DESCRIPTION_TEMPLATE.replace('原始需求：', '原始需求：老板要的')),
        false,
    );
    assert.equal(isRequirementDescriptionTemplate('<p>随便写的</p>'), false);
});
