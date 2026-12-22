import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const createSource = readFileSync(new URL('../requirement-create/CreateRequirementPage.tsx', import.meta.url), 'utf8');
const createSidebarSource = readFileSync(new URL('../requirement-create/CreateRequirementSidebar.tsx', import.meta.url), 'utf8');
const boardSource = readFileSync(new URL('./BoardPageV5.tsx', import.meta.url), 'utf8');
const sidebarSource = readFileSync(new URL('./RequirementDetailSidebarV5.tsx', import.meta.url), 'utf8');
const panelSource = readFileSync(new URL('./RequirementTranslationPanelV5.tsx', import.meta.url), 'utf8');
const errorBoundarySource = readFileSync(new URL('./RequirementTranslationErrorBoundary.tsx', import.meta.url), 'utf8');
const apiSource = readFileSync(new URL('../../api/translationOrderApi.ts', import.meta.url), 'utf8');

test('creates the translation flag as false by default and submits a boolean', () => {
    assert.match(createSidebarSource, /name="requiresTranslation"/);
    assert.match(createSidebarSource, /aria-label="选择是否涉及翻译"/);
    assert.match(createSource, /const DEFAULT_TRANSLATION_INVOLVEMENT = 'false'/);
    assert.match(createSource, /requiresTranslation: DEFAULT_TRANSLATION_INVOLVEMENT/);
    assert.match(createSource, /requiresTranslation: values\.requiresTranslation === 'true'/);
});

test('shows the translation panel only for an explicit true flag', () => {
    assert.match(boardSource, /req\.requiresTranslation === true \|\| translationPreviewEnabled \? \(/);
    assert.match(boardSource, /<RequirementTranslationPanelV5/);
    assert.match(sidebarSource, /onPatch\?\.\(\{ requiresTranslation \}\)/);
});

test('isolates translation module render failures from the requirement detail page', () => {
    assert.match(boardSource, /<RequirementTranslationErrorBoundary/);
    assert.match(boardSource, /resetKey=\{`\$\{req\.id\}:\$\{translationPreviewEnabled/);
    assert.match(errorBoundarySource, /static getDerivedStateFromError/);
    assert.match(errorBoundarySource, /翻译单模块加载失败/);
    assert.match(errorBoundarySource, /this\.setState\(\{ hasError: false \}\)/);
});

test('provides a development-only UI preview without calling Transflow', () => {
    assert.match(boardSource, /import\.meta\.env\.DEV && searchParams\.get\('translationPreview'\) === '1'/);
    assert.match(boardSource, /previewMode=\{translationPreviewEnabled\}/);
    assert.match(panelSource, /const TRANSLATION_PREVIEW_ORDERS/);
    assert.match(panelSource, /enabled: !previewMode && TRANSFLOW_READINESS\.apiReady/);
    assert.match(panelSource, /当前为 UI 预览模式，暂不跳转 Transflow/);
    assert.match(panelSource, /预览操作完成，未产生真实关联/);
    assert.match(panelSource, /placeholder="请输入 Transflow Task ID 或详情链接"/);
    assert.match(panelSource, /支持 Task ID，或包含 taskId 参数的 Transflow 详情页完整 URL/);
    assert.doesNotMatch(panelSource, /搜索翻译单 ID \/ 任务名称/);
    assert.doesNotMatch(panelSource, /searchTranslationOrders/);
});

test('implements the documented BFF contract in one API boundary', () => {
    assert.match(apiSource, /const TRANSLATION_ORDER_BFF_PATHS/);
    assert.match(apiSource, /fetchRequirementTranslationOrders/);
    assert.match(apiSource, /associateTranslationOrder/);
    assert.match(apiSource, /associate: \(requirementId: string, orderId: string\)/);
    assert.match(apiSource, /request\.put/);
    assert.match(apiSource, /TRANSLATION_ORDER_BFF_PATHS\.associate\(requirementId, orderId\.trim\(\)\)/);
    assert.doesNotMatch(apiSource, /request\.post/);
    assert.doesNotMatch(apiSource, /translation-orders\/associate/);
    assert.doesNotMatch(apiSource, /sortBy|sortOrder/);
    assert.match(apiSource, /unlinkTranslationOrder/);
    assert.doesNotMatch(panelSource, /\/openapi\/v1/);
    assert.match(panelSource, /enabled: !previewMode && TRANSFLOW_READINESS\.apiReady && Boolean\(req\.id\) && !collapsed/);
    assert.match(panelSource, /DEFAULT_TRANSFLOW_CREATE_PAGE_URL/);
    assert.match(panelSource, /requirementUrl: window\.location\.href/);
    assert.doesNotMatch(panelSource, /buildRequirementDetailFullPagePath\(req\.id/);
});

test('preserves create, associate, view and unlink interactions without a workflow node', () => {
    assert.match(panelSource, /disabled=\{!previewMode && !TRANSFLOW_READINESS\.createReady\}/);
    assert.match(panelSource, /disabled=\{!previewMode && !TRANSFLOW_READINESS\.apiReady\}/);
    assert.match(panelSource, /title=\{!previewMode && !TRANSFLOW_READINESS\.createReady \? '创建入口待接口联调' : '创建'\}/);
    assert.match(panelSource, /title=\{!previewMode && !TRANSFLOW_READINESS\.apiReady \? '关联接口待联调' : '关联'\}/);
    assert.match(panelSource, /title="查看翻译单"/);
    assert.match(panelSource, /onClick=\{\(\) => handleView\(order\)\}/);
    assert.match(panelSource, /<Eye aria-hidden \/>/);
    assert.match(panelSource, /mx-\[11px\]/);
    assert.doesNotMatch(panelSource, />\s*创建\s*<\/GateButton>/);
    assert.doesNotMatch(panelSource, />\s*关联\s*<\/GateButton>/);
    assert.doesNotMatch(panelSource, />\s*查看翻译单\s*<\/GateButton>/);
    assert.doesNotMatch(panelSource, /resolveTranslationStatusTag|resolveTranslationTypeTone|<Tag/);
    assert.doesNotMatch(panelSource, /var\(--app-accent\)|var\(--app-danger\)|查看翻译单 ↗/);
    assert.match(panelSource, /取消关联/);
    assert.match(boardSource, /!isTranslationFlowCard\(card\)/);
});
