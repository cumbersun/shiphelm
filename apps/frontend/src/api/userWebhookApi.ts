import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { request } from '@/utils/request';

/**
 * 个人 Webhook（REQ-3732）的前端数据层。
 *
 * 一条纪律：**这里不出现任何事件字符串字面量**。
 * 事件目录与人话说法全部来自 /api/user-webhooks/catalog，由后端从 events.go 派生。
 * 前端写死的话，后端加了事件两边就会漂，页面上会冒出机器名。
 */

export interface UserWebhookItem {
    id: string;
    name: string;
    /** 接收地址明文。地址不是秘密（签名密钥才是），编辑时要拿它回填。 */
    url: string;
    secretTail?: string;
    events: string[];
    eventLabels: string[];
    /** 平台一共多少种事件，列表上显示「已勾 3 / 共 36」用它，前端不写死。 */
    eventTotal: number;
    enabled: boolean;
    pausedBySystem: boolean;
    pausedReasonText?: string;
    consecutiveFailures?: number;
    /** 输出格式：raw=原始 JSON（给程序）、lark=Lark 群消息（给人）。由后端按地址自动认，可手改。 */
    format: 'raw' | 'lark';
    lastDeliveryStatus?: string;
    lastDeliveredAt?: string;
    createdAt: string;
    updatedAt: string;
}

export interface UserWebhookListResponse {
    items: UserWebhookItem[];
    /** 已用条数与上限：页面据此禁用「新建」并给提示。上限真正的门禁在后端事务里。 */
    used: number;
    limit: number;
}

export interface UserWebhookEvent {
    type: string;
    label: string;
    hint?: string;
    /** 所属对象的人话名（需求 / Bug / 工作项 …），用于分组与筛选。 */
    domain: string;
    /** 动作的人话名（新建 / 更新 / 状态变化 …）。 */
    action: string;
}

export interface UserWebhookCatalogResponse {
    events: UserWebhookEvent[];
}

/** 新建只要名字和地址（D22）：事件在建完之后到编辑抽屉里勾。 */
export interface CreateUserWebhookInput {
    name: string;
    url: string;
}

export interface CreateUserWebhookResponse {
    webhook: UserWebhookItem;
    /** 自定义地址的签名密钥，**只在这一次出现**；关掉弹窗就再也取不回来。 */
    secret?: string;
}

export interface PatchUserWebhookInput {
    name?: string;
    url?: string;
    /** 整体替换，传 [] 表示取消订阅所有事件（这是合法状态，不是清空失败）。 */
    events?: string[];
    enabled?: boolean;
    /** 输出格式。不传 = 不改；改地址时后端会自动重认，显式传则以用户为准。 */
    format?: 'raw' | 'lark';
}

export interface UserWebhookDelivery {
    id: string;
    eventType: string;
    eventLabel: string;
    status: string;
    statusText: string;
    reasonText?: string;
    attemptCount: number;
    /** 这条是「发一条测试」造出来的，背后没有真事件，不能重发。 */
    isTest: boolean;
    /** 这条现在能不能重发。判据在服务端（见 repo.ReplayableDeliveryStatus），页面不自己抄一份。 */
    replayable: boolean;
    /** 平台有没有**能力确认**对方真收下了。false = 只知道对方回了 2xx。 */
    deliveryConfirmed: boolean;
    /** 对方回的话（截断）。让"回了 2xx 但其实没收下"看得见。 */
    responseExcerpt?: string;
    /** 推的是哪一条：编号 / 标题 / 事后状态 / 详情页链接。测试件全空。 */
    objectType?: string;
    objectId?: string;
    objectNo?: string;
    objectTitle?: string;
    objectStatus?: string;
    /** 平台枚举里的中文；认不出为空，页面退回原值。 */
    objectStatusText?: string;
    /** 变更前状态，只在 *.status_changed 且信封带 changes.status 时有值。 */
    objectStatusFrom?: string;
    objectStatusFromText?: string;
    /** 改了什么，一行一条、已渲染成人话（与 Lark 消息同一份措辞）；状态永远第一行。 */
    changeLines?: string[];
    objectUrl?: string;
    createdAt: string;
    updatedAt: string;
}

export interface UserWebhookDeliveryAttempt {
    attemptNo: number;
    startedAt: string;
    finishedAt?: string;
    responseStatus: number;
    reasonText?: string;
}

/** 单条投递的完整证据：我们发了什么、对方回了什么、每次尝试。列表不带，点开才取。 */
export interface UserWebhookDeliveryDetail extends UserWebhookDelivery {
    requestBody: string;
    requestHeaders: Record<string, string>;
    responseStatus: number;
    responseBody: string;
    attempts: UserWebhookDeliveryAttempt[];
}

const USER_WEBHOOKS_QUERY_KEY = ['user-webhooks'] as const;
const USER_WEBHOOK_CATALOG_QUERY_KEY = ['user-webhooks', 'catalog'] as const;

function webhookPath(id: string, suffix = '') {
    return `/api/user-webhooks/${encodeURIComponent(id)}${suffix}`;
}

export async function fetchUserWebhooks(): Promise<UserWebhookListResponse> {
    const { data } = await request.get<UserWebhookListResponse>('/api/user-webhooks');
    return { items: data?.items ?? [], used: data?.used ?? 0, limit: data?.limit ?? 0 };
}

