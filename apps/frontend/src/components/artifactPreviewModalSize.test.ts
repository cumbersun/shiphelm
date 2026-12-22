import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./ArtifactPreviewModal.tsx', import.meta.url), 'utf8');

test('fullscreen preview covers the whole viewport', () => {
    assert.match(source, /width: '100vw',\s*\n\s*maxWidth: '100vw',\s*\n\s*height: '100vh',\s*\n\s*maxHeight: '100vh',/);
    // 铺满就没有圆角，外层 inner 的留白也要去掉，否则四周还留着一圈遮罩
    assert.match(source, /borderRadius: 0,/);
    assert.match(source, /inner: fullscreen \? \{ padding: 0 \} : undefined/);
    assert.match(source, /'--gui-modal-size': fullscreen \? '100vw'/);
});

test('windowed preview leaves 30px above and below', () => {
    assert.match(source, /maxHeight: 'calc\(100vh - 60px\)'/);
    // 不写死弹窗高度：让 HTML 的 iframe 跟着视口长高，弹窗高度仍由内容决定
    assert.doesNotMatch(source, /height: fillViewport/);
    assert.match(source, /h-\[calc\(100vh-204px\)\] min-h-\[360px\]/);
});

test('body fills the remaining height instead of a guessed max-height', () => {
    // header / footer 高度会随文件名换行、按钮增减而变，写死 body 高度必然对不齐；
    // content 做 flex 容器，body 占满剩余空间即可
    assert.match(source, /display: 'flex', flexDirection: 'column'/);
    assert.match(source, /body: \{\s*\n\s*flex: '1 1 auto',\s*\n\s*minHeight: 0,/);
    assert.doesNotMatch(source, /bodyMaxHeight/);
    // 全屏时内容区跟着 body 撑满，不再用写死的 100vh 减法
    assert.doesNotMatch(source, /calc\(100vh-240px\)/);
    // iframe 的 h-full 需要父级有确定高度，滚动容器没有 height 时它会退化成 auto，
    // HTML 预览只剩 min-h 那点高度
});

test('html preview iframe gets the same slim scrollbar as the rest of the app', () => {
    // iframe 是独立文档，index.css 的全局 6px 细滚动条进不去，不注入就是浏览器默认的粗条
    const bodySource = readFileSync(new URL('./ArtifactPreviewBody.tsx', import.meta.url), 'utf8');
    assert.match(bodySource, /::-webkit-scrollbar\{width:6px;height:6px;\}/);
    assert.match(bodySource, /scrollbar-width:thin/);
});

test('fullscreen html drops the body padding so the iframe reaches the edges', () => {
    assert.match(source, /\.\.\.\(fullscreen && isHtml \? \{ padding: 0 \} : null\)/);
});

test('loading placeholder matches the final content height', () => {
    // 打开弹窗时先显示 loading，占位比正文矮的话弹窗会先矮一截再撑开，看着就是一次跳变
    assert.match(source, /const loadingHeightClass = isHtml\s*\n\s*\? htmlBodyHeightClass/);
    assert.match(source, /const htmlBodyHeightClass = fullscreen/);
    assert.doesNotMatch(source, /min-h-\[280px\]'\}`\}>/);
});

test('header stays compact and keeps the close button aligned', () => {
    // 32+16 的上下内边距把标题栏撑到 76px，压到 20+12（总高 60）。
    // 必须走 gate-ui 变量：关闭按钮是 top: var(--gui-modal-header-pt) 定位的，
    // 用 Tailwind 覆盖 padding 会把按钮留在原处，看着偏下。
    assert.match(source, /'--gui-modal-header-pt': '20px',/);
    assert.match(source, /'--gui-modal-header-pb': '12px',/);
    assert.doesNotMatch(source, /!pb-4 !pt-8/);
    assert.doesNotMatch(source, /!pb-3 !pt-5/);
});
