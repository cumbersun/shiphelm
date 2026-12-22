/**
 * @file src/components/advanced-entity/viewManagementTree.ts
 * @module query-views
 * @description 视图管理列表的收藏继承、文件夹分页与文件夹路径展开。
 * @owner hankin
 */
import type { ViewFolder, ViewFavorite } from '@/api/queryViewManagementApi';
import type { EntityView } from './advancedEntityTypes';
import type { EntityViewEntityFilter } from './entityViewManagementModel';
export type ViewManagementTab = 'all' | 'favorites' | 'created';
export type ViewTreeRow = { id: string; depth: number; kind: 'folder'; folder: ViewFolder; count: number }
    | { id: string; depth: number; kind: 'view'; view: EntityView; folderPath?: string };
export const UNFILED_FOLDER_ID = 'unfiled';
/** Folder actions persist batches; each star reflects its own stored record. */
export function createFavoriteResolver(_folders: ViewFolder[], favorites: ViewFavorite[]) {
    const keys = new Set(favorites.map(favorite => `${favorite.kind}:${favorite.id}`));
    return (kind: ViewFavorite['kind'], id: string, _folderId?: string) => {
        const direct = keys.has(`${kind}:${id}`);
        return { direct, inherited: false, active: direct };
    };
}
export function favoriteState(kind: ViewFavorite['kind'], id: string, folders: ViewFolder[], favorites: ViewFavorite[], folderId?: string) {
    return createFavoriteResolver(folders, favorites)(kind, id, folderId);
}
export function visibleManagementViews(views: EntityView[], folders: ViewFolder[], favorites: ViewFavorite[], tab: ViewManagementTab, userId: string | undefined, keyword: string, entity: EntityViewEntityFilter, scope: string) {
    const query = keyword.trim().toLocaleLowerCase();
    const resolveFavorite = createFavoriteResolver(folders, favorites);
    return views.filter((view) => {
        if (entity !== 'all' && view.entity !== entity) return false;
        const ownership = view.management?.ownership ?? (view.visibility === 'private' ? 'personal' : 'space');
        if (scope !== 'all' && ownership !== scope) return false;
        if (query && !view.name.toLocaleLowerCase().includes(query)) return false;
        if (tab === 'created' && (!userId || view.ownerUserId !== userId)) return false;
        if (tab === 'favorites' && !resolveFavorite('view', view.id, view.management?.folderId).active) return false;
        return true;
    }).sort((a, b) => (b.createdAt ?? 0) - (a.createdAt ?? 0) || a.id.localeCompare(b.id));
}
export function buildViewTreeRows(folders: ViewFolder[], allMatches: EntityView[], pageViews: EntityView[], collapsed: Set<string>, forceExpand: boolean, includeEmpty: boolean, retainedFolders: Set<string> = new Set()): ViewTreeRow[] {
    const result: ViewTreeRow[] = [];
    const byId = new Map(folders.map(folder => [folder.id, folder]));
    const children = new Map<string, ViewFolder[]>();
    for (const folder of folders) {
        const parent = folder.parentId ?? '';
        const siblings = children.get(parent) ?? [];
        siblings.push(folder);
        children.set(parent, siblings);
    }
    const folderFor = (view: EntityView) => byId.has(view.management?.folderId ?? '') ? view.management!.folderId : UNFILED_FOLDER_ID;
    const counts = new Map<string, number>();
    const pageCounts = new Map<string, number>();
    const pageByFolder = new Map<string, EntityView[]>();
    const addCount = (target: Map<string, number>, view: EntityView) => {
        const id = folderFor(view);
        target.set(id, (target.get(id) ?? 0) + 1);
        const parent = byId.get(id)?.parentId;
        if (parent && parent !== id) target.set(parent, (target.get(parent) ?? 0) + 1);
    };
    allMatches.forEach(view => addCount(counts, view));
    pageViews.forEach(view => {
        addCount(pageCounts, view);
        const id = folderFor(view);
        const entries = pageByFolder.get(id) ?? [];
        entries.push(view);
        pageByFolder.set(id, entries);
    });
    const roots = folders.filter((f) => !f.parentId);
    const append = (folder: ViewFolder, depth: number) => {
        const count = counts.get(folder.id) ?? 0;
        const onPage = pageCounts.get(folder.id) ?? 0;
        if (!includeEmpty && !onPage && !retainedFolders.has(folder.id)) return;
        if (count > 0 && !onPage) return;
        result.push({ id: `folder:${folder.id}`, kind: 'folder', folder, depth, count });
        if (!forceExpand && collapsed.has(folder.id)) return;
        (children.get(folder.id) ?? []).forEach((child) => append(child, depth + 1));
        (pageByFolder.get(folder.id) ?? []).forEach((view) => result.push({ id: view.id, kind: 'view', depth: depth + 1, view }));
    };
    roots.forEach((root) => append(root, 0));
    (pageByFolder.get(UNFILED_FOLDER_ID) ?? []).forEach(view => result.push({ id: view.id, kind: 'view', depth: 0, view }));
    return result;
}
export function viewFolderOptions(folders: ViewFolder[]) {
    const byId = new Map(folders.map((f) => [f.id, f]));
    return folders.map((f) => ({ value: f.id, label: f.parentId ? `${byId.get(f.parentId)?.name ?? ''} / ${f.name}` : f.name, scope: f.scope ?? 'space', disabled: f.displayOnly === true }));
}

export function favoriteFolderPaths(folders: ViewFolder[], favorites: ViewFavorite[]): Set<string> {
    const retained = new Set<string>();
    const byId = new Map(folders.map((f) => [f.id, f]));
    const resolveFavorite = createFavoriteResolver(folders, favorites);
    for (const folder of folders) {
        if (!resolveFavorite('folder', folder.id).active) continue;
        let id: string | undefined = folder.id;
        while (id && !retained.has(id)) { retained.add(id); id = byId.get(id)?.parentId; }
    }
    return retained;
}

/** Each root folder (with descendants) or standalone view occupies one outer item. */
export function paginateViewTreeRows(rows: ViewTreeRow[], page: number, pageSize: number) {
    let rootIndex = -1;
    return rows.filter(row => {
        if (row.depth === 0) rootIndex += 1;
        return rootIndex >= (page - 1) * pageSize && rootIndex < page * pageSize;
    });
}

export function searchViewRows(folders: ViewFolder[], views: EntityView[]): ViewTreeRow[] {
    const byId = new Map(folders.map(folder => [folder.id, folder]));
    return views.map(view => {
        const path: string[] = [];
        const visited = new Set<string>();
        let folder = byId.get(view.management?.folderId ?? '');
        while (folder && !visited.has(folder.id)) {
            visited.add(folder.id);
            path.unshift(folder.name);
            folder = byId.get(folder.parentId ?? '');
        }
        return { id: view.id, kind: 'view', depth: 0, view, folderPath: path.join(' / ') || undefined };
    });
}

/** A reverse scan identifies the branches that continue beyond each visible row. */
export function viewTreeGuides(rows: ReadonlyArray<{ depth: number }>) {
    const guides: boolean[][] = new Array(rows.length);
    const siblings: boolean[] = [];
    for (let i = rows.length - 1; i >= 0; i--) {
        const depth = rows[i].depth;
        siblings.length = depth + 1;
        guides[i] = Array.from({ length: depth }, (_, level) => Boolean(siblings[level + 1]));
        siblings[depth] = true;
    }
    return guides;
}
