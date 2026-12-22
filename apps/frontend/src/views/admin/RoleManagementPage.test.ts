import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./RoleManagementPage.tsx', import.meta.url), 'utf8');

test('role management keeps page size controlled and forwards it to the query', () => {
    assert.match(source, /const \[pageSize, setPageSize\] = useState\(DEFAULT_PAGE_SIZE\);/);
    assert.match(source, /\{ page, pageSize, keyword, spaceId:/);
    assert.match(source, /pageSize=\{pageSize\}/);
    assert.match(source, /onChange=\{\(nextPage, nextPageSize\) => \{\s*setPage\(nextPage\);\s*setPageSize\(nextPageSize\);/);
});

test('role editor keeps the Owner tab and submits owner for the current space', () => {
    assert.match(source, /<Tabs\.Tab value="owner">Owner角色<\/Tabs\.Tab>/);
    assert.match(source, /<Tabs\.Panel value="owner">/);
    assert.match(source, /owner: spaceId \? pendingOwner : undefined/);
    assert.match(source, /const ownerOnly = !isSystemAdmin && selectedSpace\?\.is_space_admin === true;/);
    assert.doesNotMatch(source, /普通员工角色/);
});
