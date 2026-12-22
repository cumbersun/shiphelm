import abeeHeadUrl from '@/assets/abee-head.webp';
import { ABEE_MENTION_USER_ID } from './activityAbeeMentionShared';

/** 动态区 / 提及 / 评论统一使用的 Abee 头像资源。 */
export const ABEE_AVATAR_URL = abeeHeadUrl;

export function isAbeeActor(actor?: { id?: string; name?: string } | null): boolean {
    if (!actor) return false;
    const id = actor.id?.trim().toLowerCase();
    if (id === ABEE_MENTION_USER_ID) return true;
    return actor.name?.trim().toLowerCase() === 'abee';
}

/** Abee 始终使用动态区统一头像，其余用户保留接口返回的头像。 */
export function resolveAbeeAwareAvatarUrl(
    actor?: { id?: string; name?: string; avatarUrl?: string } | null,
): string | undefined {
    if (isAbeeActor(actor)) return ABEE_AVATAR_URL;
    return actor?.avatarUrl;
}
