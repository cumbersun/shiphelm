/**
 * @file src/views/project-space/queryViewDetailSaveAs.test.ts
 * @module query-views
 * @description 视图管理测试。
 * @owner beckham-be
 */
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./QueryViewDetailPage.tsx', import.meta.url), 'utf8');

test('calls the dedicated save-as API instead of createQueryView', () => {
    assert.match(source, /const created = await saveQueryViewAs\(viewId, \{/);
    assert.doesNotMatch(source, /const created = await createQueryView\(/);
    assert.doesNotMatch(source, /buildCreateViewPayload\(/);
});

test('submits scope, visibility and collaborator ids to the save-as API', () => {
    assert.match(source, /scope = draft\.scope/);
    assert.match(source, /draft\.visibility === 'space' \? 'all' : 'custom'/);
    assert.match(source, /buildSaveAsViewCollaboratorPayload\(basicInfoCollaborators\)/);
    assert.match(source, /await saveQueryViewAs\(viewId, \{[\s\S]*?name:[\s\S]*?scope,[\s\S]*?visibility,[\s\S]*?readUserIds:[\s\S]*?writeUserIds:[\s\S]*?}\)/);
});

test('creates a new view from the current detail draft without overwriting the source view', () => {
    assert.match(source, /const \[saveAsOpen, setSaveAsOpen\] = useState\(false\)/);
    assert.match(source, /onSaveAs=\{\(\) => setSaveAsOpen\(true\)\}/);
    assert.match(source, /pathname: `\/project-space\/view-management\/\$\{created\.id\}`/);
    assert.doesNotMatch(source, /handleSaveAs[\s\S]*?patchQueryView\(/);
});

test('uses the name-only save-as dialog while preserving source visibility and collaborators', () => {
    assert.match(source, /initialName=\{`\$\{draft\.name\} 副本`\.slice\(0, 50\)\}/);
    assert.match(source, /<QueryViewSaveAsDialog/);
    assert.match(source, /const members = buildSaveAsViewCollaboratorPayload\(basicInfoCollaborators\)/);
    assert.match(source, /onSubmit=\{handleSaveAs\}/);
});

test('hydrates the newly created route only from its matching view response', () => {
    assert.match(source, /const \[hydratedViewId, setHydratedViewId\] = useState\(''\)/);
    assert.match(source, /viewQuery\.hydrationData\.id !== viewId/);
    assert.match(source, /if \(draft && hydratedViewId === viewId\) return/);
    assert.match(source, /setHydratedViewId\(viewId\)/);
});

test('uses Gate UI notifications for detail-page feedback', () => {
    assert.match(source, /showNotification\(\{ type: 'success', message: '视图已创建' \}\)/);
    assert.doesNotMatch(source, /\bmessage\.(success|error|warning|info|loading)\(/);
});
