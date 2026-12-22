import { entityResolveResult } from '../read-result';
import { entityRefMatches } from '../entity-ref';
import type { AgentApiClient } from '../../backend/agent-api-client.service';

type EntityType = 'space' | 'project' | 'business' | 'template' | 'requirement' | 'bug' | 'node' | 'work_item' | 'user';

const FIELD_TYPES: Record<string, EntityType> = {
    space_id: 'space', project_id: 'project', business_id: 'business',
    primary_business_id: 'business', lead_business_id: 'business',
    template_id: 'template', requirement_id: 'requirement', requirement_ids: 'requirement',
    related_requirement_ids: 'requirement',
    bug_id: 'bug', node_id: 'node', work_item_id: 'work_item',
    owner_user_id: 'user', assignee_user_id: 'user',
    business_ids: 'business', collaboration_business_ids: 'business',
    owner_user_ids: 'user', assignee_user_ids: 'user', watcher_user_ids: 'user', member_user_ids: 'user',
};
const NESTED_USER_KEYS = new Set(['users', 'user_ids', 'add_user_ids', 'remove_user_ids']);
const NESTED_FIELDS = new Set(['members', 'member_changes', 'assignee_change', 'watcher_change']);

/** Resolve only presentation values; the caller must pass the original fields to the write executor. */
export async function confirmationDisplayFields(
    fields: Record<string, unknown>, api?: AgentApiClient,
): Promise<Record<string, unknown>> {
    if (!api) return fields;
    const display = { ...fields };
    const cache = new Map<string, Promise<string>>();
    const resolve = (type: EntityType, id: string): Promise<string> => {
        const key = `${type}:${id}`;
        let pending = cache.get(key);
        if (!pending) {
            pending = (async () => {
                const projectNumber = type === 'project' && /^(?:PRJ-)?\d+$/i.test(id.trim());
                const bugNumber = type === 'bug' && /^(?:BUG-)?\d+$/i.test(id.trim());
                // 名称解析走规范编号；写入参数仍保留调用方的原始引用。
                const query = projectNumber
                    ? `PRJ-${id.trim().replace(/^PRJ-/i, '').replace(/^0+(?=\d)/, '').padStart(4, '0')}`
                    : id;
                const parsed = entityResolveResult.safeParse(await api.request(
                    'POST', '/api/agent/entities:resolve',
                    { query, entity_types: [type], limit: 2 },
                ));
                const entity = parsed.success ? parsed.data.entity : undefined;
                const exactRequirementNumber = type === 'requirement' && /^REQ-\d+$/i.test(id.trim())
                    && entity?.secondary_text?.trim().toUpperCase() === id.trim().toUpperCase();
                // 编号查询必须核对后端回传的规范编号。
                const numberPattern = projectNumber ? /^PRJ-\d+$/i : bugNumber ? /^BUG-\d+$/i : undefined;
                const referenceMatches = numberPattern
                    ? numberPattern.test(entity?.secondary_text?.trim() ?? '')
                        && entityRefMatches(id, undefined, entity?.secondary_text)
                    : entity?.id === id || exactRequirementNumber;
                if (!parsed.success || parsed.data.resolution !== 'resolved'
                    || entity?.entity_type !== type || !referenceMatches
                    || !entity.display_name.trim() || entity.display_name === id) {
                    throw new Error(`确认卡 ${type} 名称无法确认`);
                }
                return entity.display_name;
            })();
            cache.set(key, pending);
        }
        return pending;
    };
    await Promise.all(Object.entries(fields).map(async ([key, value]) => {
        const type = FIELD_TYPES[key];
        if (key === 'collaboration_business_changes' && Array.isArray(value)) {
            display[key] = JSON.stringify(await Promise.all(value.map(async item => ({
                ...item, business_ids: await Promise.all(item.business_ids.map((id: string) => resolve('business', id))),
            }))));
            return;
        }
        if (NESTED_FIELDS.has(key) && value !== undefined) {
            const replaceUsers = async (item: unknown): Promise<unknown> => {
                if (Array.isArray(item)) return Promise.all(item.map(replaceUsers));
                if (!item || typeof item !== 'object') return item;
                const mapped = { ...item } as Record<string, unknown>;
                await Promise.all(Object.entries(mapped).map(async ([nestedKey, nestedValue]) => {
                    if (NESTED_USER_KEYS.has(nestedKey) && Array.isArray(nestedValue)) {
                        mapped[nestedKey] = await Promise.all(nestedValue.map((id) =>
                            typeof id === 'string' ? resolve('user', id) : id));
                    }
                }));
                return mapped;
            };
            display[key] = JSON.stringify(await replaceUsers(value));
            return;
        }
        if (!type) return;
        if (typeof value === 'string' && value.trim()) display[key] = await resolve(type, value);
        if (Array.isArray(value) && value.every((item) => typeof item === 'string')) {
            display[key] = await Promise.all(value.map((item) => resolve(type, item)));
        }
    }));
    return display;
}
