import { useMutation, useQueries, useQuery, useQueryClient, type UseQueryOptions } from '@tanstack/react-query';
import { request } from '@/utils/request';

export type BusinessModuleStatus = 'ACTIVE' | 'INACTIVE';

export interface BusinessModule {
    id: string;
    spaceId: string;
    businessId: string;
    name: string;
    description?: string;
    status: BusinessModuleStatus;
    version: number;
}

export interface BusinessModuleListResponse {
    items: BusinessModule[];
    total: number;
}

export interface CreateBusinessModuleInput {
    name: string;
    description?: string;
    status?: BusinessModuleStatus;
}

export type PatchBusinessModuleInput = Partial<CreateBusinessModuleInput> & { businessId?: string };

export function businessModulesQueryKey(businessId?: string | null) {
    return ['business-modules', businessId?.trim() || undefined] as const;
}

export async function fetchBusinessModules(businessId: string): Promise<BusinessModuleListResponse> {
    const { data } = await request.get<{ items?: BusinessModule[]; total?: number }>(
        `/api/businesses/${encodeURIComponent(businessId)}/modules`,
    );
    const items = Array.isArray(data.items) ? data.items : [];
    return { items, total: data.total ?? items.length };
}

export function useBusinessModulesByBusinessIds(businessIds: string[], enabled = true) {
    const normalizedIds = [...new Set(businessIds.map((id) => id.trim()).filter(Boolean))];
    const queries = useQueries({
        queries: normalizedIds.map((businessId) => ({
            queryKey: businessModulesQueryKey(businessId),
            queryFn: () => fetchBusinessModules(businessId),
            enabled,
        })),
    });
    const modulesByBusinessId = Object.fromEntries(
        normalizedIds.map((businessId, index) => [businessId, queries[index]?.data?.items ?? []]),
    ) as Record<string, BusinessModule[]>;
    return {
        modulesByBusinessId,
        isLoading: queries.some((query) => query.isLoading),
        isFetching: queries.some((query) => query.isFetching),
        isError: queries.some((query) => query.isError),
        error: queries.find((query) => query.error)?.error,
    };
}

export function useBusinessModulesQuery(
    businessId?: string | null,
    options?: Omit<UseQueryOptions<BusinessModuleListResponse>, 'queryKey' | 'queryFn'>,
) {
    const normalizedBusinessId = businessId?.trim() || undefined;
    return useQuery({
        queryKey: businessModulesQueryKey(normalizedBusinessId),
        queryFn: () => fetchBusinessModules(normalizedBusinessId!),
        ...options,
        enabled: Boolean(normalizedBusinessId) && (options?.enabled ?? true),
    });
}

export function useCreateBusinessModuleMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ businessId, body }: { businessId: string; body: CreateBusinessModuleInput }) => {
            const { data } = await request.post<BusinessModule>(
                `/api/businesses/${encodeURIComponent(businessId)}/modules`,
                body,
            );
            return data;
        },
        onSuccess: (_, variables) => {
            void queryClient.invalidateQueries({ queryKey: businessModulesQueryKey(variables.businessId) });
            void queryClient.invalidateQueries({ queryKey: ['businesses'] });
            void queryClient.invalidateQueries({ queryKey: ['businesses-tree'] });
        },
    });
}

export function usePatchBusinessModuleMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ businessId, moduleId, patch }: { businessId: string; moduleId: string; patch: PatchBusinessModuleInput }) => {
            const { data } = await request.patch<BusinessModule>(
                `/api/businesses/${encodeURIComponent(businessId)}/modules/${encodeURIComponent(moduleId)}`,
                patch,
            );
            return data;
        },
        onSuccess: (data, variables) => {
            void queryClient.invalidateQueries({ queryKey: businessModulesQueryKey(variables.businessId) });
            if (data.businessId !== variables.businessId) {
                void queryClient.invalidateQueries({ queryKey: businessModulesQueryKey(data.businessId) });
            }
            void queryClient.invalidateQueries({ queryKey: ['businesses'] });
            void queryClient.invalidateQueries({ queryKey: ['businesses-tree'] });
        },
    });
}

export function useSetBusinessModuleStatusMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ businessId, moduleId, status }: { businessId: string; moduleId: string; status: BusinessModuleStatus }) => {
            const { data } = await request.post<BusinessModule>(
                `/api/businesses/${encodeURIComponent(businessId)}/modules/${encodeURIComponent(moduleId)}/status`,
                { status },
            );
            return data;
        },
        onSuccess: (_, variables) => {
            void queryClient.invalidateQueries({ queryKey: businessModulesQueryKey(variables.businessId) });
            void queryClient.invalidateQueries({ queryKey: ['businesses'] });
            void queryClient.invalidateQueries({ queryKey: ['businesses-tree'] });
        },
    });
}

export interface BusinessModuleDeleteConflictCounts {
    childrenCount: number;
    businessReferencesCount: number;
    personnelModuleReferencesCount: number;
}

export async function fetchBusinessModuleDeleteConflictCounts(
    businessId: string,
    moduleId: string,
): Promise<BusinessModuleDeleteConflictCounts> {
    const { data } = await request.get<BusinessModuleDeleteConflictCounts>(
        `/api/businesses/${encodeURIComponent(businessId)}/modules/${encodeURIComponent(moduleId)}/delete-check`,
    );
    return {
        childrenCount: Number(data.childrenCount ?? 0),
        businessReferencesCount: Number(data.businessReferencesCount ?? 0),
        personnelModuleReferencesCount: Number(data.personnelModuleReferencesCount ?? 0),
    };
}

export type BusinessModuleDeleteResult = { id: string; message?: string };
export type BusinessModuleDeleteError = Error & { apiData?: { data?: BusinessModuleDeleteConflictCounts } };

export function getBusinessModuleDeleteConflictCounts(error: unknown): BusinessModuleDeleteConflictCounts | null {
    const data = (error as BusinessModuleDeleteError | null)?.apiData?.data;
    if (!data || typeof data !== 'object') return null;
    const counts = {
        childrenCount: Number(data.childrenCount ?? 0),
        businessReferencesCount: Number(data.businessReferencesCount ?? 0),
        personnelModuleReferencesCount: Number(data.personnelModuleReferencesCount ?? 0),
    };
    return Object.values(counts).every(Number.isFinite) ? counts : null;
}

export function useDeleteBusinessModuleMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ businessId, moduleId }: { businessId: string; moduleId: string }) => {
            const { data } = await request.delete<BusinessModuleDeleteResult>(
                `/api/businesses/${encodeURIComponent(businessId)}/modules/${encodeURIComponent(moduleId)}`,
            );
            return data;
        },
        onSuccess: (_, variables) => {
            void queryClient.invalidateQueries({ queryKey: businessModulesQueryKey(variables.businessId) });
            void queryClient.invalidateQueries({ queryKey: ['businesses'] });
            void queryClient.invalidateQueries({ queryKey: ['businesses-tree'] });
        },
    });
}
