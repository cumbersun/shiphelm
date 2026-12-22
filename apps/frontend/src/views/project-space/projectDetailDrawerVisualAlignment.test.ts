import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const drawerSource = readFileSync(
    new URL('./project-manage/detail/ProjectDetailDrawer.tsx', import.meta.url),
    'utf8',
);
const headerSource = readFileSync(
    new URL('./project-manage/detail/components/ProjectDetailDrawerHeader.tsx', import.meta.url),
    'utf8',
);
const markerStyleSource = readFileSync(new URL('../../ui/SectionHeaderTitle.css', import.meta.url), 'utf8');

test('uses the requirement detail gradient marker in project detail sections', () => {
    assert.match(drawerSource, /project-detail-content/);
    assert.match(markerStyleSource, /\.project-detail-content/);
});

test('matches the requirement drawer header treatment', () => {
    assert.match(headerSource, /isPageMode \? 'h-\[60px\]' : 'h-\[48px\]'/);
    assert.match(headerSource, /isPageMode \? 'text-\[20px\]' : 'text-\[16px\]'/);
    assert.match(headerSource, /requirement-detail-actions/);
    assert.match(headerSource, /requirement-detail-close/);
    assert.match(headerSource, /color-cmpt-button-soft-active/);
});

test('matches the requirement drawer previous and next controls', () => {
    assert.match(drawerSource, /enabled:hover:bg-\[var\(--color-cmpt-button-soft-active\)\]/);
    assert.match(drawerSource, /border border-solid border-transparent bg-\[var\(--color-cmpt-button-soft\)\]/);
    assert.match(drawerSource, /shadow-\[0_4px_12px_var\(--app-shadow-soft\)\]/);
    assert.match(drawerSource, /calc\(\$\{PROJECT_DETAIL_PREVIEW_NAVIGATION_RIGHT\} \+ 10px\)/);
});
