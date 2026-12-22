import { describe, expect, it } from 'vitest';
import { ABEE_AVATAR_URL, isAbeeActor, resolveAbeeAwareAvatarUrl } from './abeeAvatar';

describe('abeeAvatar', () => {
    it('detects abee by id or name', () => {
        expect(isAbeeActor({ id: 'abee' })).toBe(true);
        expect(isAbeeActor({ name: 'Abee' })).toBe(true);
        expect(isAbeeActor({ id: 'user-1', name: '张三' })).toBe(false);
    });

    it('uses the brand avatar for Abee and preserves ordinary user avatars', () => {
        expect(resolveAbeeAwareAvatarUrl({ id: 'abee', name: 'abee' })).toBe(ABEE_AVATAR_URL);
        expect(resolveAbeeAwareAvatarUrl({ id: 'abee', avatarUrl: 'https://cdn.example/a.png' })).toBe(
            ABEE_AVATAR_URL,
        );
        expect(resolveAbeeAwareAvatarUrl({ id: 'user-1', name: '张三' })).toBeUndefined();
        expect(resolveAbeeAwareAvatarUrl({ id: 'user-1', avatarUrl: 'https://cdn.example/a.png' })).toBe('https://cdn.example/a.png');
    });
});
