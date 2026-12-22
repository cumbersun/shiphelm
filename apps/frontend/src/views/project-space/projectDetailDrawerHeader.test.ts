import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const projectDetailSource = readFileSync(new URL('./project-manage/detail/ProjectDetailDrawer.tsx', import.meta.url), 'utf8');
const projectDetailModelSource = readFileSync(new URL('./project-manage/detail/ProjectDetailDrawerModel.ts', import.meta.url), 'utf8');
const projectDetailHeaderSource = readFileSync(new URL('./project-manage/detail/components/ProjectDetailDrawerHeader.tsx', import.meta.url), 'utf8');
const projectDetailSidebarSource = readFileSync(new URL('./project-manage/detail/ProjectDetailSidebar.tsx', import.meta.url), 'utf8');
const sidebarFormFieldsSource = readFileSync(new URL('./project-manage/detail/sidebar/projectSidebarFormFields.tsx', import.meta.url), 'utf8');

test('toggles project detail drawer fullscreen state without navigating to the current detail route', () => {
    assert.match(
        projectDetailHeaderSource,
        /<Tooltip title=\{isFullscreen \? '取消全屏' : '全屏'\} placement="bottom">/,
    );
    assert.match(
        projectDetailHeaderSource,
        /aria-label=\{isFullscreen \? '取消全屏' : '全屏'\}/,
    );
    assert.match(
        projectDetailHeaderSource,
        /onClick=\{\(\) => onSyncFullscreen\(!isFullscreen\)\}/,
    );
    assert.match(
        projectDetailHeaderSource,
        /\{isFullscreen \? <CollapseIcon \/> : <RequirementFullscreenIcon \/>\}/,
    );
    assert.match(projectDetailHeaderSource, /RequirementCopyLinkIcon/);
    assert.match(projectDetailHeaderSource, /copyText\(detailUrl\)/);
    assert.match(projectDetailHeaderSource, /message: '链接已复制'/);
    assert.match(projectDetailHeaderSource, /RequirementMoreActionsIcon/);
    assert.match(projectDetailHeaderSource, /title="更多"/);
    assert.doesNotMatch(projectDetailHeaderSource, /onClick=\{\(\) => navigate\(detailPath\)\}/);
});

test('drives the project drawer fullscreen state from the URL', () => {
    // 全屏态落在 projectFullscreen 上，刷新/分享链接可直接以全屏打开；整页模式不参与
    assert.match(
        projectDetailSource,
        /const isFullscreen = !isPageMode && readProjectFullscreen\(searchParams\);/,
    );
    assert.match(projectDetailSource, /mergeProjectFullscreenParams\(current, next\)/);
    assert.doesNotMatch(projectDetailSource, /useState\(false\);\s*\/\/ isFullscreen/);
    assert.doesNotMatch(projectDetailSource, /setIsFullscreen/);
});

test('writes requirementId when opening a related requirement drawer', () => {
    assert.match(projectDetailSource, /REQUIREMENT_ID_QUERY_PARAM/);
    assert.match(projectDetailSource, /next\.set\(REQUIREMENT_ID_QUERY_PARAM, id\)/);
    assert.match(projectDetailSource, /readOpenedRequirementId/);
    assert.doesNotMatch(projectDetailSource, /next\.set\('previewId'/);
});

test('keeps global navigation and nested previews focusable in both project drawer states', () => {
    assert.match(projectDetailSource, /trapped=\{false\}/);
    assert.equal(projectDetailSource.match(/<ProjectDetailShell/g)?.length, 2);
    assert.doesNotMatch(projectDetailSource, /<Drawer[\s>]/);
});

test('adds the system-admin project delete overflow action and Gate UI confirmation', () => {
    assert.match(projectDetailSource, /useDeleteProjectMutation/);
    assert.match(projectDetailSource, /canUserDeleteProject\(projectForDisplay, currentUser\)/);
    assert.match(projectDetailSource, /<RequirementConfirmDialogV5/);
    assert.match(projectDetailSource, /title="确定删除项目"/);
    assert.match(projectDetailModelSource, /删除后无法恢复/);
    assert.match(projectDetailModelSource, /请先手动解绑后再删除项目/);
    assert.match(projectDetailSource, /fetchProjectRelatedProjects\(projectForDisplay\.id\)/);
    assert.match(projectDetailSource, /fetchDashboardRequirements\(/);
    assert.match(projectDetailSource, /buildProjectDeleteConfirm/);
    assert.match(projectDetailSource, /confirmDisabled=\{deleteConfirmState\.confirmDisabled\}/);
    assert.match(projectDetailSource, /relatedRequirementCount/);
    assert.match(projectDetailSource, /zIndex=\{1600\}/);
    assert.match(projectDetailHeaderSource, /canDeleteProject/);
    assert.match(projectDetailHeaderSource, /aria-label="更多"/);
    assert.match(projectDetailHeaderSource, /删除项目/);
});

test('uses borderless sidebar field editing aligned with project create drawer', () => {
    assert.match(projectDetailSidebarSource, /ProjectDetailSidebarFieldRow/);
    assert.match(projectDetailSidebarSource, /ProjectSidebarGroup/);
    assert.match(sidebarFormFieldsSource, /PROJECT_SIDEBAR_TRANSPARENT_SELECT_CLASS_NAMES/);
    assert.match(sidebarFormFieldsSource, /SidebarFieldSelectSlot/);
    assert.match(projectDetailSidebarSource, /editKey: 'approvalDate'[\s\S]*?ProjectSidebarFormDatePicker/);
});

test('keeps the right property sidebar fixed while four tabs switch only the left content', () => {
    assert.match(projectDetailSource, /<aside[\s\S]*?data-project-detail-sidebar/);
    assert.match(projectDetailSource, /from '@gate\/gate-ui'/);
    assert.match(projectDetailSource, /<Tabs[\s\S]*?type="primary"/);
    assert.match(projectDetailSource, /PROJECT_DETAIL_PRIMARY_TAB_CLASS_NAMES/);
    assert.match(projectDetailSource, /detailTabs\.map\(\(tab\) =>/);
    assert.match(projectDetailSource, /<Tabs\.Tab key=\{tab\.key\} value=\{tab\.key\}/);
    assert.match(projectDetailSource, /activeTab === 'overview'/);
    assert.match(projectDetailSource, /activeTab === 'activity'/);
    assert.match(projectDetailSource, /activeTab === 'related'/);
    assert.match(projectDetailSource, /activeTab === 'members'/);
    assert.doesNotMatch(projectDetailSource, /items=\{detailTabs\.map/);
    assert.doesNotMatch(projectDetailSource, /<nav[\s\S]*?<button[\s\S]*?detailTabs\.map/);
});
