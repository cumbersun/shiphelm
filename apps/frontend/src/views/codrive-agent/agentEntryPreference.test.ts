import assert from 'node:assert/strict';
import test, { after, beforeEach } from 'node:test';
import { useAgentEntryPreferenceStore } from './agentEntryPreference';

class MemoryStorage implements Storage {
    private readonly values = new Map<string, string>();

    get length(): number {
        return this.values.size;
    }

    clear(): void {
        this.values.clear();
    }

    getItem(key: string): string | null {
        return this.values.get(key) ?? null;
    }

    key(index: number): string | null {
        return [...this.values.keys()][index] ?? null;
    }

    removeItem(key: string): void {
        this.values.delete(key);
    }

    setItem(key: string, value: string): void {
        this.values.set(key, value);
    }
}

const originalStorage = Object.getOwnPropertyDescriptor(globalThis, 'localStorage');
const memoryStorage = new MemoryStorage();

Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: memoryStorage,
});

beforeEach(() => {
    memoryStorage.clear();
    useAgentEntryPreferenceStore.setState({
        userId: null,
        enabled: true,
    });
});

after(() => {
    if (originalStorage) {
        Object.defineProperty(globalThis, 'localStorage', originalStorage);
    } else {
        Reflect.deleteProperty(globalThis, 'localStorage');
    }
});

test('bindUser restores the stored desktop entry preference for that user', () => {
    localStorage.setItem('codrive.agent.entry.enabled.user-a', 'false');

    useAgentEntryPreferenceStore.getState().bindUser('user-a');

    assert.equal(useAgentEntryPreferenceStore.getState().enabled, false);
});

test('setEnabled persists only the bound user preference', () => {
    useAgentEntryPreferenceStore.getState().bindUser('user-a');
    useAgentEntryPreferenceStore.getState().setEnabled(false);

    assert.equal(localStorage.getItem('codrive.agent.entry.enabled.user-a'), 'false');
    assert.equal(localStorage.getItem('codrive.agent.entry.enabled.user-b'), null);
});

test('users without stored preference default to enabled', () => {
    useAgentEntryPreferenceStore.getState().bindUser('user-a');

    assert.equal(useAgentEntryPreferenceStore.getState().enabled, true);
});
