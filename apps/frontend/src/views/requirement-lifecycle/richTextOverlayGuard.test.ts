import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { RICH_TEXT_OVERLAY_SELECTOR } from '../../components/richTextHtml.js';

/** 描述编辑态里「点击外部即保存退出」的所有活跃实现。BoardPage.tsx 和已删除的 BasicInfoTab 不在此列。 */
const GUARD_CALL_SITES = [
    // 需求、任务、项目、BUG、反馈描述共用的行内编辑字段（BUG 详情页不再自带守卫）
    '../../components/rich-text-editor/InlineRichTextField.tsx',
];

test('overlay list covers both antd and Gate UI modals', () => {
    // 图片预览换成 Gate UI Modal 后，只认 .ant-modal-root 会让「看完大图关掉」直接退出编辑
    assert.match(RICH_TEXT_OVERLAY_SELECTOR, /\.ant-modal-root/);
    assert.match(RICH_TEXT_OVERLAY_SELECTOR, /\.mantine-Modal-root/);
    // 编辑器自身的浮层也要在列，否则点下拉、点工具栏都会被判成离开
    for (const cls of ['.w-e-drop-panel', '.w-e-select-list', '.w-e-modal', '.w-e-hover-bar', '.w-e-bar-item-menus-container']) {
        assert.ok(RICH_TEXT_OVERLAY_SELECTOR.includes(cls), `缺少 ${cls}`);
    }
});

test('every guard uses the shared helper instead of its own copy', () => {
    for (const path of GUARD_CALL_SITES) {
        const source = readFileSync(new URL(path, import.meta.url), 'utf8');
        assert.match(source, /isInsideRichTextOverlay\(target\)/, `${path} 没接入共享判定`);
        assert.doesNotMatch(source, /const isInsideRichTextLayer =/, `${path} 又抄了一份本地实现`);
        assert.doesNotMatch(source, /'\.rte-autogrow, \.w-e-toolbar/, `${path} 又硬编码了选择器`);
    }
});

test('the editor blur guard shares the same list', () => {
    const source = readFileSync(new URL('../../components/RichTextEditor.tsx', import.meta.url), 'utf8');
    assert.match(source, /const RICH_TEXT_LAYER_SELECTOR = RICH_TEXT_OVERLAY_SELECTOR;/);
});
