/**
 * @file src/api/queryViewManagementDefaults.ts
 * @module query-views
 * @description 视图管理共享类型与交互支持。
 * @owner hankin
 */
import type { QueryViewSettings } from './queryViewManagementApi';
export function defaultViewSettings(): QueryViewSettings {
    return { sourceSpaceId: '', folderId: '', viewType: 'condition', description: '', color: 'none', columnWidths: {}, columnNames: {}, fixedLeft: [], itemIds: [], revision: 0 };
}
