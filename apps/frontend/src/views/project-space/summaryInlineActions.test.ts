import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const actionsSource = readFileSync(new URL('./SummaryInlineActions.tsx', import.meta.url), 'utf8');
const queryViewSource = readFileSync(new URL('./QueryViewDetailPage.tsx', import.meta.url), 'utf8');
const managementSummarySource = readFileSync(new URL('../../components/advanced-entity/RequirementSummaryCell.tsx', import.meta.url), 'utf8');

test('actions block focus loss so blur-to-save cannot swallow the click', () => {
    // 编辑框保留「失焦即保存」，不挡住焦点转移的话点「取消」会先被 blur 保存一遍
    assert.match(actionsSource, /onMouseDown=\{\(event\) => event\.preventDefault\(\)\}/);
    assert.match(actionsSource, /onClick=\{\(event\) => event\.stopPropagation\(\)\}/);
});

test('uses Gate UI buttons with a black primary confirm', () => {
    assert.match(actionsSource, /import \{ Button as GateButton \} from '@gate\/gate-ui';/);
    assert.match(actionsSource, /type="primary"[\s\S]*?loading=\{saving\}[\s\S]*?确认/);
    assert.match(actionsSource, /type="secondary"[\s\S]*?disabled=\{saving\}[\s\S]*?取消/);
    assert.doesNotMatch(actionsSource, /@ant-design\/icons/);
});

test('query view summary floats the actions inside the textarea', () => {
    for (const source of [queryViewSource]) {
        assert.match(source, /className="relative flex min-w-0 flex-col"/);
        assert.match(source, /<SummaryInlineActions\s+saving=\{saving\}/);
        assert.match(source, /className="absolute bottom-2 right-2"/);
        // 输入框底部要留出按钮的位置，否则文字被浮层压住
        assert.match(source, /!pb-9/);
        assert.match(source, /onConfirm=\{\(\) => void handleSave\(\)\}/);
        assert.match(source, /onCancel=\{handleCancel\}/);
        // 取消要把草稿退回原值，否则下次进编辑还留着上次没提交的内容
        assert.match(source, /const handleCancel = \(\) => \{\s*\n\s*if \(saving\) return;\s*\n\s*setDraftValue\((?:savedValue|value)\);\s*\n\s*setEditing\(false\);/);
    }
});

test('query view blur saving is left untouched', () => {
    assert.match(queryViewSource, /onBlur=\{\(\) => void handleSave\(\)\}/);
});

test('query view summary uses the Gate UI textarea', () => {
    for (const source of [queryViewSource]) {
        assert.match(source, /<GateTextarea/);
        assert.match(source, /resize="none"/);
        // gate-ui 在有 maxLength 时默认渲染字数提示，会和右下角的按钮抢位置
        assert.match(source, /showLimitText=\{false\}/);
        // gate-ui 的 Textarea 没有 onPressEnter，回车提交要自己判
        assert.match(source, /if \(event\.key !== 'Enter'\) return;/);
    }
    assert.doesNotMatch(queryViewSource, /Input\.TextArea/);
    assert.doesNotMatch(queryViewSource, /^\s+Input,$/m);
});

test('summary saving refreshes the list silently instead of invalidating it', () => {
    // 直接 invalidate 会让整表切成骨架屏，分组模式下还吃不到那个 key、根本不刷新
    assert.doesNotMatch(queryViewSource, /invalidateQueries\(\{ queryKey: \['query-view-search'\] \}\)/);
    assert.match(queryViewSource, /const refreshListSilently = \(\) => \{[\s\S]*?setSilentRefreshKey\(\(current\) => current \+ 1\);[\s\S]*?setSilentRefreshing\(true\);/);
    assert.match(queryViewSource, /onSummarySaved: summaryEditCoordinator\.summarySaved,/);
    assert.match(queryViewSource, /onSaved=\{onSummarySaved\}/);
    assert.match(queryViewSource, /onSummaryEditingChange: summaryEditCoordinator\.editorChanged,/);
    assert.match(queryViewSource, /summaryEditCoordinator\.pointerDownOnTitle\(\)/);
    assert.match(queryViewSource, /summaryEditCoordinator\.shouldOpenRow\(\)/);
    assert.match(queryViewSource, /const liveCellContextRef = useRef\(/);
    // 关闭抽屉与摘要保存共用同一条静默刷新路径
    assert.match(queryViewSource, /const handleClosePreview = \(\) => \{\s*\n\s*setOpenedObjectId\(undefined\);\s*\n\s*refreshListSilently\(\);/);
});

test('requirement management summary keeps its own silent refresh event', () => {
    assert.match(managementSummarySource, /window\.dispatchEvent\(new CustomEvent\('aicp:list-refresh'\)\)/);
});
