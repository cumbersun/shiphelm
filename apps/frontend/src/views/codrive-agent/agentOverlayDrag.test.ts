import assert from 'node:assert/strict';
import test from 'node:test';
import { clampFloatingAgentPosition } from './floatingAgentPosition';
import {
    createAgentOverlayDragController,
    type AgentOverlayDragPhase,
    type AgentOverlayPointerInput,
} from './agentOverlayDrag';

function pointer(
    pointerId: number,
    clientX: number,
    clientY: number,
    button = 0,
): AgentOverlayPointerInput {
    return { pointerId, clientX, clientY, button };
}

function createHarness() {
    let position = { x: 100, y: 120 };
    const phases: AgentOverlayDragPhase[] = [];
    const controller = createAgentOverlayDragController({
        getPosition: () => position,
        constrainPosition: (next) =>
            clampFloatingAgentPosition(
                next,
                { width: 800, height: 600 },
                { width: 300, height: 240 },
            ),
        onPhaseChange: (phase) => phases.push(phase),
        onPositionChange: (next) => {
            position = next;
        },
    });

    return {
        controller,
        phases,
        get position() {
            return position;
        },
    };
}

test('starts immediately and preserves the pointer grab offset', () => {
    const harness = createHarness();

    assert.equal(
        harness.controller.pointerDown(pointer(1, 140, 160)),
        true,
    );
    assert.equal(harness.controller.getPhase(), 'dragging');
    harness.controller.pointerMove(pointer(1, 240, 260));

    assert.deepEqual(harness.position, { x: 200, y: 220 });
    assert.deepEqual(harness.phases, ['dragging']);
});

test('constrains movement and ignores secondary or foreign pointers', () => {
    const harness = createHarness();

    assert.equal(
        harness.controller.pointerDown(pointer(1, 0, 0, 2)),
        false,
    );
    harness.controller.pointerDown(pointer(1, 140, 160));
    assert.equal(
        harness.controller.pointerMove(pointer(2, 500, 500)),
        false,
    );
    harness.controller.pointerMove(pointer(1, -500, -500));

    assert.deepEqual(harness.position, { x: 12, y: 12 });
});

test('pointer up, cancel, and dispose return to idle', () => {
    const harness = createHarness();

    harness.controller.pointerDown(pointer(1, 140, 160));
    assert.equal(harness.controller.pointerUp(1), 'dragged');
    assert.equal(harness.controller.getPhase(), 'idle');

    harness.controller.pointerDown(pointer(2, 140, 160));
    assert.equal(harness.controller.pointerCancel(2), 'cancelled');
    assert.equal(harness.controller.getPhase(), 'idle');

    harness.controller.pointerDown(pointer(3, 140, 160));
    harness.controller.dispose();
    assert.equal(harness.controller.getPhase(), 'idle');
    assert.deepEqual(harness.phases, [
        'dragging',
        'idle',
        'dragging',
        'idle',
        'dragging',
        'idle',
    ]);
});
