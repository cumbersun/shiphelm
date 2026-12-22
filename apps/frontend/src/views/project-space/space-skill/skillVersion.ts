export const DEFAULT_SKILL_VERSION = 'v1.0';
const VERSION_PART_PATTERN = /^\d{1,2}$/;
const SKILL_VERSION_INPUT_PATTERN = /^v\d{1,2}\.\d{1,2}$/i;

function normalizeVersionPart(value: string | undefined, fallback: number) {
    const part = (value || '').trim();
    if (!VERSION_PART_PATTERN.test(part)) {
        return fallback;
    }
    const parsed = Number.parseInt(part, 10);
    return Number.isFinite(parsed) && parsed >= 0 ? parsed : fallback;
}

export function isSkillVersionInputValid(value?: string | null) {
    return SKILL_VERSION_INPUT_PATTERN.test((value || '').trim());
}

export function normalizeSkillVersion(value?: string | null) {
    const raw = (value || '').trim().replace(/^v/i, '');
    if (!raw) {
        return DEFAULT_SKILL_VERSION;
    }
    const parts = raw.split('.');
    const major = normalizeVersionPart(parts[0], 1);
    const parsedMinor = normalizeVersionPart(parts[1], 0);
    // 兼容历史三段版本数据：旧版本如 v1.0.5 在展示、写入和编辑默认值里映射为 v1.5。
    // 后续历史数据清理完成后，可以删除这段三段版本兼容逻辑。
    const legacyPatch = normalizeVersionPart(parts[2], 0);
    const minor = parsedMinor === 0 && legacyPatch > 0 ? legacyPatch : parsedMinor;
    return `v${major}.${minor}`;
}

export function nextSkillVersion(value?: string | null) {
    // 编辑历史三段版本时，先归一化为新的两段版本，再按第二段递增。
    const normalized = normalizeSkillVersion(value).replace(/^v/i, '');
    let [major, minor] = normalized.split('.').map((part) => normalizeVersionPart(part, 0));
    minor += 1;
    if (minor > 99) {
        minor = 0;
        major = (major || 1) + 1;
    }
    return `v${major || 1}.${minor}`;
}

export function skillVersionLabel(value?: string | null) {
    return normalizeSkillVersion(value);
}
