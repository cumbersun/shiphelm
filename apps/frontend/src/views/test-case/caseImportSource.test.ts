import { test } from 'node:test';
import assert from 'node:assert/strict';
import { detectImportSource } from './caseImportSource';

test('单行链接 / 编号才按来源链接识别', () => {
    assert.equal(detectImportSource('https://project.larksuite.com/gate/testcase/detail/24821244?x=1'), 'MEEGLE');
    assert.equal(detectImportSource('  https://meegle.example.com/case/detail/1\n'), 'MEEGLE', '首尾空白不影响');
    assert.equal(detectImportSource('24821244'), 'MEEGLE', '纯数字 set_id');
    assert.equal(detectImportSource('https://one.gateio.tech/api/v1/case-mindmap/MM-abc'), 'QCINFRA');
    assert.equal(detectImportSource('/api/v1/case-mindmap/MM-abc'), 'QCINFRA');
});

test('多行 Markdown 一律按正文，哪怕里面提到 meegle、detail、one.gateio.tech', () => {
    const md = [
        '# REQ-3882 / SOC-519 测试用例集',
        '',
        '来源：[Multica](https://multica.example.com/issues/SOC-519)；[PRD](https://project.larksuite.com/x/detail/1)',
        '',
        '### TC-001 进入聚合话题详情页',
        '- 优先级：P0',
        '- 涉及接口：`POST /admin/v1/topic/detail`，参考 one.gateio.tech',
    ].join('\n');
    assert.equal(detectImportSource(md), 'MARKDOWN');
    assert.equal(detectImportSource('meegle detail 用例集'), 'MARKDOWN', '单行但有空白也是正文');
    assert.equal(detectImportSource(''), 'MARKDOWN');
    assert.equal(detectImportSource('12345'), 'MARKDOWN', '不足 6 位不当 set_id');
});
