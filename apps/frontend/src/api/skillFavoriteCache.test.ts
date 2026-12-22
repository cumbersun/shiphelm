import assert from 'node:assert/strict';
import test from 'node:test';
import {
    applySkillFavoriteState,
    beginSkillFavoriteRequest,
    buildSkillFavoritePath,
    endSkillFavoriteRequest,
    optimisticFavoriteState,
    restoreSkillFavoriteState,
} from './skillFavoriteCache.ts';

test('favorite pending guard rejects duplicate skill but allows another skill', () => {
    const pending = new Set<string>();
    assert.equal(beginSkillFavoriteRequest(pending, 'a'), true);
    assert.equal(beginSkillFavoriteRequest(pending, 'a'), false);
    assert.equal(beginSkillFavoriteRequest(pending, 'b'), true);
    endSkillFavoriteRequest(pending, 'a');
    assert.equal(beginSkillFavoriteRequest(pending, 'a'), true);
});

test('failed favorite restores only its skill and preserves another concurrent success', () => {
    const snapshot = {
        list: [
            { skillId: 'a', isFavorited: false, favoriteCount: 1 },
            { skillId: 'b', isFavorited: false, favoriteCount: 2 },
        ],
    };
    const current = {
        list: [
            { skillId: 'a', isFavorited: true, favoriteCount: 2 },
            { skillId: 'b', isFavorited: true, favoriteCount: 3 },
        ],
    };

    const restored = restoreSkillFavoriteState(current, snapshot, 'a');
    assert.deepEqual(restored.list[0], snapshot.list[0]);
    assert.deepEqual(restored.list[1], current.list[1]);
});

test('optimistic favorite toggles without producing a negative count', () => {
    assert.deepEqual(optimisticFavoriteState(false, 2, true), {
        isFavorited: true,
        favoriteCount: 3,
    });
    assert.deepEqual(optimisticFavoriteState(true, 0, false), {
        isFavorited: false,
        favoriteCount: 0,
    });
});

test('favorite state updates global lists, details and paged work-item skills', () => {
    const cached = {
        pages: [{
            skills: [
                { id: 'skill-1', isFavorited: false, favoriteCount: 1 },
                { id: 'skill-2', isFavorited: false, favoriteCount: 4 },
            ],
        }],
        detail: { skillId: 'skill-1', name: 'A', isFavorited: false, favoriteCount: 1 },
        list: [{ skillId: 'skill-1', isFavorited: false, favoriteCount: 1 }],
    };

    const updated = applySkillFavoriteState(cached, {
        skillId: 'skill-1',
        isFavorited: true,
        favoriteCount: 7,
    });

    assert.equal(updated.pages[0].skills[0].isFavorited, true);
    assert.equal(updated.pages[0].skills[0].favoriteCount, 7);
    assert.equal(updated.pages[0].skills[1].favoriteCount, 4);
    assert.equal(updated.detail.favoriteCount, 7);
    assert.equal(updated.list[0].favoriteCount, 7);
});

test('execution favorite path carries work item permission context', () => {
    assert.equal(
        buildSkillFavoritePath('skill/1', 'work item/1'),
        '/api/user/skill-favorites/skill%2F1?workItemId=work+item%2F1',
    );
    assert.equal(
        buildSkillFavoritePath('skill/1'),
        '/api/user/skill-favorites/skill%2F1',
    );
});
