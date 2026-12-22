import assert from 'node:assert/strict';
import test from 'node:test';
import { isFavoritedHubSkill, isMineHubSkill, shouldApplyHubCatalogFilters } from './skillHubFilters.ts';

test('mine tab excludes admin-editable skills created by other users', () => {
    assert.equal(
        isMineHubSkill(
            { createdBy: 'creator-user-id', canEdit: true },
            { userId: 'admin-user-id', user_key: 'admin-user-key', is_super_admin: true },
        ),
        false,
    );
});

test('mine tab includes skills created by the current user id', () => {
    assert.equal(
        isMineHubSkill(
            { createdBy: 'current-user-id', canEdit: false },
            { userId: 'current-user-id', user_key: 'current-user-key' },
        ),
        true,
    );
});

test('mine tab includes skills created by the current user key fallback', () => {
    assert.equal(
        isMineHubSkill(
            { createdBy: 'current-user-key', canEdit: false },
            { userId: 'current-user-id', user_key: 'current-user-key' },
        ),
        true,
    );
});

test('mine tab applies category and level filters', () => {
    assert.equal(shouldApplyHubCatalogFilters('mine'), true);
});

test('all tab applies category and level filters', () => {
    assert.equal(shouldApplyHubCatalogFilters('all'), true);
});

test('favorited tab only includes favorited skills', () => {
    assert.equal(isFavoritedHubSkill({ isFavorited: true }), true);
    assert.equal(isFavoritedHubSkill({ isFavorited: false }), false);
    assert.equal(isFavoritedHubSkill({}), false);
});

test('favorited tab applies category and level filters', () => {
    assert.equal(shouldApplyHubCatalogFilters('favorited'), true);
});
