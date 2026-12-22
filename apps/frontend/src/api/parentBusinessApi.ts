import {
    useMutation,
    useQuery,
    useQueryClient,
    type UseQueryOptions,
} from '@tanstack/react-query';
import { request } from '@/utils/request';
import type { IterationType } from '@/api/iterationApi';
import type { BusinessModule } from '@/api/businessModuleApi';

export type BusinessStatus = 'ACTIVE' | 'INACTIVE';
export type BusinessIterationMode = IterationType | 'none';
export type BusinessRepositoryTag = string;

export interface BusinessRepository {
    id: string;
    repoName: string;
    repoUrl: string;
    devTags: BusinessRepositoryTag[];
    createdBy?: string;
    createdAt: number;
    updatedAt: number;
}

export interface BusinessChild {
    id: string;
    spaceId: string;
    spaceName: string;
    name: string;
    description?: string;
    iterationType?: BusinessIterationMode | null;
    iterationMode?: BusinessIterationMode | null;
    status: BusinessStatus;
    wikiId?: string;
    createdBy?: string;
    createdByName?: string;
    updatedBy?: string;
    updatedByName?: string;
    createdAt: number;
    updatedAt: number;
    modules?: BusinessModule[];
    repositories?: BusinessRepository[];
    canManageRepositories?: boolean;
}

export interface ParentBusiness {
    id: string;
    spaceId: string;
    spaceName: string;
    name: string;
    description?: string;
    iterationType?: BusinessIterationMode | null;
    iterationMode?: BusinessIterationMode | null;
    status: BusinessStatus;
    wikiId?: string;
    createdBy?: string;
    createdByName?: string;
    updatedBy?: string;
    updatedByName?: string;
    createdAt: number;
    updatedAt: number;
    hasChildren: boolean;
    children: BusinessChild[];
    modules?: BusinessModule[];
    repositories?: BusinessRepository[];
    canManageRepositories?: boolean;
}

export interface BusinessDeleteConflictCounts {
    childrenCount: number;
    modulesCount: number;
}

export async function fetchBusinessDeleteConflictCounts(businessId: string): Promise<BusinessDeleteConflictCounts> {
    const { data } = await request.get<BusinessDeleteConflictCounts>(
        `/api/businesses/${encodeURIComponent(businessId)}/delete-check`,
    );
    return {
        childrenCount: Number(data.childrenCount ?? 0),
        modulesCount: Number(data.modulesCount ?? 0),
    };
}

export interface ParentBusinessListQuery {
    spaceId: string;
    parentId?: string;
    status?: BusinessStatus;
    keyword?: string;
    page?: number;
    pageSize?: number;
}

export interface ParentBusinessListResponse {
    list: ParentBusiness[];
    total: number;
    page?: number;
    pageSize?: number;
}
export interface BusinessSpaceTree {
    id: string;
    name: string;
    description?: string;
    status: BusinessStatus;
    businesses: ParentBusiness[];
}

export interface BusinessTreeResponse {
    list: BusinessSpaceTree[];
}

export function businessTreeQueryKey(spaceId?: string | null) {
    return ['businesses-tree', spaceId?.trim() || undefined] as const;
}

function normalizeBusinessSpaceTree(item: BusinessSpaceTree): BusinessSpaceTree {
    const businesses = Array.isArray(item.businesses)
        ? item.businesses.map((business) => normalizeParentBusiness({
            ...business,
            spaceId: business.spaceId || item.id,
            spaceName: business.spaceName || item.name,
        }))
        : [];
    return {
        ...item,
        businesses,
    };
}

export async function fetchBusinessTree(spaceId: string): Promise<BusinessTreeResponse> {
    const normalizedSpaceId = spaceId.trim();
    const { data } = await request.get<BusinessTreeResponse>(
        `/api/businesses-tree?spaceId=${encodeURIComponent(normalizedSpaceId)}`,
    );
    return {
        list: (data.list ?? []).map(normalizeBusinessSpaceTree),
    };
}

export function useBusinessTreeQuery(
    spaceId?: string | null,
    options?: Omit<UseQueryOptions<BusinessTreeResponse>, 'queryKey' | 'queryFn'>,
) {
    const normalizedSpaceId = spaceId?.trim() || undefined;
    return useQuery({
        queryKey: businessTreeQueryKey(normalizedSpaceId),
        queryFn: () => fetchBusinessTree(normalizedSpaceId!),
        ...options,
        enabled: Boolean(normalizedSpaceId) && (options?.enabled ?? true),
    });
}


