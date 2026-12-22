import assert from 'node:assert/strict';
import test from 'node:test';
import { APP_OVERLAY_Z_INDEX } from './overlayZIndex.js';

test('keeps cross-shell overlay bands in their intended order', () => {
    assert.ok(APP_OVERLAY_Z_INDEX.executionDrawer < APP_OVERLAY_Z_INDEX.requirementDetailModal);
    assert.ok(APP_OVERLAY_Z_INDEX.requirementDetailModal < APP_OVERLAY_Z_INDEX.notification);
    assert.ok(APP_OVERLAY_Z_INDEX.notification < APP_OVERLAY_Z_INDEX.contentPreview);
    assert.ok(APP_OVERLAY_Z_INDEX.contentPreview < APP_OVERLAY_Z_INDEX.globalNavigation);
    assert.ok(APP_OVERLAY_Z_INDEX.globalNavigation < APP_OVERLAY_Z_INDEX.gatewayModal);
    assert.ok(APP_OVERLAY_Z_INDEX.gatewayModal < APP_OVERLAY_Z_INDEX.commandPalette);
});
