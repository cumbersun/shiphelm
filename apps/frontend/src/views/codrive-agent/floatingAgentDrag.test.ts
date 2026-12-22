import assert from 'node:assert/strict';
import test from 'node:test';
import { clampFloatingAgentPosition } from './floatingAgentPosition';
import {
    createFloatingAgentDragController,
    resolveFloatingAgentButtonVisualState,
    type FloatingAgentDragPhase,
    type FloatingAgentPointerInput,
} from './floatingAgentDrag';

class FakeClock {
    private now = 0;
    private nextId = 1;
    private readonly tasks = new Map<
        number,
        { at: number; callback: () => void }
    >();

    schedule = (callback: () => void, delayMs: number): number => {
        const id = this.nextId;
        this.nextId += 1;
        this.tasks.set(id, { at: this.now + delayMs, callback });
        return id;
    };

    cancel = (handle: unknown): void => {
        if (typeof handle === 'number') this.tasks.delete(handle);
    };

    advance(ms: number): void {
        const target = this.now + ms;
        while (true) {
            const due = [...this.tasks.entries()]
                .filter(([, task]) => task.at <= target)
                .sort((a, b) => a[1].at - b[1].at)[0];
            if (!due) break;
            const [id, task] = due;
            this.tasks.delete(id);
            this.now = task.at;
            task.callback();
        }
        this.now = target;
    }
}

function pointer(
    pointerId: number,
    clientX: number,
    clientY: number,
    button = 0,
): FloatingAgentPointerInput {
    return { pointerId, clientX, clientY, button };
}

function createHarness() {
    const clock = new FakeClock();
    const phases: FloatingAgentDragPhase[] = [];
    const commits: Array<{ x: number; y: number }> = [];
    let position = { x: 24, y: 24 };

    const controller = createFloatingAgentDragController({
        getPosition: () => position,
        constrainPosition: (next) =>
            clampFloatingAgentPosition(
                next,
                { width: 400, height: 400 },
                { width: 48, height: 48 },
            ),
        onPhaseChange: (phase) => phases.push(phase),
        onPositionChange: (next) => {
            position = next;
        },
        onCommit: (next) => commits.push(next),
        schedule: clock.schedule,
        cancelSchedule: clock.cancel,
    });

    return { clock, phases, commits, controller };
}

test('short press remains a click', () => {
    const harness = createHarness();

    assert.equal(
        harness.controller.pointerDown(pointer(1, 100, 100)),
        true,
    );
    assert.equal(
        harness.controller.pointerUp(pointer(1, 100, 100)),
        'click',
    );
    assert.deepEqual(harness.phases, ['pressing', 'idle']);
});

test('moving more than 6px immediately activates dragging and commits the final position', () => {
    const harness = createHarness();

    harness.controller.pointerDown(pointer(1, 100, 100));
    harness.controller.pointerMove(pointer(1, 108, 100));
    harness.controller.pointerMove(pointer(1, 180, 220));

    assert.equal(
        harness.controller.pointerUp(pointer(1, 180, 220)),
        'dragged',
    );
    assert.deepEqual(harness.phases, ['pressing', 'dragging', 'idle']);
    assert.deepEqual(harness.commits, [{ x: 104, y: 144 }]);
});

test('holding for 1000ms still activates dragging', () => {
    const harness = createHarness();

    harness.controller.pointerDown(pointer(1, 100, 100));
    harness.clock.advance(1000);
    harness.controller.pointerMove(pointer(1, 180, 220));

    assert.equal(
        harness.controller.pointerUp(pointer(1, 180, 220)),
        'dragged',
    );
    assert.deepEqual(harness.phases, ['pressing', 'dragging', 'idle']);
    assert.deepEqual(harness.commits, [{ x: 104, y: 144 }]);
});

test('moving more than 6px before long-press activates drag immediately', () => {
    const harness = createHarness();

    harness.controller.pointerDown(pointer(1, 100, 100));
    assert.equal(harness.controller.pointerMove(pointer(1, 108, 100)), true);
    harness.clock.advance(1000);

    assert.equal(
        harness.controller.pointerUp(pointer(1, 108, 100)),
        'dragged',
    );
    assert.deepEqual(harness.phases, ['pressing', 'dragging', 'idle']);
    assert.deepEqual(harness.commits, [{ x: 32, y: 24 }]);
});

test('ignores secondary buttons and other pointer ids', () => {
    const harness = createHarness();

    assert.equal(
        harness.controller.pointerDown(pointer(1, 100, 100, 2)),
        false,
    );
    harness.controller.pointerDown(pointer(1, 100, 100));
    assert.equal(
        harness.controller.pointerMove(pointer(2, 200, 200)),
        false,
    );
});

test('pointer cancellation commits an active drag and dispose clears timers', () => {
    const harness = createHarness();

    harness.controller.pointerDown(pointer(1, 100, 100));
    harness.clock.advance(1000);
    harness.controller.pointerMove(pointer(1, 180, 220));
    assert.equal(harness.controller.pointerCancel(1), 'dragged');
    assert.deepEqual(harness.commits, [{ x: 104, y: 144 }]);

    harness.controller.pointerDown(pointer(2, 100, 100));
    harness.controller.dispose();
    harness.clock.advance(1000);
    assert.equal(harness.controller.getPhase(), 'idle');
});

test('uses a pointer cursor until long-press activates the drag cursor', () => {
    assert.deepEqual(resolveFloatingAgentButtonVisualState('idle'), {
        cursor: 'pointer',
        elevated: false,
    });
    assert.deepEqual(resolveFloatingAgentButtonVisualState('pressing'), {
        cursor: 'pointer',
        elevated: false,
    });
    assert.deepEqual(resolveFloatingAgentButtonVisualState('dragging'), {
        cursor: 'grabbing',
        elevated: true,
    });
});
