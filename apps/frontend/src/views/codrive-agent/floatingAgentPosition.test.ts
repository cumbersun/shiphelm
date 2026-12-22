import assert from 'node:assert/strict';
import test from 'node:test';
import {
    anchorFloatingAgentPosition,
    clampFloatingAgentPosition,
    getDefaultFloatingAgentPosition,
    getFloatingAgentStorageKey,
    measureFloatingAgentLayoutSize,
    parseFloatingAgentAnchoredPosition,
    resolveFloatingAgentAnchoredPosition,
    resolveFloatingAgentOverlayPosition,
    resolveFloatingAgentTooltipPosition,
    serializeFloatingAgentAnchoredPosition,
} from './floatingAgentPosition';

test('defaults to 24px from the viewport right and bottom edges', () => {
    assert.deepEqual(
        getDefaultFloatingAgentPosition({ width: 800, height: 600 }),
        { x: 728, y: 528 },
    );
});

test('clamps all edges to the 12px viewport safety margin', () => {
    const viewport = { width: 800, height: 600 };

    assert.deepEqual(
        clampFloatingAgentPosition({ x: -10, y: -20 }, viewport),
        { x: 12, y: 12 },
    );
    assert.deepEqual(
        clampFloatingAgentPosition({ x: 900, y: 700 }, viewport),
        { x: 740, y: 540 },
    );
});

test('keeps finite coordinates in an extremely small viewport', () => {
    const result = clampFloatingAgentPosition(
        { x: 100, y: 100 },
        { width: 20, height: 20 },
    );

    assert.equal(Number.isFinite(result.x), true);
    assert.equal(Number.isFinite(result.y), true);
    assert.equal(result.x >= 0, true);
    assert.equal(result.y >= 0, true);
});

test('anchors a position to the nearest horizontal/vertical edge by which half it falls in', () => {
    const viewport = { width: 800, height: 600 };
    const ballSize = { width: 48, height: 48 };

    // bottom-right quadrant
    assert.deepEqual(
        anchorFloatingAgentPosition({ x: 700, y: 500 }, viewport, ballSize),
        { horizontalAnchor: 'right', verticalAnchor: 'bottom', distX: 52, distY: 52 },
    );
    // top-left quadrant
    assert.deepEqual(
        anchorFloatingAgentPosition({ x: 20, y: 10 }, viewport, ballSize),
        { horizontalAnchor: 'left', verticalAnchor: 'top', distX: 20, distY: 10 },
    );
    // top-right quadrant
    assert.deepEqual(
        anchorFloatingAgentPosition({ x: 700, y: 10 }, viewport, ballSize),
        { horizontalAnchor: 'right', verticalAnchor: 'top', distX: 52, distY: 10 },
    );
    // bottom-left quadrant
    assert.deepEqual(
        anchorFloatingAgentPosition({ x: 20, y: 500 }, viewport, ballSize),
        { horizontalAnchor: 'left', verticalAnchor: 'bottom', distX: 20, distY: 52 },
    );
});

test('resolves an anchored position back to absolute coordinates that hug the same edge', () => {
    const viewport = { width: 800, height: 600 };
    const ballSize = { width: 48, height: 48 };
    const anchored = {
        horizontalAnchor: 'right' as const,
        verticalAnchor: 'bottom' as const,
        distX: 52,
        distY: 52,
    };

    assert.deepEqual(
        resolveFloatingAgentAnchoredPosition(anchored, viewport, ballSize),
        { x: 700, y: 500 },
    );
});

test('T60 regression: a dragged (anchored) position follows both shrinking and growing the window back', () => {
    const ballSize = { width: 48, height: 48 };
    const original = { width: 1400, height: 900 };
    // 用户真的拖动过，落在右下角附近
    const anchored = anchorFloatingAgentPosition(
        { x: 1328, y: 828 },
        original,
        ballSize,
    );

    // 缩小窗口：应该跟着往里收
    const shrunk = { width: 500, height: 400 };
    const afterShrink = resolveFloatingAgentAnchoredPosition(
        anchored,
        shrunk,
        ballSize,
    );
    assert.equal(afterShrink.x < 500, true);
    assert.equal(afterShrink.y < 400, true);

    // 放大回原来的尺寸：必须精确回到拖动时的原位——这正是 T60 报告过的
    // "缩小时跟随、放大时卡住不跟随" 场景，用绝对坐标 + 单向 clamp 永远做不到，
    // 相对边距锚点在这里应该无条件成立。
    const afterGrowBack = resolveFloatingAgentAnchoredPosition(
        anchored,
        original,
        ballSize,
    );
    assert.deepEqual(afterGrowBack, { x: 1328, y: 828 });
});

