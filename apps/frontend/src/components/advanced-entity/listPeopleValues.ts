import type { AvatarStackItem } from '@/ui/AvatarStack';
import { queryViewColumnMatches, readSafeJsonPath, type QueryViewSchemaColumn } from './queryViewPageModel';

export function isListPeopleColumn(column: QueryViewSchemaColumn) {
    return queryViewColumnMatches(column, ['created_by', 'requirement_creator', 'assignee_user', 'pmo', 'pdo', 'to', 'qco']);
}

/** Only actual IDs are identities; never split a formatted list of names. */
export function readListPeople(row: Record<string, unknown>, column: QueryViewSchemaColumn, dicts?: Record<string, Record<string, string>>): AvatarStackItem[] {
    const raw = readSafeJsonPath(row, column.jsonPath);
    const ids = (Array.isArray(raw) ? raw : [raw]).filter((value): value is string => typeof value === 'string' && Boolean(value.trim()));
    const records = [row.creator, ...(Array.isArray(row.assignees) ? row.assignees : []), ...(Array.isArray(row.members) ? row.members : [])]
        .filter((value): value is Record<string, unknown> => Boolean(value) && typeof value === 'object' && !Array.isArray(value));
    const nestedUsers = records.flatMap(item => Array.isArray(item.users) ? item.users.filter((user): user is Record<string, unknown> => Boolean(user) && typeof user === 'object' && !Array.isArray(user)) : []);
    records.push(...nestedUsers);
    const creator = queryViewColumnMatches(column, ['created_by', 'requirement_creator']);
    return [...new Set(ids)].map(id => {
        const user = records.find(item => (item.userId ?? item.id) === id);
        const creatorId = row.createdById ?? row.createdBy ?? row.created_by;
        const name = user?.username ?? user?.userName ?? user?.name ?? (creator && creatorId === id ? row.createdByName : undefined) ?? dicts?.[column.dictKey ?? column.key]?.[id];
        const avatar = user?.avatarUrl ?? (creator && creatorId === id ? row.createdByAvatarUrl : undefined);
        return { id, name: typeof name === 'string' && name ? name : '未知用户', avatarUrl: typeof avatar === 'string' ? avatar : undefined };
    });
}

export function mapListPeopleValues(row: Record<string, unknown>, columns: QueryViewSchemaColumn[], dicts?: Record<string, Record<string, string>>) {
    return Object.fromEntries(columns.filter(isListPeopleColumn).map(column => [column.key, readListPeople(row, column, dicts)]));
}
