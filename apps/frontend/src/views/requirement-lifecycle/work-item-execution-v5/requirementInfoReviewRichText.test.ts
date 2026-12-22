import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const workspaceSource = readFileSync(
    new URL('./RequirementInfoReviewWorkspace.tsx', import.meta.url),
    'utf8',
);

test('information review edits descriptions with the shared rich-text editor', () => {
    assert.match(workspaceSource, /import \{ RichTextEditor \} from '@\/components\/RichTextEditor'/);
    assert.match(
        workspaceSource,
        /\{canEdit \? \([\s\S]*?<RichTextEditor[\s\S]*?value=\{values\.description\}[\s\S]*?onChange=\{\(html\) => updateValue\('description', html\)\}/,
    );
    assert.doesNotMatch(workspaceSource, /Textarea as GateTextarea/);
});

test('information review safely renders a read-only rich-text description', () => {
    assert.match(workspaceSource, /sanitizeRichTextHtml\(values\.description\)/);
    assert.match(workspaceSource, /dangerouslySetInnerHTML=\{\{ __html: descriptionPreviewHtml \}\}/);
    assert.match(workspaceSource, /projectId=\{values\.projectId \|\| requirement\.projectId\}/);
});

test('information review opens the image preview instead of entering field edit', () => {
    assert.match(workspaceSource, /import \{ previewImageFromEvent \} from '@\/components\/richTextImagePreview';/);
    const previewIdx = workspaceSource.indexOf('previewImageFromEvent(event.target)');
    const editIdx = workspaceSource.indexOf('onEdit?.();', previewIdx);
    assert.ok(previewIdx > 0 && editIdx > previewIdx);
    // 富文本字段即使不可编辑（评审已结束）也要能点开大图，所以不能整块 disabled 掉，
    // 改由 onClick 里判断可编辑性；非富文本字段维持原来的 disabled 行为
    assert.match(workspaceSource, /disabled=\{!editable && displayHtml == null\}/);
    assert.match(workspaceSource, /if \(!editable\) return;\s*\n\s*onEdit\?\.\(\);/);
});
