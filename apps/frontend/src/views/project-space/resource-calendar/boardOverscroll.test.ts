import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const css = readFileSync(new URL('../../../index.css', import.meta.url), 'utf8');

test('board scroller keeps horizontal overscroll to itself', () => {
    // 看板横向滚到头继续左滑，overscroll 会传给浏览器 → macOS 触控板双指左滑后退
    const block = css.slice(
        css.indexOf('.resource-calendar-board-scroll {'),
        css.indexOf('.resource-calendar-board-scroll {') + 400,
    );
    assert.match(block, /overscroll-behavior-x: contain;/);
    // 只挡横向：纵向滚动链还要能传给外层
    assert.doesNotMatch(block, /overscroll-behavior: (contain|none);/);
});
