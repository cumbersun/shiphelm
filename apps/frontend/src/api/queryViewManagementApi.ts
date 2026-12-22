/**
 * @file src/api/queryViewManagementApi.ts
 * @module query-views
 * @description 视图归档、收藏、固定清单及共享展示配置接口。
 * @owner hankin
 */
import { request } from '@/utils/request';
import type { QueryViewDto } from './queryPlatformApi';

export type QueryViewSettings = {
    readBusinessIds?: string[];
    ownership?: 'space' | 'personal';
    showTerminated?: boolean;
    sourceSpaceId?: string;
    sourceSpaceIds?: string[];
    folderId: string;
    viewType: 'condition' | 'fixed';
    description: string;
    color: 'none' | 'priority' | 'status' | 'type';
    columnWidths: Record<string, number>;
    columnNames: Record<string, string>;
    fixedLeft: string[];
    itemIds: string[];
    revision: number;
};
export type ViewFolder = {
    /** True for folders disclosed only as a readable view’s path. */
    displayOnly?: boolean;
    scope?: 'space' | 'personal';
    ownerId?: string;
    readUserIds?: string[];
    writeUserIds?: string[];
    id: string;
    spaceId: string;
    businessId: string;
    parentId: string;
    name: string;
    canMaintain: boolean;
    canCreateChild?: boolean;
};
export type ViewFavorite = { kind: 'view' | 'folder'; id: string };
export type ViewManagementCatalog = {
    folders: ViewFolder[];
    businesses: Array<{ id: string; name: string; parentId?: string; memberIds?: string[] }>;
    favorites: ViewFavorite[];
    canCreateRoot: boolean;
    canCreateSpaceView?: boolean;
};
export { defaultViewSettings } from './queryViewManagementDefaults';
export async function fetchViewManagementCatalog(spaceId: string): Promise<ViewManagementCatalog> {
    return (await request.get<ViewManagementCatalog>('/api/query/view-management', { params: { spaceId } })).data;
}
export async function createViewFolder(folder: Pick<ViewFolder, 'name' | 'spaceId' | 'businessId' | 'parentId' | 'scope' | 'readUserIds' | 'writeUserIds'>): Promise<ViewFolder> {
    return (await request.post<ViewFolder>('/api/query/view-folders', folder)).data;
}
export async function renameViewFolder(id: string, name: string): Promise<void> {
    await request.patch(`/api/query/view-folders/${encodeURIComponent(id)}`, { name });
}
export async function updateViewFolder(id: string, folder: Pick<ViewFolder, 'name' | 'businessId' | 'parentId' | 'readUserIds' | 'writeUserIds'>): Promise<ViewFolder> {
    return (await request.patch<ViewFolder>(`/api/query/view-folders/${encodeURIComponent(id)}`, folder)).data;
}
export async function deleteViewFolder(id: string): Promise<void> {
    await request.delete(`/api/query/view-folders/${encodeURIComponent(id)}`);
}
export async function copyViewFolder(id: string): Promise<ViewFolder> {
    return (await request.post<ViewFolder>(`/api/query/view-folders/${encodeURIComponent(id)}/copy`)).data;
}
export async function copyQueryView(id: string): Promise<QueryViewDto> {
    return (await request.post<QueryViewDto>(`/api/query/views/${encodeURIComponent(id)}/copy`)).data;
}
export async function setViewFavorite(kind: ViewFavorite['kind'], id: string, favorite: boolean): Promise<void> {
    await request.post('/api/query/view-favorites', { kind, id, favorite });
}
export async function saveViewSettings(id: string, settings: QueryViewSettings): Promise<QueryViewSettings> {
    return (await request.patch<QueryViewSettings>(`/api/query/views/${encodeURIComponent(id)}/settings`, settings)).data;
}
