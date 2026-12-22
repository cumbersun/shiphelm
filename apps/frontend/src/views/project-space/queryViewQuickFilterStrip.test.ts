import assert from 'node:assert/strict';
import test from 'node:test';
import {
    handleQuickFilterStripWheel,
    normalizeQuickFilterStripWheelDelta,
    type QuickFilterStripWheelEvent,
} from './queryViewQuickFilterStrip';

function createStrip(initialScrollLeft: number, scrollWidth: number, clientWidth: number) {
    let scrollLeftValue = initialScrollLeft;
    let prevented = false;
    const strip = {
        scrollWidth,
        clientWidth,
        clientHeight: 32,
        set scrollLeft(value: number) {
            scrollLeftValue = value;
        },
        get scrollLeft() {
            return scrollLeftValue;
        },
    } as HTMLDivElement;

    const event: QuickFilterStripWheelEvent = {
        currentTarget: strip,
        deltaX: 0,
        deltaY: 0,
        deltaMode: 0,
        preventDefault() {
            prevented = true;
        },
    };

    return {
        strip,
        event,
        prevented: () => prevented,
    };
}

test('maps vertical wheel movement to horizontal scroll when the strip can still scroll', () => {
    const { strip, event, prevented } = createStrip(0, 400, 200);
    event.deltaY = 40;

    handleQuickFilterStripWheel(event);

    assert.equal(strip.scrollLeft, 40);
    assert.equal(prevented(), true);
});

test('scales mouse wheel line deltas for readable horizontal movement', () => {
    assert.equal(normalizeQuickFilterStripWheelDelta(3, 1, 32), 48);

    const { strip, event, prevented } = createStrip(0, 400, 200);
    event.deltaY = 3;
    event.deltaMode = 1;

    handleQuickFilterStripWheel(event);

    assert.equal(strip.scrollLeft, 48);
    assert.equal(prevented(), true);
});

test('does not hijack wheel events when horizontal delta is dominant', () => {
    const { strip, event, prevented } = createStrip(0, 400, 200);
    event.deltaX = 24;
    event.deltaY = 4;

    handleQuickFilterStripWheel(event);

    assert.equal(strip.scrollLeft, 0);
    assert.equal(prevented(), false);
});

test('does not scroll past the strip edges', () => {
    const atEnd = createStrip(200, 400, 200);
    atEnd.event.deltaY = 40;
    handleQuickFilterStripWheel(atEnd.event);
    assert.equal(atEnd.strip.scrollLeft, 200);
    assert.equal(atEnd.prevented(), false);

    const atStart = createStrip(0, 400, 200);
    atStart.event.deltaY = -40;
    handleQuickFilterStripWheel(atStart.event);
    assert.equal(atStart.strip.scrollLeft, 0);
    assert.equal(atStart.prevented(), false);
});
