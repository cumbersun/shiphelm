import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const requirementDetailSource = readFileSync(
    new URL('../../views/requirement-lifecycle/RequirementDetailSidebarV5.tsx', import.meta.url),
    'utf8',
);
const bugDetailSource = readFileSync(
    new URL('../../views/project-space/bugs/ProjectSpaceBugDetailPage.tsx', import.meta.url),
    'utf8',
);
const requirementCreateSource = readFileSync(
    new URL('../../views/requirement-create/CreateRequirementPage.tsx', import.meta.url),
    'utf8',
);
const bugCreateSource = readFileSync(
    new URL('../../views/project-space/bugs/BugCreateModal.tsx', import.meta.url),
    'utf8',
);
const tagFieldSource = readFileSync(
    new URL('./WorkItemTagField.tsx', import.meta.url),
    'utf8',
);

test('renders the shared tag editor only in requirement and bug details', () => {
    assert.match(requirementDetailSource, /<WorkItemTagField[\s\S]*?entity="requirement"/);
    assert.match(bugDetailSource, /<WorkItemTagField[\s\S]*?entity="bug"/);
    assert.doesNotMatch(requirementCreateSource, /WorkItemTagField/);
    assert.doesNotMatch(bugCreateSource, /WorkItemTagField/);
});

test('keeps tag edits as a draft and saves once when the dropdown closes', () => {
    const selectionHandler = tagFieldSource.match(
        /const handleSelectionChange = \(nextIds: string\[\]\) => \{([\s\S]*?)\n    \};/,
    )?.[1] ?? '';

    assert.match(selectionHandler, /setLocalTags\(nextTags\)/);
    assert.doesNotMatch(selectionHandler, /persist|mutateAsync/);
    assert.match(tagFieldSource, /onDropdownClose=\{handleDropdownClose\}/);
    assert.match(tagFieldSource, /const handleDropdownClose = \(createName\?: string\) => \{[\s\S]*?commitDraft\(createName\)/);
});

test('uses the top search box and creates an unmatched tag with Enter', () => {
    assert.match(tagFieldSource, /withSearchBox/);
    assert.match(tagFieldSource, /searchPlaceholder="搜索\/添加标签"/);
    assert.match(tagFieldSource, /onSearchChange=\{handleSearchChange\}/);
    assert.match(tagFieldSource, /onKeyDownCapture=\{handleSearchKeyDown\}/);
    assert.match(tagFieldSource, /event\.key !== 'Enter'/);
    assert.match(tagFieldSource, /handleDropdownClose\(normalizedSearchValue\)/);
    assert.doesNotMatch(tagFieldSource, /footerSection=/);
    assert.doesNotMatch(tagFieldSource, /aria-label="新建标签名称"/);
    assert.doesNotMatch(tagFieldSource, /createInputVisible|createSelected/);
});

test('uses a compact search box and resets its internal value after close', () => {
    assert.match(tagFieldSource, /const \[searchSessionKey, setSearchSessionKey\] = useState\(0\)/);
    assert.match(tagFieldSource, /setSearchSessionKey\(\(current\) => current \+ 1\)/);
    assert.match(tagFieldSource, /key=\{searchSessionKey\}/);
    assert.match(tagFieldSource, /dropdownSize="sm"/);
});
