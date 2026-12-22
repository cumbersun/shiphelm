import assert from 'node:assert/strict';
import test, { after, beforeEach } from 'node:test';
import { useAgentFloatingButtonStore } from './agentFloatingButtonStore';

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
    useAgentFloatingButtonStore.setState({
        position: null,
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

test('bindUser restores a v2 anchored cached position', () => {
    localStorage.setItem(
        'codrive.agent.fab.position.user-a',
        '{"version":2,"horizontalAnchor":"left","verticalAnchor":"top","distX":120,"distY":140}',
    );

    useAgentFloatingButtonStore.getState().bindUser(
        'user-a',
        { width: 800, height: 600 },
        { width: 48, height: 48 },
    );

    assert.deepEqual(useAgentFloatingButtonStore.getState().position, {
        x: 120,
        y: 140,
    });
});

test('bindUser migrates a legacy v1 absolute-coordinate cache into the v2 anchored format', () => {
    localStorage.setItem(
        'codrive.agent.fab.position.user-a',
        '{"version":1,"x":120,"y":140}',
    );

    useAgentFloatingButtonStore.getState().bindUser(
        'user-a',
        { width: 800, height: 600 },
        { width: 48, height: 48 },
    );

    assert.deepEqual(useAgentFloatingButtonStore.getState().position, {
        x: 120,
        y: 140,
    });
    assert.equal(
        localStorage.getItem('codrive.agent.fab.position.user-a'),
        '{"version":2,"horizontalAnchor":"left","verticalAnchor":"top","distX":120,"distY":140}',
    );
});

test('invalid cache and no cache both leave position null so the button keeps CSS right/bottom anchoring', () => {
    localStorage.setItem('codrive.agent.fab.position.user-a', 'broken');

    useAgentFloatingButtonStore.getState().bindUser('user-a', {
        width: 800,
        height: 600,
    });

    // 这里必须留 null，不能提前落地一个绝对坐标——否则窗口从缩小状态放大回去时，
    // clampToViewport 只会做单向收紧，悬浮球会卡在原地不再跟随右下角（真实复现的
    // bug：缩小时跟随、放大时不跟随）。null 时组件退回 CSS 的 right/bottom 定位，
    // 两个方向的 resize 都能原生跟随。
    assert.equal(useAgentFloatingButtonStore.getState().position, null);
});

test('bindUser with no user and no cached position both leave position null', () => {
    useAgentFloatingButtonStore.getState().bindUser(null, {
        width: 800,
        height: 600,
    });
    assert.equal(useAgentFloatingButtonStore.getState().position, null);

    useAgentFloatingButtonStore.getState().bindUser('user-a', {
        width: 800,
        height: 600,
    });
    assert.equal(useAgentFloatingButtonStore.getState().position, null);
});

test('bindUser resolves a cached position corrected for a smaller viewport', () => {
    localStorage.setItem(
        'codrive.agent.fab.position.user-a',
        '{"version":1,"x":700,"y":500}',
    );

    useAgentFloatingButtonStore.getState().bindUser('user-a', {
        width: 320,
        height: 240,
    });

    assert.deepEqual(useAgentFloatingButtonStore.getState().position, {
        x: 260,
        y: 180,
    });
});

test('persistPosition writes only to the bound user key', () => {
    useAgentFloatingButtonStore.getState().bindUser('user-a', {
        width: 800,
        height: 600,
    });
    useAgentFloatingButtonStore
        .getState()
        .persistPosition({ x: 200, y: 220 }, { width: 800, height: 600 });

    assert.equal(
        localStorage.getItem('codrive.agent.fab.position.user-a'),
        '{"version":2,"horizontalAnchor":"left","verticalAnchor":"top","distX":200,"distY":220}',
    );
    assert.equal(
        localStorage.getItem('codrive.agent.fab.position.user-b'),
        null,
    );
});

test('resetPosition restores and persists the bottom-right default', () => {
    useAgentFloatingButtonStore.getState().bindUser('user-a', {
        width: 800,
        height: 600,
    });
    useAgentFloatingButtonStore
        .getState()
        .persistPosition({ x: 200, y: 220 }, { width: 800, height: 600 });

    useAgentFloatingButtonStore.getState().resetPosition({
        width: 800,
        height: 600,
    });

    assert.deepEqual(useAgentFloatingButtonStore.getState().position, {
        x: 728,
        y: 528,
    });
});

test('T60 regression: clampToViewport follows the ball back to its anchored edge after the window grows again', () => {
    useAgentFloatingButtonStore.getState().bindUser('user-a', {
        width: 1400,
        height: 900,
    });
    // 模拟用户真的拖动过，落在右下角附近
    useAgentFloatingButtonStore
        .getState()
        .persistPosition({ x: 1328, y: 828 }, { width: 1400, height: 900 });

    // 缩小窗口
    useAgentFloatingButtonStore
        .getState()
        .clampToViewport({ width: 500, height: 400 });
    const shrunk = useAgentFloatingButtonStore.getState().position;
    assert.ok(shrunk);
    assert.equal(shrunk.x < 500, true);
    assert.equal(shrunk.y < 400, true);

    // 放大回原来的尺寸：必须精确回到拖动时的原位，这是 T60 报告过的
    // "缩小时跟随、放大时卡住不跟随" 场景的最终回归验证。
    useAgentFloatingButtonStore
        .getState()
        .clampToViewport({ width: 1400, height: 900 });
    assert.deepEqual(useAgentFloatingButtonStore.getState().position, {
        x: 1328,
        y: 828,
    });
});

test('clampToViewport does nothing when position was never anchored (CSS right/bottom path)', () => {
    useAgentFloatingButtonStore.getState().bindUser('user-a', {
        width: 800,
        height: 600,
    });
    assert.equal(useAgentFloatingButtonStore.getState().position, null);

    useAgentFloatingButtonStore
        .getState()
        .clampToViewport({ width: 320, height: 240 });

    assert.equal(useAgentFloatingButtonStore.getState().position, null);
});