/**
 * isFeatureDisabledError 后端在个人推送总开关关着时回 503 + FEATURE_DISABLED。
 *
 * 必须能识别出来：这类错误**不该重试**。React Query 默认重试三次，
 * 期间页面一直停在"加载中…"，用户看到的是一个永远转圈的页面，
 * 而不是"这个功能还没开"——2026-09-15 在 test 环境实测就是这个现象。
 */
export function isFeatureDisabledError(error: unknown): boolean {
    if (!error) return false;
    const message = error instanceof Error ? error.message : String(error);
    return message.includes('FEATURE_DISABLED');
}

export function useUserWebhooksQuery() {
    return useQuery({
        queryKey: USER_WEBHOOKS_QUERY_KEY,
        queryFn: fetchUserWebhooks,
        // 功能没开就是没开，重试多少次都一样；其余错误仍给一次重试机会。
        retry: (failureCount, error) => !isFeatureDisabledError(error) && failureCount < 1,
    });
}

export function useUserWebhookCatalogQuery() {
    return useQuery({
        queryKey: USER_WEBHOOK_CATALOG_QUERY_KEY,
        queryFn: async (): Promise<UserWebhookCatalogResponse> => {
            const { data } = await request.get<UserWebhookCatalogResponse>('/api/user-webhooks/catalog');
            return { events: data?.events ?? [] };
        },
        // 目录基本不变，缓存久一点；真变了也只是少几个新事件，刷新页面即可。
        staleTime: 5 * 60 * 1000,
    });
}

export function useUserWebhookDeliveriesQuery(id: string | null) {
    return useQuery({
        queryKey: ['user-webhooks', 'deliveries', id],
        enabled: Boolean(id),
        queryFn: async (): Promise<UserWebhookDelivery[]> => {
            const { data } = await request.get<{ items: UserWebhookDelivery[] }>(webhookPath(id as string, '/deliveries'));
            return data?.items ?? [];
        },
    });
}

function useInvalidateWebhooks() {
    const queryClient = useQueryClient();
    return () => queryClient.invalidateQueries({ queryKey: USER_WEBHOOKS_QUERY_KEY });
}

export function useCreateUserWebhookMutation() {
    const invalidate = useInvalidateWebhooks();
    return useMutation({
        mutationFn: async (input: CreateUserWebhookInput): Promise<CreateUserWebhookResponse> => {
            const { data } = await request.post<CreateUserWebhookResponse>('/api/user-webhooks', input);
            return data;
        },
        onSuccess: invalidate,
    });
}

export function usePatchUserWebhookMutation() {
    const invalidate = useInvalidateWebhooks();
    return useMutation({
        mutationFn: async ({ id, input }: { id: string; input: PatchUserWebhookInput }) => {
            const { data } = await request.patch<UserWebhookItem>(webhookPath(id), input);
            return data;
        },
        onSuccess: invalidate,
    });
}

export function useDeleteUserWebhookMutation() {
    const invalidate = useInvalidateWebhooks();
    return useMutation({
        mutationFn: async (id: string) => {
            await request.delete(webhookPath(id));
        },
        onSuccess: invalidate,
    });
}

export function useResumeUserWebhookMutation() {
    const invalidate = useInvalidateWebhooks();
    return useMutation({
        mutationFn: async (id: string) => {
            const { data } = await request.post<UserWebhookItem>(webhookPath(id, '/resume'));
            return data;
        },
        onSuccess: invalidate,
    });
}

export function useTestUserWebhookMutation() {
    const invalidate = useInvalidateWebhooks();
    return useMutation({
        // 返回的是这次测试**真实的投递记录**，调用方据此判断送没送到。
        // 不看返回体就报「已发出」，等于对着一个打不通的地址说通了。
        mutationFn: async (id: string): Promise<UserWebhookDelivery> => {
            const { data } = await request.post<UserWebhookDelivery>(webhookPath(id, '/test'));
            return data;
        },
        onSuccess: invalidate,
    });
}

export function useRotateUserWebhookSecretMutation() {
    return useMutation({
        mutationFn: async (id: string): Promise<{ secret: string }> => {
            const { data } = await request.post<{ secret: string }>(webhookPath(id, '/rotate-secret'));
            return data;
        },
    });
}

export function useUserWebhookDeliveryDetailQuery(id: string | null, deliveryId: string | null) {
    return useQuery({
        queryKey: ['user-webhooks', 'deliveries', id, deliveryId],
        enabled: Boolean(id && deliveryId),
        queryFn: async (): Promise<UserWebhookDeliveryDetail> => {
            const { data } = await request.get<UserWebhookDeliveryDetail>(
                webhookPath(id as string, `/deliveries/${encodeURIComponent(deliveryId as string)}`),
            );
            return data;
        },
    });
}

export function useReplayUserWebhookDeliveryMutation() {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn: async ({ id, deliveryId }: { id: string; deliveryId: string }) => {
            await request.post(webhookPath(id, `/deliveries/${encodeURIComponent(deliveryId)}/replay`));
        },
        onSuccess: (_data, variables) => {
            queryClient.invalidateQueries({ queryKey: ['user-webhooks', 'deliveries', variables.id] });
        },
    });
}
