import assert from 'node:assert/strict';
import test from 'node:test';
import {
    clampAgentFloatingOverlaySize,
    getAgentFloatingOverlaySizeBounds,
    getAgentFloatingOverlaySizeStorageKey,
    parseAgentFloatingOverlaySize,
    serializeAgentFloatingOverlaySize,
} from './agentFloatingOverlaySize';

test('uses the default size as the minimum and stays below half-screen width', () => {
    assert.deepEqual(
        getAgentFloatingOverlaySizeBounds({ width: 1440, height: 1000 }),
        {
            min: { width: 420, height: 640 },
            max: { width: 662.4, height: 800 },
        },
    );
    assert.deepEqual(
        getAgentFloatingOverlaySizeBounds({ width: 1920, height: 1200 }),
        {
            min: { width: 420, height: 640 },
            max: { width: 680, height: 800 },
        },
    );
});

test('shrinks the effective bounds only when the viewport cannot contain defaults', () => {
    assert.deepEqual(
        getAgentFloatingOverlaySizeBounds({ width: 400, height: 600 }),
        {
            min: { width: 376, height: 576 },
            max: { width: 376, height: 576 },
        },
    );
    assert.deepEqual(
        getAgentFloatingOverlaySizeBounds({ width: 900, height: 900 }),
        {
            min: { width: 420, height: 640 },
            max: { width: 420, height: 800 },
        },
    );
});

test('clamps preferred dimensions to finite viewport-aware bounds', () => {
    const viewport = { width: 1440, height: 1000 };

    assert.deepEqual(
        clampAgentFloatingOverlaySize(
            { width: 900, height: 900 },
            viewport,
        ),
        { width: 662.4, height: 800 },
    );
    assert.deepEqual(
        clampAgentFloatingOverlaySize(
            { width: 100, height: 200 },
            viewport,
        ),
        { width: 420, height: 640 },
    );
    assert.deepEqual(
        clampAgentFloatingOverlaySize(
            { width: Number.NaN, height: Number.POSITIVE_INFINITY },
            viewport,
        ),
        { width: 420, height: 640 },
    );
});

test('round-trips versioned preferred sizes and rejects invalid cache payloads', () => {
    const raw = serializeAgentFloatingOverlaySize({
        width: 600,
        height: 760,
    });

    assert.equal(raw, '{"version":1,"width":600,"height":760}');
    assert.deepEqual(parseAgentFloatingOverlaySize(raw), {
        width: 600,
        height: 760,
    });
    assert.equal(
        getAgentFloatingOverlaySizeStorageKey('user-a'),
        'codrive.agent.overlay.size.v1.user-a',
    );
    assert.equal(
        parseAgentFloatingOverlaySize(
            '{"version":2,"width":600,"height":760}',
        ),
        null,
    );
    assert.equal(
        parseAgentFloatingOverlaySize(
            '{"version":1,"width":0,"height":760}',
        ),
        null,
    );
    assert.equal(
        parseAgentFloatingOverlaySize(
            '{"version":1,"width":"600","height":760}',
        ),
        null,
    );
    assert.equal(parseAgentFloatingOverlaySize('broken'), null);
    assert.equal(parseAgentFloatingOverlaySize(null), null);
});
