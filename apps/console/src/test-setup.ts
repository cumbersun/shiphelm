import { afterEach } from 'vitest';
import { cleanup, configure } from '@testing-library/react';
afterEach(cleanup);
configure({ asyncUtilTimeout: 5000 });

// Browser APIs used by Radix; jsdom has no layout or pointer capture.
if (!window.PointerEvent) window.PointerEvent = MouseEvent as typeof PointerEvent;
HTMLElement.prototype.hasPointerCapture ??= () => false;
HTMLElement.prototype.setPointerCapture ??= () => {};
HTMLElement.prototype.releasePointerCapture ??= () => {};
HTMLElement.prototype.scrollIntoView ??= () => {};
