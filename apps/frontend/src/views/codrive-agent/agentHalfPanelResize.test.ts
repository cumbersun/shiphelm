import assert from 'node:assert/strict';
import test from 'node:test';
import {
    AGENT_HALF_WIDTH_DEFAULT_RATIO,
    AGENT_HALF_WIDTH_MAX_RATIO,
    AGENT_HALF_WIDTH_MIN_RATIO,
    clampAgentHalfWidthRatio,
    createAgentHalfPanelResizeController,
    getAgentHalfWidthRatio,
    type AgentHalfPanelResizePointerInput,
} from './agentHalfPanelResize';

function pointer(
    pointerId: number,
    clientX: number,
    button = 0,
): AgentHalfPanelResizePointerInput {
    return { pointerId, clientX, button };
}

test('defaults to 50% and clamps width to the approved 35%–60% range', () => {
    assert.equal(AGENT_HALF_WIDTH_DEFAULT_RATIO, 0.5);
    assert.equal(AGENT_HALF_WIDTH_MIN_RATIO, 0.35);
    assert.equal(AGENT_HALF_WIDTH_MAX_RATIO, 0.6);
    assert.equal(clampAgentHalfWidthRatio(-1), 0.35);
    assert.equal(clampAgentHalfWidthRatio(0.42), 0.42);
    assert.equal(clampAgentHalfWidthRatio(2), 0.6);
    assert.equal(clampAgentHalfWidthRatio(Number.NaN), 0.5);
});

test('calculates docked width from the pointer distance to the viewport right edge', () => {
    assert.equal(getAgentHalfWidthRatio(900, 1200), 0.35);
    assert.equal(getAgentHalfWidthRatio(720, 1200), 0.4);
    assert.equal(getAgentHalfWidthRatio(120, 1200), 0.6);
    assert.equal(getAgentHalfWidthRatio(200, 0), 0.5);
});

test('resize controller tracks only the active primary pointer', () => {
    const ratios: number[] = [];
    const controller = createAgentHalfPanelResizeController({
        getViewportWidth: () => 1200,
        onRatioChange: (ratio) => ratios.push(ratio),
    });

    assert.equal(controller.pointerDown(pointer(1, 600, 2)), false);
    assert.equal(controller.pointerDown(pointer(1, 600)), true);
    assert.equal(controller.pointerDown(pointer(2, 600)), false);
    assert.equal(controller.pointerMove(pointer(2, 720)), false);
    assert.equal(controller.pointerMove(pointer(1, 720)), true);
    assert.deepEqual(ratios, [0.4]);
    assert.equal(controller.pointerUp(2), false);
    assert.equal(controller.pointerUp(1), true);
    assert.equal(controller.pointerMove(pointer(1, 660)), false);
});

test('resize controller releases cancellation and disposal state', () => {
    const controller = createAgentHalfPanelResizeController({
        getViewportWidth: () => 1200,
        onRatioChange: () => undefined,
    });

    controller.pointerDown(pointer(1, 600));
    assert.equal(controller.pointerCancel(1), true);
    assert.equal(controller.pointerCancel(1), false);

    controller.pointerDown(pointer(2, 600));
    controller.dispose();
    assert.equal(controller.pointerMove(pointer(2, 720)), false);
});
