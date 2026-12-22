import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const listPageSource = readFileSync(new URL('./AdvancedEntityListPage.tsx', import.meta.url), 'utf8');
const switcherSource = readFileSync(new URL('./EntityListViewSwitcher.tsx', import.meta.url), 'utf8');

test('selecting a view tab only writes the URL, never the local state', () => {
    // 选中态唯一的真源是 URL 的 viewId：本地再乐观 setActiveViewId 一次，就会和
    // 慢一帧的 URL 打架——effect 先用旧 URL 值把 active 改回去，下一帧才改回来，
    // tab 下划线因此来回弹一次。
    const selectView = listPageSource.slice(
        listPageSource.indexOf('const selectView = useCallback('),
        listPageSource.indexOf('const selectView = useCallback(') + 700,
    );
    assert.ok(selectView.includes('navigate('));
    assert.doesNotMatch(selectView, /setActiveViewId\(/);
    // 视图切换器早就是这个形态，两处保持一致
    assert.doesNotMatch(switcherSource, /setActiveViewId\(/);
});
