import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { LimenAttachmentImage } from './LimenAttachmentImage';

const source = readFileSync(new URL('./LimenAttachmentImage.tsx', import.meta.url), 'utf8');

// 首帧（未跑 useEffect 前）无论 threadId 是否存在都是 loading 态（初始 state 就是
// `!cached`）——真正判定"无 threadId 就失败"的逻辑在 effect 里，SSR 静态渲染跑不到，
// 这里只钉死"不会在首帧就误渲染出图片"，失败态本身在下面用源码接线断言钉死。

test('shows the loading placeholder on the first render, never a bare <img> before content resolves', () => {
    const html = renderToStaticMarkup(
        createElement(LimenAttachmentImage, {
            threadId: null,
            path: '/tmp/a.png',
            filename: 'a.png',
        }),
    );
    assert.match(html, /anticon-loading/);
    assert.doesNotMatch(html, /<img/, 'no image element should render before content resolves');
});

test('a missing threadId is treated as a failure inside the effect (falls back to the filename chip)', () => {
    assert.match(source, /if \(!threadId \|\| !path\) \{\s*\n\s*setLoading\(false\);\s*\n\s*setFailed\(true\);/);
});

test('opens the shared image preview above the floating panel instead of antd Image', () => {
    assert.match(source, /openPreviewModal\(\{[\s\S]*kind: 'image'[\s\S]*zIndex: IMAGE_PREVIEW_Z_INDEX/);
    assert.match(source, /const IMAGE_PREVIEW_Z_INDEX = 3000/);
    assert.doesNotMatch(source, /from 'antd'/);
    assert.doesNotMatch(source, /createPortal/);
});

test('a broken data URL falls back to the filename chip via onError instead of showing a broken image', () => {
    assert.match(source, /onError=\{\(\) => setRenderFailed\(true\)\}/);
    assert.match(source, /if \(failed \|\| !dataUrl \|\| renderFailed\)/);
});