export interface CreateParentBusinessInput {
    spaceId?: string;
    parentId?: string;
    name: string;
    description?: string;
    iterationMode?: BusinessIterationMode;
    status?: BusinessStatus;
}

export type PatchParentBusinessInput = Partial<CreateParentBusinessInput>;

function appendParentBusinessSearchParams(sp: URLSearchParams, query?: ParentBusinessListQuery) {
    if (!query) return;
    if (query.spaceId) sp.set('spaceId', query.spaceId);
    if (query.parentId !== undefined) sp.set('parentId', query.parentId);
    if (query.status) sp.set('status', query.status);
    if (query.keyword) sp.set('keyword', query.keyword);
    if (query.page !== undefined) sp.set('page', String(query.page));
    if (query.pageSize !== undefined) sp.set('pageSize', String(query.pageSize));
}

export function parentBusinessQueryKey(query?: ParentBusinessListQuery) {
    return [
        'businesses',
        query?.spaceId,
        query?.parentId,
        query?.status,
        query?.keyword,
        query?.page,
        query?.pageSize,
    ] as const;
}

export function configurableParentBusinessQueryKey(query?: ParentBusinessListQuery) {
    return [
        'businesses',
        'configurable',
        query?.spaceId,
        query?.parentId,
        query?.status,
        query?.keyword,
        query?.page,
        query?.pageSize,
    ] as const;
}

function normalizeParentBusiness(item: ParentBusiness): ParentBusiness {
    const children = Array.isArray(item.children)
        ? item.children.map((child) => ({
            ...child,
            iterationType: child.iterationType ?? child.iterationMode ?? item.iterationType ?? item.iterationMode,
            modules: Array.isArray(child.modules) ? child.modules : [],
            repositories: Array.isArray(child.repositories) ? child.repositories : [],
        }))
        : [];
    return {
        ...item,
        iterationType: item.iterationType ?? item.iterationMode,
        children,
        modules: Array.isArray(item.modules) ? item.modules : [],
        hasChildren: Boolean(item.hasChildren ?? children.length > 0),
    };
}

export async function fetchParentBusinesses(query?: ParentBusinessListQuery): Promise<ParentBusinessListResponse> {
    const sp = new URLSearchParams();
    appendParentBusinessSearchParams(sp, query);
    const qs = sp.toString();
    const { data } = await request.get<ParentBusinessListResponse>(
        qs ? `/api/businesses?${qs}` : '/api/businesses',
    );
    const list = (data.list ?? []).map(normalizeParentBusiness);
    return {
        list,
        total: data.total ?? list.length,
        page: data.page,
        pageSize: data.pageSize,
    };
}

export async function fetchConfigurableParentBusinesses(query?: ParentBusinessListQuery): Promise<ParentBusinessListResponse> {
    const sp = new URLSearchParams();
    appendParentBusinessSearchParams(sp, query);
    const qs = sp.toString();
    const { data } = await request.get<ParentBusinessListResponse>(
        qs ? `/api/businesses/configurable?${qs}` : '/api/businesses/configurable',
    );
    const list = (data.list ?? []).map(normalizeParentBusiness);
    return {
        list,
        total: data.total ?? list.length,
        page: data.page,
        pageSize: data.pageSize,
    };
}

export function useParentBusinessesQuery(
    query?: ParentBusinessListQuery,
    options?: Omit<UseQueryOptions<ParentBusinessListResponse>, 'queryKey' | 'queryFn'>,
) {
    return useQuery({
        queryKey: parentBusinessQueryKey(query),
        queryFn: () => fetchParentBusinesses(query),
        ...options,
        enabled: Boolean(query?.spaceId) && (options?.enabled ?? true),
    });
}

export function useConfigurableParentBusinessesQuery(
    query?: ParentBusinessListQuery,
    options?: Omit<UseQueryOptions<ParentBusinessListResponse>, 'queryKey' | 'queryFn'>,
) {
    return useQuery({
        queryKey: configurableParentBusinessQueryKey(query),
        queryFn: () => fetchConfigurableParentBusinesses(query),
        ...options,
        enabled: Boolean(query?.spaceId) && (options?.enabled ?? true),
    });
}

export function useCreateParentBusinessMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (body: CreateParentBusinessInput) => {
            const { data } = await request.post<ParentBusiness>('/api/businesses', body);
            return data;
        },
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['businesses'] });
            void queryClient.invalidateQueries({ queryKey: ['businesses-tree'] });
            void queryClient.invalidateQueries({ queryKey: ['spaces'] });
        },
    });
}

