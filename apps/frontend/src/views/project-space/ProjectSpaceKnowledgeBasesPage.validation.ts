import type { LifecycleUser } from '@/api/requirementApi';

const NEXUS_DEFAULT_EMAIL_SUFFIX = '@gate.me';

export function normalizeNexusUserEmail(identity?: string | null) {
    const trimmed = identity?.trim().toLowerCase() ?? '';
    if (!trimmed) return '';
    return trimmed.includes('@') ? trimmed : `${trimmed}${NEXUS_DEFAULT_EMAIL_SUFFIX}`;
}

export function matchLifecycleUserByIdentity(users: LifecycleUser[] | undefined, identity: string) {
    const normalizedIdentity = normalizeNexusUserEmail(identity);
    if (!normalizedIdentity) return null;
    return (
        users?.find((user) => {
            const normalizedUserKey = normalizeNexusUserEmail(user.userKey);
            return normalizedUserKey === normalizedIdentity;
        }) ?? null
    );
}
