import { describe, expect, it } from 'vitest';
import { bindActivityFloatingMenuScroll } from './activityFloatingMenuScroll';

function setScrollMetrics(element: HTMLElement, values: { clientHeight: number; scrollHeight: number }) {
    Object.defineProperties(element, {
        clientHeight: { configurable: true, value: values.clientHeight },
        scrollHeight: { configurable: true, value: values.scrollHeight },
    });
}

describe('bindActivityFloatingMenuScroll', () => {
    it('scrolls the portalled menu and prevents the BUG detail pane from consuming its wheel event', () => {
        const menu = document.createElement('div');
        setScrollMetrics(menu, { clientHeight: 160, scrollHeight: 640 });
        const cleanup = bindActivityFloatingMenuScroll(menu);
        const event = new WheelEvent('wheel', { bubbles: true, cancelable: true, deltaY: 48 });

        menu.dispatchEvent(event);

        expect(menu.scrollTop).toBe(48);
        expect(event.defaultPrevented).toBe(true);
        cleanup();
    });

    it('leaves the event available to the outer pane at the beginning or end of the menu', () => {
        const menu = document.createElement('div');
        setScrollMetrics(menu, { clientHeight: 160, scrollHeight: 640 });
        menu.scrollTop = 480;
        const cleanup = bindActivityFloatingMenuScroll(menu);
        const event = new WheelEvent('wheel', { bubbles: true, cancelable: true, deltaY: 48 });

        menu.dispatchEvent(event);

        expect(menu.scrollTop).toBe(480);
        expect(event.defaultPrevented).toBe(false);
        cleanup();
    });
});