export function usePatchParentBusinessMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ id, patch }: { id: string; patch: PatchParentBusinessInput }) => {
            const { data } = await request.patch<ParentBusiness>(`/api/businesses/${id}`, patch);
            return data;
        },
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['businesses'] });
            void queryClient.invalidateQueries({ queryKey: ['businesses-tree'] });
            void queryClient.invalidateQueries({ queryKey: ['spaces'] });
        },
    });
}

export function useDeleteParentBusinessMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async (id: string) => {
            const { data } = await request.delete<{ id: string; message: string }>(`/api/businesses/${id}`);
            return data;
        },
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['businesses'] });
            void queryClient.invalidateQueries({ queryKey: ['businesses-tree'] });
            void queryClient.invalidateQueries({ queryKey: ['spaces'] });
        },
    });
}

export interface BusinessRepositoriesResponse {
    repositories: BusinessRepository[];
    addedCount?: number;
    duplicateCount?: number;
    invalidCount?: number;
}

export function useAddBusinessRepositoriesMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({
            businessId,
            repoUrls,
            devTags,
        }: {
            businessId: string;
            repoUrls: string[];
            devTags: BusinessRepositoryTag[];
        }) => {
            const { data } = await request.post<BusinessRepositoriesResponse>(
                `/api/businesses/${businessId}/repositories`,
                { repoUrls, devTags },
            );
            return data;
        },
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['businesses'] });
            void queryClient.invalidateQueries({ queryKey: ['businesses-tree'] });
        },
    });
}

export function useDeleteBusinessRepositoryMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ businessId, repositoryId }: { businessId: string; repositoryId: string }) => {
            const { data } = await request.delete<BusinessRepositoriesResponse>(
                `/api/businesses/${businessId}/repositories/${repositoryId}`,
            );
            return data;
        },
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['businesses'] });
            void queryClient.invalidateQueries({ queryKey: ['businesses-tree'] });
        },
    });
}

export interface EnsureBusinessNexusWikiResponse {
    businessId: string;
    wikiId: string;
    wikiName?: string;
    created: boolean;
}

export function useEnsureBusinessNexusWikiMutation(businessId?: string | null) {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async () => {
            if (!businessId) throw new Error('businessId is required');
            const { data } = await request.post<EnsureBusinessNexusWikiResponse>(
                `/api/businesses/${businessId}/nexus-wiki:ensure`,
            );
            return data;
        },
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: ['businesses'] });
            void queryClient.invalidateQueries({ queryKey: ['businesses-tree'] });
            void queryClient.invalidateQueries({ queryKey: ['nexus-wikis'] });
        },
    });
}

export interface BusinessLineCascaderOption {
    value: string;
    label: string;
    title?: string;
    disabled?: boolean;
    nonSelectable?: boolean;
    spaceId?: string;
    spaceName?: string;
    parentId?: string;
    parentName?: string;
    iterationType?: BusinessIterationMode | null;
    children?: BusinessLineCascaderOption[];
}

export interface ResolvedBusinessLine {
    id: string;
    name: string;
    level: number;
    label: string;
    iterationType?: BusinessIterationMode | null;
    spaceId?: string;
    spaceName?: string;
    parentId?: string;
    parentName?: string;
}

export function flattenBusinessTree(spaces: BusinessSpaceTree[]): ParentBusiness[] {
    return spaces.flatMap((space) => space.businesses ?? []);
}

export function getBusinessTreeCascaderOptions(
    spaces: BusinessSpaceTree[],
): BusinessLineCascaderOption[] {
    return spaces.map((space) => ({
        value: space.id,
        label: space.name,
        title: space.name,
        nonSelectable: true,
        spaceId: space.id,
        spaceName: space.name,
        children: (space.businesses ?? []).map((parent) => {
            const parentSpaceId = parent.spaceId?.trim() || space.id;
            const parentSpaceName = parent.spaceName?.trim() || space.name;
            const children = (parent.children ?? []).map((child) => ({
                value: child.id,
                label: child.name,
                title: `${space.name} / ${parent.name} / ${child.name}`,
                spaceId: child.spaceId?.trim() || parentSpaceId,
                spaceName: child.spaceName?.trim() || parentSpaceName,
                parentId: parent.id,
                parentName: parent.name,
                iterationType: child.iterationType ?? child.iterationMode ?? parent.iterationType ?? parent.iterationMode,
            }));
            return {
                value: parent.id,
                label: parent.name,
                title: `${space.name} / ${parent.name}`,
                spaceId: parentSpaceId,
                spaceName: parentSpaceName,
                iterationType: parent.iterationType ?? parent.iterationMode,
                children: children.length > 0 ? children : undefined,
            };
        }),
    }));
}

