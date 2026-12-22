import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const helper = readFileSync(new URL('./blankAreaClick.ts', import.meta.url), 'utf8');
const managementSource = readFileSync(
    new URL('../views/project-space/RequirementManagementPageV5.tsx', import.meta.url),
    'utf8',
);
const boardSource = readFileSync(
    new URL('../views/project-space/resource-calendar/ResourceCalendarBoard.tsx', import.meta.url),
    'utf8',
);

test('blank-area判据只有一份，两个页面共用', () => {
    assert.match(managementSource, /import \{ isBlankAreaClick \} from '@\/utils\/blankAreaClick';/);
    assert.match(boardSource, /import \{ useBlankAreaClickGuard \} from '@\/utils\/blankAreaClick';/);
    // 判据不该再各写各的
    assert.doesNotMatch(managementSource, /'\[role="combobox"\]'/);
    assert.doesNotMatch(boardSource, /'\[role="combobox"\]'/);
});

test('Portal 里的点击不算空白点击', () => {
    // 抽屉、下拉、弹窗都渲染在 body 下，React 合成事件照样冒泡到页面容器，
    // 不按真实 DOM 归属排掉的话，点抽屉里任何控件都会把抽屉自己关掉
    assert.match(helper, /if \(!event\.currentTarget\.contains\(target\)\) return false;/);
});

test('交互元素与看板浮层都放行', () => {
    for (const selector of ['button', 'a', 'input', 'textarea', '\\[role="button"\\]', '\\[role="tab"\\]', '.ant-table-row']) {
        assert.match(helper, new RegExp(selector));
    }
    // 排期条的 hover 浮层是 fixed 定位但挂在页面容器内，不排掉会被当成空白
    assert.match(helper, /resource-calendar-demand-hover-floating/);
});

test('看板点空白一次关掉所有抽屉', () => {
    assert.match(boardSource, /onClick=\{handleBoardBlankClick\}/);
    // 需求详情、BUG 详情、BUG 列表三层一起关，不做逐层退栈
    assert.match(boardSource, /const handleBoardBlankClick = [\s\S]{0,400}closeRequirementPreview\(\);[\s\S]{0,200}setActiveBugId\(null\);[\s\S]{0,200}setActiveBugPerson\(null\);/);
});

test('拖动和划选不算点击，避免误关', () => {
    // 横向拖看板、拖滚动条、拖选文字最终都会派发一次 click，按 click 直接关会大量误触
    assert.match(helper, /Math\.abs\(event\.clientX - origin\.x\) > BLANK_CLICK_DRAG_TOLERANCE/);
    assert.match(helper, /window\.getSelection\(\)\?\.toString\(\)\.trim\(\)/);
    // 守卫要靠 mousedown 记起点，光有 onClick 判不出拖拽
    assert.match(boardSource, /onMouseDown=\{blankClickGuard\.onMouseDown\}/);
});
