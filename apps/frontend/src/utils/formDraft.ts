/**
 * 新建表单的本地草稿。
 *
 * 用于新建需求 / 新建 BUG / 新建任务：抽屉被关掉（点空白、切页面、误触）时内容不丢，
 * 下次打开原样恢复；只有提交成功才清除。
 *
 * 存 localStorage，因此只接受可 JSON 序列化的值 —— dayjs 由调用方转成字符串再存，
 * 附件（File）一律不进草稿。
 */

const FORM_DRAFT_STORAGE_PREFIX = 'aicp.form-draft.v1';

/** 草稿有效期。超过这个时长的草稿读取时直接丢弃，避免恢复出几周前的半成品。 */
export const FORM_DRAFT_MAX_AGE_MS = 7 * 24 * 60 * 60 * 1000;

export type FormDraftScene = 'requirement-create' | 'bug-create' | 'feedback-create' | 'feedback-node' | 'work-item-create' | 'activity-comment';

interface FormDraftEnvelope<T> {
    v: 1;
    savedAt: number;
    values: T;
}

/**
 * 拼 storage key。scope 用来隔离同一场景下的不同上下文
 * （不同空间的新建需求、不同需求下的新建 BUG / 新建任务），串了就会把草稿恢复到别人身上。
 */
export function buildFormDraftKey(scene: FormDraftScene, scope: Array<string | null | undefined>) {
    const normalizedScope = scope.map((part) => String(part ?? '').trim() || 'none');
    return [FORM_DRAFT_STORAGE_PREFIX, scene, ...normalizedScope].join('.');
}

export function isFormDraftEnvelope(value: unknown, now = Date.now()): value is FormDraftEnvelope<unknown> {
    if (!value || typeof value !== 'object' || Array.isArray(value)) return false;
    const envelope = value as Partial<FormDraftEnvelope<unknown>>;
    if (envelope.v !== 1) return false;
    if (typeof envelope.savedAt !== 'number' || !Number.isFinite(envelope.savedAt)) return false;
    if (now - envelope.savedAt > FORM_DRAFT_MAX_AGE_MS) return false;
    if (!envelope.values || typeof envelope.values !== 'object') return false;
    return true;
}

/**
 * 读草稿。版本不符、超期、JSON 损坏都当作没有草稿，并把这条记录清掉。
 * 一切 storage 异常（隐私模式、配额满）都静默降级 —— 草稿是锦上添花，不能拖垮表单。
 */
export function readFormDraft<T>(key: string, now = Date.now()): T | null {
    if (typeof window === 'undefined') return null;
    try {
        const raw = window.localStorage.getItem(key);
        if (!raw) return null;
        const parsed: unknown = JSON.parse(raw);
        if (!isFormDraftEnvelope(parsed, now)) {
            window.localStorage.removeItem(key);
            return null;
        }
        return parsed.values as T;
    } catch {
        return null;
    }
}

export function writeFormDraft<T>(key: string, values: T, now = Date.now()) {
    if (typeof window === 'undefined') return;
    const envelope: FormDraftEnvelope<T> = { v: 1, savedAt: now, values };
    try {
        window.localStorage.setItem(key, JSON.stringify(envelope));
    } catch {
        // 配额满或隐私模式，放弃本次保存
    }
}

export function clearFormDraft(key: string) {
    if (typeof window === 'undefined') return;
    try {
        window.localStorage.removeItem(key);
    } catch {
        // 同上，忽略
    }
}

/**
 * 清掉所有过期草稿。挂在写入路径上顺带执行，避免换了空间 / 换了需求后旧 key 无限堆积。
 */
export function pruneExpiredFormDrafts(now = Date.now()) {
    if (typeof window === 'undefined') return;
    try {
        const expiredKeys: string[] = [];
        for (let index = 0; index < window.localStorage.length; index += 1) {
            const key = window.localStorage.key(index);
            if (!key || !key.startsWith(`${FORM_DRAFT_STORAGE_PREFIX}.`)) continue;
            const raw = window.localStorage.getItem(key);
            if (!raw) continue;
            let parsed: unknown;
            try {
                parsed = JSON.parse(raw);
            } catch {
                expiredKeys.push(key);
                continue;
            }
            if (!isFormDraftEnvelope(parsed, now)) expiredKeys.push(key);
        }
        expiredKeys.forEach((key) => window.localStorage.removeItem(key));
    } catch {
        // 忽略
    }
}

/**
 * 写入或清除：内容为空时不留下空草稿，否则下次打开会恢复出一张空表单还弹「已恢复」提示。
 */
export function saveOrClearFormDraft<T>(key: string, values: T | null, now = Date.now()) {
    if (values === null) {
        clearFormDraft(key);
        return;
    }
    pruneExpiredFormDrafts(now);
    writeFormDraft(key, values, now);
}

/**
 * 归一化后再比较，用来判断「表单有没有被真正填写过」。
 *
 * 会剔除 undefined / null / 空串 / 空数组，并对对象 key 排序，
 * 这样「没填」和「填了又清空」不会被当成两种状态。
 */
export function normalizeDraftValue(value: unknown): unknown {
    if (value === undefined || value === null || value === '') return undefined;
    if (Array.isArray(value)) {
        const items = value.map(normalizeDraftValue).filter((item) => item !== undefined);
        return items.length ? items : undefined;
    }
    if (typeof value === 'object') {
        const entries = Object.entries(value as Record<string, unknown>)
            .map(([key, item]) => [key, normalizeDraftValue(item)] as const)
            .filter(([, item]) => item !== undefined)
            .sort(([a], [b]) => a.localeCompare(b));
        return entries.length ? Object.fromEntries(entries) : undefined;
    }
    if (typeof value === 'string') {
        const trimmed = value.trim();
        return trimmed || undefined;
    }
    return value;
}

export function hasDraftChanges(values: unknown, baseline: unknown): boolean {
    return JSON.stringify(normalizeDraftValue(values) ?? null)
        !== JSON.stringify(normalizeDraftValue(baseline) ?? null);
}
