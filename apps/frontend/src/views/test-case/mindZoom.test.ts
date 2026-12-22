import { test } from 'node:test';
import assert from 'node:assert/strict';
import { MIND_ZOOM_STEP, mindZoomStepScale } from './mindZoom';

test('放大一步再缩小一步回到原比例（放大倍率与缩小倍率互为倒数，不再漂移）', () => {
    assert.equal(mindZoomStepScale(1, 1), MIND_ZOOM_STEP);
    assert.equal(mindZoomStepScale(mindZoomStepScale(1, 1), -1), 1, '100% → ＋ → － 应回到 100%');
    const fit = 0.8237; // 「回到顶部」算出的适配比例
    assert.ok(Math.abs(mindZoomStepScale(mindZoomStepScale(fit, 1), -1) - fit) < 1e-12);
    let scale = 1;
    for (let i = 0; i < 3; i += 1) scale = mindZoomStepScale(scale, 1);
    for (let i = 0; i < 3; i += 1) scale = mindZoomStepScale(scale, -1);
    assert.equal(Math.round(scale * 100), 100, '三连放大再三连缩小仍是 100%');
});

test('比例夹在 10%～500%', () => {
    assert.equal(mindZoomStepScale(4, 1), 5);
    assert.equal(mindZoomStepScale(0.12, -1), 0.1);
});
