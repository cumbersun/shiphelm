import assert from 'node:assert/strict';
import test from 'node:test';
import {
    createAgentFloatingOverlayResizeController,
    resizeAgentFloatingOverlayRect,
    type AgentFloatingOverlayRect,
    type AgentFloatingOverlayResizeDirection,
    type AgentFloatingOverlayResizePointerInput,
} from './agentFloatingOverlayResize';

const viewport = { width: 1440, height: 1000 };
const start: AgentFloatingOverlayRect = {
    position: { x: 300, y: 120 },
    size: { width: 420, height: 640 },
};

function pointer(
    pointerId: number,
    clientX: number,
    clientY: number,
    button = 0,
): AgentFloatingOverlayResizePointerInput {
    return { pointerId, clientX, clientY, button };
}

test('resizes from southeast while keeping the top-left position fixed', () => {
    assert.deepEqual(
        resizeAgentFloatingOverlayRect(
            start,
            'se',
            { x: 100, y: 100 },
            viewport,
        ),
        {
            position: { x: 300, y: 120 },
            size: { width: 520, height: 740 },
        },
    );
});

test('resizes from northwest while keeping the opposite edges fixed', () => {
    assert.deepEqual(
        resizeAgentFloatingOverlayRect(
            start,
            'nw',
            { x: -100, y: -80 },
            viewport,
        ),
        {
            position: { x: 200, y: 40 },
            size: { width: 520, height: 720 },
        },
    );
});

test('clamps minimums, configured maximums, and viewport safety margins', () => {
    assert.deepEqual(
        resizeAgentFloatingOverlayRect(
            start,
            'e',
            { x: -300, y: 0 },
            viewport,
        ),
        start,
    );
    assert.deepEqual(
        resizeAgentFloatingOverlayRect(
            start,
            'w',
            { x: -500, y: 0 },
            viewport,
        ),
        {
            position: { x: 57.60000000000002, y: 120 },
            size: { width: 662.4, height: 640 },
        },
    );
    assert.deepEqual(
        resizeAgentFloatingOverlayRect(
            start,
            'n',
            { x: 0, y: -500 },
            viewport,
        ),
        {
            position: { x: 300, y: 12 },
            size: { width: 420, height: 748 },
        },
    );
    assert.deepEqual(
        resizeAgentFloatingOverlayRect(
            {
                position: { x: 1000, y: 300 },
                size: { width: 420, height: 640 },
            },
            'se',
            { x: 100, y: 100 },
            viewport,
        ),
        {
            position: { x: 1000, y: 300 },
            size: { width: 428, height: 688 },
        },
    );
});

function createHarness() {
    let rect: AgentFloatingOverlayRect = {
        position: { ...start.position },
        size: { ...start.size },
    };
    const phases: Array<AgentFloatingOverlayResizeDirection | null> = [];
    const commits: AgentFloatingOverlayRect[] = [];
    const controller = createAgentFloatingOverlayResizeController({
        getRect: () => rect,
        resizeRect: (initial, direction, delta) =>
            resizeAgentFloatingOverlayRect(
                initial,
                direction,
                delta,
                viewport,
            ),
        onPhaseChange: (direction) => phases.push(direction),
        onRectChange: (next) => {
            rect = next;
        },
        onCommit: (next) => commits.push(next),
    });

    return {
        controller,
        phases,
        commits,
        get rect() {
            return rect;
        },
    };
}

test('controller tracks one primary pointer and commits the final rectangle once', () => {
    const harness = createHarness();

    assert.equal(
        harness.controller.pointerDown('se', pointer(1, 720, 760, 2)),
        false,
    );
    assert.equal(
        harness.controller.pointerDown('se', pointer(1, 720, 760)),
        true,
    );
    assert.equal(
        harness.controller.pointerDown('nw', pointer(2, 300, 120)),
        false,
    );
    assert.equal(
        harness.controller.pointerMove(pointer(2, 820, 860)),
        false,
    );
    assert.equal(
        harness.controller.pointerMove(pointer(1, 820, 860)),
        true,
    );
    assert.deepEqual(harness.rect, {
        position: { x: 300, y: 120 },
        size: { width: 520, height: 740 },
    });
    assert.equal(harness.controller.pointerUp(2), 'ignored');
    assert.equal(harness.controller.pointerUp(1), 'resized');
    assert.deepEqual(harness.commits, [harness.rect]);
    assert.deepEqual(harness.phases, ['se', null]);
});

test('pointer cancel restores the starting rectangle without persistence', () => {
    const harness = createHarness();

    harness.controller.pointerDown('nw', pointer(1, 300, 120));
    harness.controller.pointerMove(pointer(1, 200, 40));
    assert.notDeepEqual(harness.rect, start);

    assert.equal(harness.controller.pointerCancel(1), 'cancelled');
    assert.deepEqual(harness.rect, start);
    assert.deepEqual(harness.commits, []);
    assert.deepEqual(harness.phases, ['nw', null]);
});

test('dispose cancels an active resize and releases the pointer', () => {
    const harness = createHarness();

    harness.controller.pointerDown('se', pointer(1, 720, 760));
    harness.controller.pointerMove(pointer(1, 820, 860));
    harness.controller.dispose();

    assert.deepEqual(harness.rect, start);
    assert.deepEqual(harness.commits, []);
    assert.deepEqual(harness.phases, ['se', null]);
    assert.equal(
        harness.controller.pointerMove(pointer(1, 900, 900)),
        false,
    );
});
