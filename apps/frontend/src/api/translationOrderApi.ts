import { request } from '@/utils/request';
import {
    mapTranslationOrderPage,
    type TranslationOrderApiPage,
} from './translationOrderMapper';

export type TranslationOrderStatusGroup = 'PENDING' | 'IN_PROGRESS' | 'COMPLETED' | 'CANCELLED' | string;

export interface TranslationOrderType {
    code: string;
    label: string;
}

export interface TranslationOrderStatus {
    code: string;
    label: string;
    group?: TranslationOrderStatusGroup;
}

export interface TranslationOrderOwner {
    id: string;
    name: string;
    claimState?: string;
}

export interface TranslationOrderItem {
    associationId?: string;
    translationOrderId: string;
    taskName: string;
    taskType: TranslationOrderType;
    status: TranslationOrderStatus;
    mcmOwner: TranslationOrderOwner | null;
    detailUrl: string;
    expectedDeadline?: string | null;
    createdAt: string;
    updatedAt?: string;
    linkedAt?: string;
    canUnlink?: boolean;
    unlinkDisabledReason?: string | null;
    associationState?: 'UNLINKED' | 'LINKED_CURRENT' | 'LINKED_OTHER' | string;
    canAssociate?: boolean;
    associateDisabledReason?: string | null;
}

export interface TranslationOrderPagination {
    page: number;
    pageSize: number;
    totalItems: number;
    totalPages: number;
    hasNext: boolean;
}

export interface TranslationOrderPage {
    items: TranslationOrderItem[];
    pagination: TranslationOrderPagination;
}

export interface TranslationOrderListQuery {
    page?: number;
    pageSize?: number;
}

const TRANSLATION_ORDER_BFF_PATHS = {
    linkedList: (requirementId: string) => `/api/requirements/${encodeURIComponent(requirementId)}/translation-orders`,
    associate: (requirementId: string, orderId: string) => (
        `/api/requirements/${encodeURIComponent(requirementId)}/translation-orders/${encodeURIComponent(orderId)}`
    ),
    unlink: (requirementId: string, orderId: string) => (
        `/api/requirements/${encodeURIComponent(requirementId)}/translation-orders/${encodeURIComponent(orderId)}`
    ),
} as const;

/**
 * Codrive BFF contract. The backend owns the Transflow service token and maps
 * these same-origin routes to Transflow OpenAPI; the browser must not call the
 * service-token API directly.
 */
export async function fetchRequirementTranslationOrders(
    requirementId: string,
    query: TranslationOrderListQuery = {},
): Promise<TranslationOrderPage> {
    const { data } = await request.get<TranslationOrderApiPage>(
        TRANSLATION_ORDER_BFF_PATHS.linkedList(requirementId),
        {
            params: {
                page: query.page ?? 1,
                pageSize: query.pageSize ?? 20,
            },
            skipErrorToast: true,
        },
    );
    return mapTranslationOrderPage(data);
}

export async function associateTranslationOrder(requirementId: string, orderId: string): Promise<void> {
    await request.put(
        TRANSLATION_ORDER_BFF_PATHS.associate(requirementId, orderId.trim()),
        undefined,
        { skipErrorToast: true },
    );
}

export async function unlinkTranslationOrder(requirementId: string, orderId: string): Promise<void> {
    await request.delete(
        TRANSLATION_ORDER_BFF_PATHS.unlink(requirementId, orderId),
        { skipErrorToast: true },
    );
}
