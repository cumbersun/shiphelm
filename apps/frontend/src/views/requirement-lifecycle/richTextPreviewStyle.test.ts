import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const css = readFileSync(new URL('../../components/RichTextEditor.css', import.meta.url), 'utf8');

/** 富文本只读展示的所有活跃调用点。BoardPage.tsx 和已删除的 BasicInfoTab 不在此列。 */
const CALL_SITES = [
    '../requirement-lifecycle/RequirementDescriptionPanelV5.tsx',
    '../requirement-lifecycle/work-item-execution-v5/WorkItemExecutionDescriptionPanel.tsx',
    '../requirement-lifecycle/work-item-execution-v5/RequirementInfoReviewWorkspace.tsx',
    '../project-space/bugs/ProjectSpaceBugDetailPage.tsx',
];

test('the shared stylesheet owns headings, lists, tables and quotes', () => {
    assert.match(css, /\.rich-text-html-content \{[\s\S]*?font-size: 13px;[\s\S]*?line-height: 1\.5;/);
    assert.match(css, /\.rich-text-html-content h1 \{ font-size: 24px; \}/);
    assert.match(css, /\.rich-text-html-content h2 \{ font-size: 20px; \}/);
    assert.match(css, /\.rich-text-html-content h3 \{ font-size: 17px; \}/);
    assert.match(css, /\.rich-text-html-content ul \{[\s\S]*?list-style: disc;/);
    assert.match(css, /\.rich-text-html-content ol \{[\s\S]*?list-style: decimal;/);
    assert.match(css, /\.rich-text-html-content blockquote \{[\s\S]*?border-left: 4px solid/);
    assert.match(css, /\.rich-text-html-content table \{[\s\S]*?border-collapse: collapse;/);
    assert.match(css, /\.rich-text-html-content td,\s*\n\.rich-text-html-content th \{[\s\S]*?border: 1px solid/);
});

test('images are zoomable and no CSS cap overrides resized dimensions', () => {
    assert.match(css, /\.rich-text-html-content img \{[\s\S]*?cursor: zoom-in;/);
    // max-height 会把拉伸后（带 width/height）的图片压回限高，只填横向——不允许再出现
    assert.doesNotMatch(css, /rich-text-html-content img \{[^}]*max-height/);
});

test('no call site re-declares rich text styles locally', () => {
    for (const path of CALL_SITES) {
        const source = readFileSync(new URL(path, import.meta.url), 'utf8');
        const previewBlocks = source.split('RICH_TEXT_HTML_').slice(1);
        for (const block of previewBlocks) {
            const head = block.slice(0, 400);
            // 六份重复副本正是这么长出来的，别让它们再回来
            assert.doesNotMatch(head, /\[&_h1\]:|\[&_ul\]:|\[&_ol\]:|\[&_table\]:|\[&_blockquote\]:|\[&_td\]:|\[&_th\]:/, `${path} 又叠了局部富文本样式`);
            assert.doesNotMatch(head, /\[&_img\]:/, `${path} 又叠了局部图片样式`);
        }
    }
});

test('editor toolbar hover follows the Gate theme, not the legacy accent', () => {
    // --app-accent 是旧变量（紫蓝），hover 到工具栏按钮上跟界面主题对不上
    assert.match(css, /--w-e-toolbar-active-bg-color:\s*var\(--color-cmpt-button-soft, var\(--app-surface-alt\)\);/);
    assert.match(css, /--w-e-toolbar-active-color:\s*var\(--color-text-text-primary, var\(--app-text\)\);/);
    assert.doesNotMatch(css, /--w-e-toolbar-active-color:\s*var\(--app-accent\);/);
});

test('editor images keep WangEditor-written dimensions; no max-height cap', () => {
    assert.doesNotMatch(css, /data-slate-editor\] img \{[^}]*max-height/);
    // 编辑态点图片同样打开大图预览，光标要和只读态一致
    assert.match(
        css,
        /\.w-e-text-container \[data-slate-editor\] img \{[\s\S]*?cursor: zoom-in;/,
    );
});
