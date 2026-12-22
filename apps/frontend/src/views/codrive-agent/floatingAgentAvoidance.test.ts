import assert from 'node:assert/strict';
import test from 'node:test';
import { avoidPropertyPanels } from './floatingAgentAvoidance';

const viewport = { width: 1280, height: 720 };
const preferred = { x: 1180, y: 530 };
test('moves beside properties and restores the preference after the panel closes', () => {
    const result = avoidPropertyPanels(preferred, viewport, [{ left: 900, right: 1280, top: 50, bottom: 720 }]);
    assert.deepEqual(result, { position: { x: 840, y: 530 }, behindPanel: false });
    assert.deepEqual(preferred, { x: 1180, y: 530 });
    assert.deepEqual(avoidPropertyPanels(preferred, viewport, []), { position: preferred, behindPanel: false });
});
test('keeps a non-overlapping user position and ignores collapsed/offscreen panels', () => {
    assert.deepEqual(avoidPropertyPanels({ x: 200, y: 200 }, viewport, [{ left: 900, right: 1280, top: 50, bottom: 720 }]).position, { x: 200, y: 200 });
    assert.equal(avoidPropertyPanels(preferred, viewport, [{ left: 900, right: 900, top: 50, bottom: 720 }, { left: 1280, right: 1600, top: 0, bottom: 720 }]).position.x, preferred.x);
});
test('does not move into another nested property panel', () => {
    const result = avoidPropertyPanels(preferred, viewport, [{ left: 900, right: 1280, top: 50, bottom: 720 }, { left: 700, right: 950, top: 50, bottom: 720 }]);
    assert.deepEqual(result.position, { x: 640, y: 530 });
});
test('yields to a full-screen property sheet when no free position exists', () => {
    const result = avoidPropertyPanels(preferred, { width: 320, height: 600 }, [{ left: 0, right: 320, top: 0, bottom: 600 }]);
    assert.equal(result.behindPanel, true);
    assert.ok(result.position.x + 48 <= 320);
});