test('round-trips versioned anchored positions, migrates legacy v1 absolute coordinates, and rejects invalid cache values', () => {
    const viewport = { width: 800, height: 600 };
    const ballSize = { width: 48, height: 48 };
    const anchored = {
        horizontalAnchor: 'left' as const,
        verticalAnchor: 'top' as const,
        distX: 120,
        distY: 240,
    };

    const raw = serializeFloatingAgentAnchoredPosition(anchored);
    assert.equal(raw, '{"version":2,"horizontalAnchor":"left","verticalAnchor":"top","distX":120,"distY":240}');
    assert.deepEqual(
        parseFloatingAgentAnchoredPosition(raw, viewport, ballSize),
        anchored,
    );

    // v1 遗留数据（绝对坐标）：一次性迁移成锚点，而不是直接拒绝或原样透传。
    assert.deepEqual(
        parseFloatingAgentAnchoredPosition(
            '{"version":1,"x":700,"y":500}',
            viewport,
            ballSize,
        ),
        anchorFloatingAgentPosition({ x: 700, y: 500 }, viewport, ballSize),
    );

    assert.equal(
        parseFloatingAgentAnchoredPosition('{"version":3,"x":1,"y":2}', viewport, ballSize),
        null,
    );
    assert.equal(
        parseFloatingAgentAnchoredPosition('{"version":1,"x":"bad","y":2}', viewport, ballSize),
        null,
    );
    assert.equal(
        parseFloatingAgentAnchoredPosition('broken', viewport, ballSize),
        null,
    );
    assert.equal(
        getFloatingAgentStorageKey('user-1'),
        'codrive.agent.fab.position.user-1',
    );
});

test('places the tooltip above the button and flips below near the top edge', () => {
    const viewport = { width: 800, height: 600 };
    const tooltip = { width: 280, height: 72 };

    assert.deepEqual(
        resolveFloatingAgentTooltipPosition(
            { x: 720, y: 520 },
            viewport,
            tooltip,
        ),
        { x: 508, y: 436, placement: 'top' },
    );
    assert.deepEqual(
        resolveFloatingAgentTooltipPosition(
            { x: 20, y: 12 },
            viewport,
            tooltip,
        ),
        { x: 12, y: 72, placement: 'bottom' },
    );
});

test('places the floating Overlay in the adjacent viewport quadrant', () => {
    const viewport = { width: 1200, height: 900 };
    const overlay = { width: 420, height: 640 };

    assert.deepEqual(
        resolveFloatingAgentOverlayPosition(
            { x: 1128, y: 828 },
            viewport,
            overlay,
        ),
        {
            x: 732,
            y: 212,
            horizontal: 'left',
            vertical: 'top',
            origin: { x: 420, y: 640 },
        },
    );
    assert.deepEqual(
        resolveFloatingAgentOverlayPosition(
            { x: 24, y: 24 },
            viewport,
            overlay,
        ),
        {
            x: 48,
            y: 48,
            horizontal: 'right',
            vertical: 'bottom',
            origin: { x: 0, y: 0 },
        },
    );
});

test('clamps an adjacent Overlay inside a small viewport', () => {
    assert.deepEqual(
        resolveFloatingAgentOverlayPosition(
            { x: 260, y: 180 },
            { width: 320, height: 240 },
            { width: 280, height: 200 },
        ),
        {
            x: 12,
            y: 12,
            horizontal: 'left',
            vertical: 'top',
            origin: { x: 272, y: 192 },
        },
    );
});

test('measures untransformed Overlay layout size during scale animation', () => {
    const scaledElement = {
        offsetWidth: 420,
        offsetHeight: 640,
        getBoundingClientRect: () => ({ width: 67.2, height: 102.4 }),
    };

    assert.deepEqual(
        measureFloatingAgentLayoutSize(scaledElement, {
            width: 420,
            height: 640,
        }),
        { width: 420, height: 640 },
    );
    assert.deepEqual(
        measureFloatingAgentLayoutSize(null, { width: 320, height: 480 }),
        { width: 320, height: 480 },
    );
});
