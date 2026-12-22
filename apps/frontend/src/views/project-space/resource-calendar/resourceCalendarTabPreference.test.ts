import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./ViewListPage.tsx', import.meta.url), 'utf8');

test('view list remembers the last tab like the management pages do', () => {
    assert.match(source, /import \{ readPageTabPreference, savePageTabPreference \} from '@\/utils\/pageTabPreference';/);
    // 初值直接从偏好里取，不要先渲染 all 再用 effect 纠正——那会多打一次「全部视图」的请求
    assert.match(
        source,
        /useState<'all' \| 'mine'>\(\s*\n\s*\(\) => readPageTabPreference\(RESOURCE_CALENDAR_TAB_PREFERENCE_KEY, RESOURCE_CALENDAR_TAB_VALUES\) \?\? 'all',\s*\n\s*\)/,
    );
    // 传 allowedValues：localStorage 里被写脏值时回退到 all，而不是把脏值当 tab 发给后端
    assert.match(source, /const RESOURCE_CALENDAR_TAB_VALUES = \['all', 'mine'\] as const;/);
    assert.match(source, /savePageTabPreference\(RESOURCE_CALENDAR_TAB_PREFERENCE_KEY, nextValue\);/);
});
