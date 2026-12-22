import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

// 需求、任务等详情描述共用同一个行内编辑字段，图片预览逻辑只在这里维护。
const fieldSource = readFileSync(new URL('../../../components/rich-text-editor/InlineRichTextField.tsx', import.meta.url), 'utf8');
const panelSource = readFileSync(new URL('./WorkItemExecutionDescriptionPanel.tsx', import.meta.url), 'utf8');

test('task description opens the image preview instead of entering edit mode', () => {
    assert.match(panelSource, /<InlineRichTextField/);
    assert.match(fieldSource, /import \{ previewImageFromEvent \} from '@\/components\/richTextImagePreview';/);
    // 点图片要先被预览拦下：不拦的话点一下直接进编辑态，大图永远打不开
    const editableIdx = fieldSource.indexOf('aria-label={ariaLabel}');
    const previewIdx = fieldSource.indexOf('previewImageFromEvent(event.target)', editableIdx);
    const editIdx = fieldSource.indexOf('startEditing(event.currentTarget', previewIdx);
    assert.ok(editableIdx > 0 && previewIdx > editableIdx && editIdx > previewIdx);
    // 只读时也要能看大图
    const readOnlyIdx = fieldSource.indexOf('if (readOnly) {');
    assert.ok(readOnlyIdx > 0 && fieldSource.indexOf('previewImageFromEvent(event.target)', readOnlyIdx) > readOnlyIdx);
});

test('image preview helper lives in one shared module', () => {
    assert.doesNotMatch(fieldSource, /function previewImageFromEvent/);
    assert.doesNotMatch(panelSource, /function previewImageFromEvent/);
});
