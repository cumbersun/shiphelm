import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const sidebarSource = readFileSync(
    new URL('./RequirementDetailSidebarV5.tsx', import.meta.url),
    'utf8',
);
const boardSource = readFileSync(new URL('./BoardPageV5.tsx', import.meta.url), 'utf8');
const businessLineMultiCascaderSource = readFileSync(
    new URL('../../components/BusinessLineMultiCascader.tsx', import.meta.url),
    'utf8',
);

test('keeps watcher dropdown aligned to the sidebar capsule instead of growing with pills', () => {
    assert.match(
        sidebarSource,
        /function WatcherSidebarField[\s\S]*?innerClassName="overflow-hidden \[&>div\]:!w-full \[&>div\]:!min-w-0 \[&>div\]:!max-w-full"/,
    );
    assert.match(
        sidebarSource,
        /aria-label="添加关注人"[\s\S]*?<WatcherPillList users=\{selectedUsers\} \/>\s*<\/button>/,
    );
    assert.match(sidebarSource, /className="h-\[30px\] w-full min-w-0 max-w-full"/);
    assert.doesNotMatch(sidebarSource, /SIDEBAR_WATCHER_MULTISELECT_OVERLAY_CLASS/);
});

test('uses shared business selectors with readable option density', () => {
    assert.match(sidebarSource, /BusinessLineMultiCascader[\s\S]*?dropdownClassName=\{`\$\{SIDEBAR_COLLABORATION_BUSINESS_DROPDOWN_CLASS\}/);
    assert.match(sidebarSource, /SidebarBusinessLineSelect[\s\S]*?optionHeight=\{SIDEBAR_SELECT_OPTION_HEIGHT\}/);
    assert.doesNotMatch(sidebarSource, /SIDEBAR_COLLABORATION_BUSINESS_DROPDOWN_WIDTH/);
    assert.doesNotMatch(sidebarSource, /useSidebarFieldPopoverWidth/);
    assert.doesNotMatch(sidebarSource, /collaborationEditorWidth/);
    assert.doesNotMatch(sidebarSource, /panelWidth=/);
});
test('opens the collaboration business line dropdown on the first edit click', () => {
    assert.match(businessLineMultiCascaderSource, /defaultDropdownOpened\?: boolean/);
    assert.match(businessLineMultiCascaderSource, /defaultDropdownOpened,[\s\S]*?<MultiCascaderSelect[\s\S]*?defaultOpened=\{defaultDropdownOpened\}/);
});

test('requirement detail sidebar can search, patch and open related requirements', () => {
    assert.match(sidebarSource, /<SidebarGroup title="归属关联">[\s\S]*?<RelatedRequirementsSidebarField/);
    assert.match(sidebarSource, /relatedRequirementIds: next/);
    assert.match(sidebarSource, /excludeId: requirement\.id/);
    assert.match(sidebarSource, /enabled: editing/);
    assert.match(sidebarSource, /buildRelatedRequirementDetailPath/);
    assert.match(sidebarSource, /role=\{interactive \? 'link' : undefined\}/);
    assert.match(sidebarSource, /function RelatedRequirementEmptyHint[\s\S]*text-\[12px\][\s\S]*ProjectAddIcon[\s\S]*添加关联需求/);
    assert.match(sidebarSource, /targetComponent=\{\(\{ onClick, dropdownOpened \}\) => \(/);
    assert.match(sidebarSource, /popoverWidth=\{dropdownWidth\}/);
    assert.match(sidebarSource, /setDropdownWidth\(Math\.round\(width \* 1\.5\)\)/);
    assert.match(sidebarSource, /function RelatedRequirementHoverMenu/);
    assert.match(sidebarSource, /role="menuitem"/);
    assert.match(sidebarSource, /<RelatedRequirementHoverMenu items=\{selected\}>/);
    assert.match(sidebarSource, /<RelatedRequirementHoverMenu items=\{selected\}>[\s\S]*?<RelatedRequirementPillList items=\{selected\} collapseOverflow \/>/);
    assert.match(sidebarSource, /onMouseDown=\{\(event\) => \{[\s\S]*?openRelatedRequirement\(item\.value\)/);
    assert.match(sidebarSource, /hoverRect\.width \* 1\.25/);
    assert.match(sidebarSource, /rounded-\[4px\]/);
    assert.match(sidebarSource, /collapseOverflow/);
    assert.match(sidebarSource, /\+\{hiddenCount\}/);
    assert.match(sidebarSource, /RELATED_REQUIREMENT_PILL_CLASS = 'inline-flex h-5 min-h-5 items-center/);
    assert.match(sidebarSource, /className=\{`\$\{RELATED_REQUIREMENT_PILL_CLASS\} shrink-0 whitespace-nowrap`\}/);
    assert.match(sidebarSource, /className=\{`\$\{RELATED_REQUIREMENT_PILL_CLASS\} min-w-0 max-w-\[176px\] shrink/);
    assert.match(sidebarSource, /mergeRelatedRequirementOptions/);
    assert.match(sidebarSource, /isRelatedRequirementSearchOptionVisible\(search, option\)/);
});

test('renders a single attribute sidebar and imports the related-requirement selector', () => {
    assert.match(sidebarSource, /SearchMultiSelect as GateSearchMultiSelect/);
    assert.equal((boardSource.match(/<RequirementDetailSidebarV5\b/g) ?? []).length, 1);
    assert.doesNotMatch(boardSource, /RequirementBasicInfoSidebarSection/);
    assert.doesNotMatch(sidebarSource, /RequirementBasicInfoSidebarSection/);
});

test('restores the requirement template in the detail attributes', () => {
    assert.match(
        sidebarSource,
        /<SidebarPill icon=\{<CreateRequirementTypeIcon \/>\} value=\{requirement\.templateName \|\| '需求模板'\} muted=\{!requirement\.templateName\} label="类型" \/>[\s\S]*?<ActualProposerField[\s\S]*?\/>[\s\S]*?<ProposedAtField/,
    );
});
test('treats overlay layers outside the editing row as inside interactions', () => {
    assert.match(
        sidebarSource,
        /function isInsideOverlayLayer\(target: Element, container: HTMLElement \| null\)[\s\S]*?SIDEBAR_FIELD_TOP_LEVEL_LAYER_SELECTOR/,
    );
    assert.match(sidebarSource, /if \(isInsideOverlayLayer\(target, containerRef\.current\)\) return;/);
});

test('commits the latest collaboration draft and exits editing when dropdowns close', () => {
    assert.match(sidebarSource, /multiDraftRef\.current = nextDraft/);
    // 提交推迟到当前事件结束：Gate MultiSelect 有些关闭路径会先 onDropdownClose
    // 再补最后一次 onChange，同步读 ref 会提交关闭前的旧值
    assert.match(
        sidebarSource,
        /const dismissEditing = useCallback\(\(\) => \{[\s\S]*?queueMicrotask\(\(\) => \{[\s\S]*?new Set\(multiDraftRef\.current\)[\s\S]*?onChange\?\.\(next\)/,
    );
    // 提交窗口内不要用 props 覆盖草稿，否则删掉最后一个选项会被回填
    assert.match(sidebarSource, /if \(!editing && multiple && !multiCommitRef\.current\)/);
    assert.match(sidebarSource, /onDropdownClose=\{dismissEditing\}/);
    assert.match(sidebarSource, /onDropdownClose=\{\(\) => setEditing\(false\)\}/);
});