export function getSelectableBusinessTreeCascaderOptions(
    spaces: BusinessSpaceTree[],
): BusinessLineCascaderOption[] {
    return getBusinessTreeCascaderOptions(
        spaces
            .filter((space) => space.status === 'ACTIVE')
            .map((space) => ({
                ...space,
                businesses: (space.businesses ?? [])
                    .filter((parent) => parent.status === 'ACTIVE')
                    .map((parent) => ({
                        ...parent,
                        children: (parent.children ?? []).filter((child) => child.status === 'ACTIVE'),
                    })),
            })),
    );
}

export function getEditableBusinessTreeCascaderOptions(
    spaces: BusinessSpaceTree[],
): BusinessLineCascaderOption[] {
    return spaces
        .filter((space) => space.status === 'ACTIVE')
        .map((space) => ({
            value: space.id,
            label: space.name,
            title: space.name,
            nonSelectable: true,
            spaceId: space.id,
            spaceName: space.name,
            children: (space.businesses ?? []).map((parent) => {
                const parentDisabled = parent.status !== 'ACTIVE';
                const parentLabel = parentDisabled ? `${parent.name}（已停用）` : parent.name;
                const children = (parent.children ?? []).map((child) => {
                    const childDisabled = parentDisabled || child.status !== 'ACTIVE';
                    const childLabel = child.status === 'ACTIVE' ? child.name : `${child.name}（已停用）`;
                    return {
                        value: child.id,
                        label: childLabel,
                        title: `${space.name} / ${parentLabel} / ${childLabel}`,
                        disabled: childDisabled,
                        spaceId: space.id,
                        spaceName: space.name,
                        parentId: parent.id,
                        parentName: parent.name,
                        iterationType: child.iterationType ?? child.iterationMode ?? parent.iterationType ?? parent.iterationMode,
                    };
                });
                return {
                    value: parent.id,
                    label: parentLabel,
                    title: `${space.name} / ${parentLabel}`,
                    disabled: parentDisabled,
                    spaceId: space.id,
                    spaceName: space.name,
                    iterationType: parent.iterationType ?? parent.iterationMode,
                    children: children.length > 0 ? children : undefined,
                };
            }),
        }));
}

export function countSelectableBusinessTreeOptions(options: BusinessLineCascaderOption[]): number {
    return options.reduce((total, option) => {
        if (option.nonSelectable) {
            return total + countSelectableBusinessTreeOptions(option.children ?? []);
        }
        return total + 1;
    }, 0);
}

export function resolveBusinessLineOptionSelection(
    options: BusinessLineCascaderOption[],
    businessId?: string,
): ResolvedBusinessLine | null {
    if (!businessId) return null;

    const visit = (
        currentOptions: BusinessLineCascaderOption[],
        path: BusinessLineCascaderOption[],
    ): ResolvedBusinessLine | null => {
        for (const option of currentOptions) {
            const nextPath = [...path, option];
            if (option.value === businessId && !option.nonSelectable) {
                const parent = [...nextPath].reverse().find((item) => !item.nonSelectable && item.value !== option.value);
                return {
                    id: option.value,
                    name: option.label,
                    level: nextPath.length,
                    label: nextPath.map((item) => item.label).join(' / '),
                    iterationType: option.iterationType,
                    spaceId: option.spaceId,
                    spaceName: option.spaceName,
                    parentId: option.parentId ?? parent?.value,
                    parentName: option.parentName ?? parent?.label,
                };
            }
            const resolved = visit(option.children ?? [], nextPath);
            if (resolved) return resolved;
        }
        return null;
    };

    return visit(options, []);
}

export function resolveBusinessLineOptionLabels(
    options: BusinessLineCascaderOption[],
    businessIds?: string[],
): string[] {
    return (businessIds ?? []).map((id) => (
        resolveBusinessLineOptionSelection(options, id)?.label ?? id
    )).filter(Boolean);
}
export function normalizeBusinessLineSelectionIds(
    options: BusinessLineCascaderOption[],
    businessIds?: string[],
): string[] {
    const seen = new Set<string>();
    return (businessIds ?? []).flatMap((rawId) => {
        const id = rawId.trim();
        if (!id || seen.has(id)) return [];
        const option = findBusinessLineOptionById(options, id);
        if (option?.nonSelectable) return [];
        seen.add(id);
        return [id];
    });
}


