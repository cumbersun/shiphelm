import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./RichTextEditor.tsx', import.meta.url), 'utf8');
const previewModalSource = readFileSync(new URL('../ui/PreviewModal.tsx', import.meta.url), 'utf8');
const requirementCreateSource = readFileSync(
    new URL('../views/requirement-create/CreateRequirementPage.tsx', import.meta.url),
    'utf8',
);
const bugCreateSource = readFileSync(
    new URL('../views/project-space/bugs/BugCreateModal.tsx', import.meta.url),
    'utf8',
);

test('keeps toolbar image file picker inside the editor container for drawer compatibility', () => {
    assert.match(source, /customBrowseAndUpload/);
    assert.match(source, /browseImagesInContainer/);
    assert.match(source, /container\.appendChild\(input\)/);
    assert.match(source, /WangEditor 默认把 <input type="file"> 挂到 document\.body/);
});

test('image preview reuses the global modal so it stays above drawers', () => {
    // 编辑态原本自建了一个 antd Modal + 裸 img，只能看不能缩放；
    // 改用只读态那套全局预览，滚轮缩放 / 拖拽 / 双击复位一并拿到
    assert.match(source, /openPreviewModal\(\{ url: src, fileName: target\.alt \|\| undefined, kind: 'image' \}\)/);
    assert.doesNotMatch(source, /<Modal\b/);
    assert.doesNotMatch(source, /previewSrc/);
    // 全局预览默认 z-index 2000，与原来的 contentPreview 同级，仍高于抽屉
    assert.match(previewModalSource, /zIndex = 2000/);
    // 预览挂在 mousedown 判定 + click 打开：拦掉事件会让 Slate 收不到点击，
    // 图片进不了选中态，WangEditor 的拉伸手柄就没了——不许 preventDefault/stopPropagation
    assert.match(source, /handleDocumentMousedown/);
    assert.match(source, /w-e-selected-image-container/);
});

test('ignores toolbar interactions and container-internal blank clicks when deciding whether blur left the editor', () => {
    assert.match(source, /relatedTarget/);
    assert.match(source, /RICH_TEXT_LAYER_SELECTOR/);
    assert.match(source, /container\.contains\(next\)/);
    assert.match(source, /onMouseDownCapture/);
    assert.match(source, /mousedownInsideRef/);
    assert.match(source, /document\.activeElement/);
    assert.match(source, /container\.contains\(active\)/);
    // 图片预览弹窗抢走焦点不代表离开编辑：少了这两条，看完大图关掉就会退出编辑态
    assert.match(source, /if \(usePreviewModalStore\.getState\(\)\.open\) return;/);
    assert.match(source, /active instanceof Element && active\.closest\(RICH_TEXT_LAYER_SELECTOR\)/);
    // 浮层清单已收敛到 richTextHtml.ts，内容由 richTextOverlayGuard.test.ts 把关
    assert.match(source, /const RICH_TEXT_LAYER_SELECTOR = RICH_TEXT_OVERLAY_SELECTOR;/);
    // 抑制容器内空白点击的失焦时，必须把焦点还给编辑器，否则后续点击外部不再触发
    // blur，导致保存永不执行。
    assert.match(source, /editorRef\.current\?\.focus\(\)/);
    assert.doesNotMatch(source, /suppressBlurRef/);
});

test('shares the elevated image preview across requirement and BUG creation', () => {
    assert.match(requirementCreateSource, /<RichTextEditor\b/);
    assert.match(bugCreateSource, /<RichTextEditor\b/);
});

test('aligns todo checkbox with the first line of task text', () => {
    const css = readFileSync(new URL('./RichTextEditor.css', import.meta.url), 'utf8');
    assert.match(css, /div:has\(> span > input\[type="checkbox"\]\)/);
    assert.match(css, /align-items: center/);
    assert.doesNotMatch(css, /margin-top: calc\(\(1lh - 1em\) \/ 2\)/);
});

test('keeps read-only code blocks inside the container with horizontal scroll', () => {
    const css = readFileSync(new URL('./RichTextEditor.css', import.meta.url), 'utf8');
    assert.match(css, /\.rich-text-html-content pre \{[^}]*max-width: 100%/);
    assert.match(css, /\.rich-text-html-content pre \{[^}]*overflow-x: auto/);
    assert.match(css, /\.rich-text-html-content pre \{[^}]*background: var\(--app-surface-alt\)/);
});

test('enables table hover actions for deleting and editing tables', () => {
    assert.match(source, /DEFAULT_TABLE_HOVERBAR_KEYS/);
    assert.match(source, /table:\s*\{\s*menuKeys:\s*DEFAULT_TABLE_HOVERBAR_KEYS\s*\}/);
});

test('uses the shared subtle and strong borders for the compact boxed editor', () => {
    const css = readFileSync(new URL('./RichTextEditor.css', import.meta.url), 'utf8');
    assert.match(source, /rte-boxed/);
    assert.match(css, /\.rte-autogrow\.rte-boxed \{[^}]*border: 1px solid var\(--color-line-border-subtle\)/);
    assert.match(css, /\.rte-autogrow\.rte-boxed:hover,\s*\.rte-autogrow\.rte-boxed:focus-within \{[^}]*border-color: var\(--color-line-border-strong\)/);
});

test('registers the official markdown plugin once, before any editor is created', () => {
    assert.match(source, /import markdownModule from '@wangeditor\/plugin-md';/);
    assert.match(source, /Boot\.registerModule\(markdownModule\)/);
    // Boot 不做去重：重复注册会把 insertText / insertBreak 再包一层，
    // 输入一个空格会触发两次 markdown 转换。HMR 会重新执行模块，所以标记挂在 globalThis 上
    assert.match(source, /globalThis[\s\S]{0,240}Boot\.registerModule\(markdownModule\)/);
    // 必须在建编辑器之前注册，塞进组件或 effect 里已经晚了
    assert.doesNotMatch(source, /useEffect\([\s\S]{0,200}Boot\.registerModule/);
});

test('pre-bundles the markdown plugin so its UMD build resolves as ESM', () => {
    // 插件产物是 UMD，package.json 的 module 字段也指向同一个文件。不列进
    // optimizeDeps 时，dev server 会在首次遇到它时中途重新预构建，正在进行的
    // 动态 import 直接失败（Failed to fetch dynamically imported module）。
    const viteConfig = readFileSync(new URL('../../vite.config.ts', import.meta.url), 'utf8');
    assert.match(viteConfig, /'@wangeditor\/plugin-md',/);
});
