import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./SpaceSkillManagementTab.tsx', import.meta.url), 'utf8');

test('skill hub cards use fixed three-column desktop layout with favorite affordance', () => {
    assert.match(
        source,
        /md:grid-cols-2 xlg:grid-cols-3/,
    );
    assert.match(
        source,
        /aria-label=\{skill\.isFavorited \? '取消收藏' : '收藏 Skill'\}/,
    );
    assert.match(
        source,
        /hover:border-solid/,
    );
    assert.doesNotMatch(
        source,
        /hover:border-dashed/,
    );
});

test('skill hub detail drawer uses explicit open state', () => {
    assert.match(source, /const \[detailDrawerOpen, setDetailDrawerOpen\] = useState\(false\);/);
    assert.match(source, /setDetailDrawerOpen\(true\);/);
    assert.match(source, /<RightDrawer open=\{detailDrawerOpen\}/);
    assert.match(source, /onOpenChange=\{handleDetailDrawerOpenChange\}/);
    assert.match(source, /Skill 不存在或已被删除/);
    assert.doesNotMatch(source, /<RightDrawer open=\{Boolean\(selected\)\}/);
});

test('skill hub detail drawer ignores outside close while child modals are open', () => {
    assert.match(source, /const handleDetailDrawerOpenChange = \(open: boolean\) => \{/);
    assert.match(source, /ignoreNextDetailDrawerCloseRef\.current = true;/);
    assert.match(source, /if \(ignoreNextDetailDrawerCloseRef\.current\) return;/);
    assert.match(source, /if \(editTarget \|\| visibilityTarget\) return;/);
    assert.match(source, /closeSkillDrawer\(\);/);
});

test('skill hub empty state uses the shared empty-state visual', () => {
    assert.match(source, /function SkillEmptyState/);
    assert.match(source, /empty-nodata\.svg/);
});
