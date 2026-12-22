import type {
    TranslationOrderPage,
    TranslationOrderPagination,
} from './translationOrderApi.js';

export interface TranslationOrderApiOwner {
    user_key?: string;
    openId?: string;
    name?: string;
}

export interface TranslationOrderApiItem {
    orderId: string;
    taskTitle: string;
    taskType: { code: string; name: string };
    status: { code: string; name: string };
    expectedDeadline?: string | null;
    mcmOwner?: TranslationOrderApiOwner | null;
    creator?: string;
    requirementSource?: string;
    requirementId?: string;
    requirementUrl?: string;
    detailUrl: string;
    createdAt: string;
}

export interface TranslationOrderApiPage {
    items: TranslationOrderApiItem[];
    pagination: TranslationOrderPagination;
}

function mapTranslationOrderOwner(owner?: TranslationOrderApiOwner | null) {
    if (!owner) return null;
    const userKey = owner.user_key?.trim() ?? '';
    const openId = owner.openId?.trim() ?? '';
    const explicitName = owner.name?.trim() ?? '';
    const id = userKey || openId || explicitName;
    const name = explicitName || userKey || openId;
    return id && name ? { id, name } : null;
}

export function mapTranslationOrderPage(page: TranslationOrderApiPage): TranslationOrderPage {
    return {
        items: (page.items ?? []).map((item) => ({
            translationOrderId: item.orderId,
            taskName: item.taskTitle,
            taskType: {
                code: item.taskType?.code ?? '',
                label: item.taskType?.name ?? '',
            },
            status: {
                code: item.status?.code ?? '',
                label: item.status?.name ?? '',
            },
            expectedDeadline: item.expectedDeadline,
            mcmOwner: mapTranslationOrderOwner(item.mcmOwner),
            detailUrl: item.detailUrl,
            createdAt: item.createdAt,
        })),
        pagination: page.pagination,
    };
}