export function resolveBusinessLineSelection(
    businessLines: ParentBusiness[],
    businessId?: string,
): ResolvedBusinessLine | null {
    if (!businessId) return null;
    for (const parent of businessLines) {
        if (parent.id === businessId) {
            return {
                id: parent.id,
                name: parent.name,
                level: 1,
                label: parent.name,
                iterationType: parent.iterationType,
            };
        }
        const child = parent.children?.find((item) => item.id === businessId);
        if (child) {
            return {
                id: child.id,
                name: child.name,
                level: 2,
                label: `${parent.name} / ${child.name}`,
                iterationType: child.iterationType ?? parent.iterationType,
                parentId: parent.id,
                parentName: parent.name,
            };
        }
    }
    return null;
}

export function getBusinessLineCascaderOptions(businessLines: ParentBusiness[]): BusinessLineCascaderOption[] {
    return businessLines
        .filter((parent) => parent.status === 'ACTIVE')
        .map((parent) => {
            const activeChildren = (parent.children ?? []).filter((child) => child.status === 'ACTIVE');
            if (activeChildren.length > 0) {
                return {
                    value: parent.id,
                    label: parent.name,
                    title: parent.name,
                    children: activeChildren.map((child) => ({
                        value: child.id,
                        label: child.name,
                        title: `${parent.name} / ${child.name}`,
                    })),
                };
            }
            return {
                value: parent.id,
                label: parent.name,
                title: parent.name,
            };
        });
}

function findBusinessLineOption(
    options: BusinessLineCascaderOption[],
    businessId: string,
    parentPath: string[] = [],
): { option: BusinessLineCascaderOption; path: string[] } | undefined {
    for (const option of options) {
        const path = [...parentPath, option.value];
        if (option.value === businessId) {
            return option.nonSelectable ? undefined : { option, path };
        }
        const child = findBusinessLineOption(option.children ?? [], businessId, path);
        if (child) return child;
    }
    return undefined;
}

function collectBusinessLineLeafPaths(
    option: BusinessLineCascaderOption,
    parentPath: string[],
): string[][] {
    const path = [...parentPath, option.value];
    const children = option.children ?? [];
    if (children.length === 0) {
        return option.nonSelectable ? [] : [path];
    }
    return children.flatMap((child) => collectBusinessLineLeafPaths(child, path));
}

export function resolveBusinessLineCascaderPath(
    options: BusinessLineCascaderOption[],
    businessId?: string,
): string[] | undefined {
    if (!businessId) return undefined;
    return findBusinessLineOption(options, businessId)?.path;
}

export function resolveBusinessLineCascaderPaths(
    options: BusinessLineCascaderOption[],
    businessIds?: string[],
): string[][] | undefined {
    if (!businessIds?.length) return undefined;
    const paths = businessIds.flatMap((businessId) => {
        const selected = findBusinessLineOption(options, businessId);
        if (!selected) return [];
        return selected.option.children?.length
            ? collectBusinessLineLeafPaths(selected.option, selected.path.slice(0, -1))
            : [selected.path];
    });
    return paths.length > 0 ? paths : undefined;
}


function findBusinessLineOptionById(
    options: BusinessLineCascaderOption[],
    businessId: string,
): BusinessLineCascaderOption | undefined {
    for (const option of options) {
        if (option.value === businessId) return option;
        const child = findBusinessLineOptionById(option.children ?? [], businessId);
        if (child) return child;
    }
    return undefined;
}


export function resolveBusinessLineLabels(
    businessLines: ParentBusiness[],
    businessIds?: string[],
): string[] {
    if (!businessIds?.length) return [];
    return businessIds
        .map((id) => resolveBusinessLineSelection(businessLines, id)?.label ?? id)
        .filter(Boolean);
}

export function normalizeBusinessIds(entity: { businessId?: string; businessIds?: string[] }): string[] {
    if (entity.businessIds?.length) return entity.businessIds;
    if (entity.businessId) return [entity.businessId];
    return [];
}

export function countSelectableBusinessLines(businessLines: ParentBusiness[]): number {
    return businessLines.reduce((total, parent) => {
        if (parent.status !== 'ACTIVE') return total;
        const activeChildren = (parent.children ?? []).filter((child) => child.status === 'ACTIVE');
        return total + (activeChildren.length > 0 ? activeChildren.length : 1);
    }, 0);
}
