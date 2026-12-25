import assert from 'node:assert/strict';
import test from 'node:test';
import {
    createNotificationStore,
    DEFAULT_NOTIFICATION_AUTO_CLOSE_MS,
    normalizeNotificationInput,
    resolveAutoCloseMs,
} from './notificationStore.ts';

test('resolveAutoCloseMs handles pending/loading and explicit overrides', () => {
    assert.equal(resolveAutoCloseMs(undefined, 'success'), DEFAULT_NOTIFICATION_AUTO_CLOSE_MS);
    assert.equal(resolveAutoCloseMs(undefined, 'pending'), false);
    assert.equal(resolveAutoCloseMs(undefined, 'loading'), false);
    assert.equal(resolveAutoCloseMs(false, 'info'), false);
    assert.equal(resolveAutoCloseMs(2500, 'pending'), 2500);
    assert.equal(resolveAutoCloseMs(0, 'info'), false);
});

test('normalizeNotificationInput applies defaults and preserves custom id', () => {
    const item = normalizeNotificationInput(
        { id: 'custom-1', type: 'warning', message: '注意' },
        () => 'fallback-id',
    );
    assert.equal(item.id, 'custom-1');
    assert.equal(item.type, 'warning');
    assert.equal(item.autoClose, DEFAULT_NOTIFICATION_AUTO_CLOSE_MS);
    assert.equal(item.withCloseButton, true);
    assert.equal(item.position, 'top-center');
});

test('createNotificationStore queues past limit, promotes on hide, updates in place, and fires onClose', () => {
    let seq = 0;
    const store = createNotificationStore({
        limit: 2,
        idFactory: () => `n-${++seq}`,
    });

    const closedIds: string[] = [];
    const id1 = store.show({
        type: 'pending',
        message: 'step 1',
        onClose: (data) => {
            if (data.id) closedIds.push(data.id);
        },
    });
    const id2 = store.show({ type: 'info', message: 'step 2' });
    const id3 = store.show({ type: 'success', message: 'step 3' });

    assert.deepEqual(
        store.getState().notifications.map((n) => n.id),
        [id1, id2],
    );
    assert.deepEqual(
        store.getState().queue.map((n) => n.id),
        [id3],
    );

    store.update({ id: id1, type: 'success', message: 'step 1 done', autoClose: 3000 });
    assert.equal(store.getState().notifications[0].type, 'success');
    assert.equal(store.getState().notifications[0].message, 'step 1 done');
    assert.equal(store.getState().notifications[0].autoClose, 3000);

    store.hide(id1);
    assert.deepEqual(closedIds, [id1]);
    assert.deepEqual(
        store.getState().notifications.map((n) => n.id),
        [id2, id3],
    );
    assert.equal(store.getState().queue.length, 0);

    store.clean();
    assert.equal(store.getState().notifications.length, 0);
});

test('show with existing id replaces entry instead of duplicating', () => {
    const store = createNotificationStore({ limit: 3 });
    store.show({ id: 'dup', type: 'info', message: 'first' });
    store.show({ id: 'dup', type: 'error', message: 'second' });
    assert.equal(store.getState().notifications.length, 1);
    assert.equal(store.getState().notifications[0].type, 'error');
    assert.equal(store.getState().notifications[0].message, 'second');
});
