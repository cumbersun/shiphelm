import { normalizeLegacySkillCategory } from './skillCategory';
import { timestampToMs } from './skillTime';

export type HubTab = 'all' | 'mine' | 'favorited';
export type HubSort = 'recent' | 'calls' | 'favorites';

interface SkillHubPresentationItem {
    skillId: string;
    category?: string | null;
    skillKey?: string | null;
    name?: string | null;
    displayName?: string | null;
    description?: string | null;
    applicableAudienceScenarios?: string | null;
    callCount?: number;
    favoriteCount?: number;
    createdAt?: number;
    updatedAt?: number;
}

const columnLabels: Record<HubTab, string[]> = {
    all: ['名称', '使用场景', '级别', '所有者', '版本', '调用次数', '收藏人数', '最近更新时间'],
    mine: ['名称', '使用场景', '级别', '所有者', '版本', '调用次数', '收藏', '最近创建时间'],
    favorited: ['名称', '分类', '级别', '创建者', '版本', '调用次数', '收藏', '最近创建时间'],
};

export function skillHubColumnLabels(tab: HubTab) {
    return columnLabels[tab];
}

export function sortSkillHubItems<T extends SkillHubPresentationItem>(skills: readonly T[], sort: HubSort): T[] {
    return [...skills].sort((a, b) => {
        if (sort === 'calls') {
            const callDiff = (b.callCount ?? 0) - (a.callCount ?? 0);
            if (callDiff !== 0) return callDiff;
        }
        if (sort === 'favorites') {
            const favoriteDiff = (b.favoriteCount ?? 0) - (a.favoriteCount ?? 0);
            if (favoriteDiff !== 0) return favoriteDiff;
        }
        const updatedDiff = timestampToMs(b.updatedAt ?? b.createdAt) - timestampToMs(a.updatedAt ?? a.createdAt);
        if (updatedDiff !== 0) return updatedDiff;
        return a.skillId.localeCompare(b.skillId);
    });
}

export function skillHubUsageLabel(skill: SkillHubPresentationItem) {
    const scenario = skill.applicableAudienceScenarios?.trim();
    if (scenario && scenario.length <= 12 && !/[：:·\n]/.test(scenario)) return scenario;
    return normalizeLegacySkillCategory(skill);
}

export function formatSkillHubUpdatedAt(value?: number, nowMs = Date.now()) {
    const updatedAtMs = timestampToMs(value);
    if (!updatedAtMs) return '—';
    const elapsedDays = Math.max(0, Math.floor((nowMs - updatedAtMs) / (24 * 60 * 60 * 1_000)));
    if (elapsedDays < 1) return '今天';
    if (elapsedDays < 30) return `${elapsedDays} 天前`;
    if (elapsedDays < 365) return `${Math.floor(elapsedDays / 30)} 月前`;
    return new Intl.DateTimeFormat('en-CA', {
        timeZone: 'Asia/Shanghai',
        year: 'numeric',
        month: '2-digit',
        day: '2-digit',
    }).format(new Date(updatedAtMs));
}
