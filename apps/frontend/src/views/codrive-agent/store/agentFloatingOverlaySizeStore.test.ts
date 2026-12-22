import assert from 'node:assert/strict';
import test, { after, beforeEach } from 'node:test';
import { useAgentFloatingOverlaySizeStore } from './agentFloatingOverlaySizeStore';

class MemoryStorage implements Storage {
    private readonly values = new Map<string, string>();
    failReads = false;
    failWrites = false;

    get length(): number {
        return this.values.size;
    }

    clear(): void {
        this.values.clear();
        this.failReads = false;
        this.failWrites = false;
    }

    getItem(key: string): string | null {
        if (this.failReads) throw new Error('storage read unavailable');
        return this.values.get(key) ?? null;
    }

    key(index: number): string | null {
        return [...this.values.keys()][index] ?? null;
    }

    removeItem(key: string): void {
        this.values.delete(key);
    }

    setItem(key: string, value: string): void {
        if (this.failWrites) throw new Error('storage write unavailable');
        this.values.set(key, value);
    }
}

const originalStorage = Object.getOwnPropertyDescriptor(
    globalThis,
    'localStorage',
);
const memoryStorage = new MemoryStorage();

Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: memoryStorage,
});

beforeEach(() => {
    memoryStorage.clear();
    useAgentFloatingOverlaySizeStore.setState({
        preferredSize: { width: 420, height: 640 },
        userId: null,
    });
});

after(() => {
    if (originalStorage) {
        Object.defineProperty(globalThis, 'localStorage', originalStorage);
    } else {
        Reflect.deleteProperty(globalThis, 'localStorage');
    }
});

test('bindUser restores only that user preferred floating size', () => {
    localStorage.setItem(
        'codrive.agent.overlay.size.v1.user-a',
        '{"version":1,"width":600,"height":760}',
    );
    localStorage.setItem(
        'codrive.agent.overlay.size.v1.user-b',
        '{"version":1,"width":640,"height":780}',
    );

    useAgentFloatingOverlaySizeStore.getState().bindUser('user-a');
    assert.deepEqual(
        useAgentFloatingOverlaySizeStore.getState().preferredSize,
        { width: 600, height: 760 },
    );

    useAgentFloatingOverlaySizeStore.getState().bindUser('user-b');
    assert.deepEqual(
        useAgentFloatingOverlaySizeStore.getState().preferredSize,
        { width: 640, height: 780 },
    );
});

test('invalid cache and anonymous binding fall back to the default size', () => {
    localStorage.setItem(
        'codrive.agent.overlay.size.v1.user-a',
        'broken',
    );

    useAgentFloatingOverlaySizeStore.getState().bindUser('user-a');
    assert.deepEqual(
        useAgentFloatingOverlaySizeStore.getState().preferredSize,
        { width: 420, height: 640 },
    );

    useAgentFloatingOverlaySizeStore.getState().setPreferredSize({
        width: 600,
        height: 760,
    });
    useAgentFloatingOverlaySizeStore.getState().bindUser(null);
    assert.deepEqual(
        useAgentFloatingOverlaySizeStore.getState().preferredSize,
        { width: 420, height: 640 },
    );
});

test('setPreferredSize stays in memory until persistSize commits once', () => {
    useAgentFloatingOverlaySizeStore.getState().bindUser('user-a');
    useAgentFloatingOverlaySizeStore.getState().setPreferredSize({
        width: 600,
        height: 760,
    });

    assert.equal(
        localStorage.getItem('codrive.agent.overlay.size.v1.user-a'),
        null,
    );

    useAgentFloatingOverlaySizeStore.getState().persistSize({
        width: 640,
        height: 780,
    });
    assert.equal(
        localStorage.getItem('codrive.agent.overlay.size.v1.user-a'),
        '{"version":1,"width":640,"height":780}',
    );
});

test('resetSize restores and persists the original 420 by 640 size', () => {
    useAgentFloatingOverlaySizeStore.getState().bindUser('user-a');
    useAgentFloatingOverlaySizeStore.getState().persistSize({
        width: 640,
        height: 780,
    });

    useAgentFloatingOverlaySizeStore.getState().resetSize();

    assert.deepEqual(
        useAgentFloatingOverlaySizeStore.getState().preferredSize,
        { width: 420, height: 640 },
    );
    assert.equal(
        localStorage.getItem('codrive.agent.overlay.size.v1.user-a'),
        '{"version":1,"width":420,"height":640}',
    );
});

test('storage failures never block in-memory size behavior', () => {
    memoryStorage.failReads = true;
    assert.doesNotThrow(() => {
        useAgentFloatingOverlaySizeStore.getState().bindUser('user-a');
    });
    assert.deepEqual(
        useAgentFloatingOverlaySizeStore.getState().preferredSize,
        { width: 420, height: 640 },
    );

    memoryStorage.failReads = false;
    memoryStorage.failWrites = true;
    assert.doesNotThrow(() => {
        useAgentFloatingOverlaySizeStore.getState().persistSize({
            width: 600,
            height: 760,
        });
    });
    assert.deepEqual(
        useAgentFloatingOverlaySizeStore.getState().preferredSize,
        { width: 600, height: 760 },
    );
});
