import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { request } from '@/utils/request';
import { invalidateActivityTimeline } from './activityApi';

/**
 * 协作群（REQ-3933）。后端「输入尽量少」：只认对象类型 + 对象 ID，
 * 成员、群主、群名都由服务端按规则算。
 */

export type LarkChatObjectType = 'requirement' | 'project';

export type LarkChatSkippedUser = {
    userId: string;
    userName?: string;
    /** no_lark_id：未绑定飞书账号；rejected_by_lark：飞书未识别该账号 */
    reason: string;
};

export type LarkChatBinding = {
    /** 空字符串表示未绑定 */
    chatId: string;
    name?: string;
    /** applink，点击群名直接打开 Lark 群 */
    chatUrl?: string;
    ownerUserId?: string;
    /** auto=自动拉群，manual=绑定现有群/换绑；两种已绑定态展示不同 */
    bindSource?: 'auto' | 'manual';
    memberCount?: number;
    botIds?: string[];
    abeeJoined: boolean;
    tabCreated: boolean;
    alreadyExists?: boolean;
    skipped?: LarkChatSkippedUser[];
};

export type LarkChatSearchItem = {
    chatId: string;
    name: string;
    description?: string;
    avatar?: string;
};

/** 实时群信息：绑定表只存了绑定当时的群名快照，头像没存，已绑定态单独拉一次 */
export type LarkChatInfo = {
    chatId: string;
    name?: string;
    avatar?: string;
};

export type LarkChatMembersResult = {
    chatId: string;
    added: number;
    skipped?: LarkChatSkippedUser[];
};

export type LarkChatTarget = {
    objectType: LarkChatObjectType;
    objectId: string;
};

export function larkChatKey(objectType: LarkChatObjectType, objectId: string) {
    return ['lark-chat', objectType, objectId] as const;
}

export function larkChatSearchKey(keyword: string) {
    return ['lark-chat-search', keyword] as const;
}

export function larkChatInfoKey(chatId: string) {
    return ['lark-chat-info', chatId] as const;
}

export async function fetchLarkChat(target: LarkChatTarget) {
    const { data } = await request.get<LarkChatBinding>('/api/lark-chats', { params: target });
    return data;
}

export async function searchLarkChats(keyword: string) {
    const { data } = await request.get<{ items: LarkChatSearchItem[] }>('/api/lark-chats/search', {
        params: { keyword },
    });
    return data?.items ?? [];
}

export async function fetchLarkChatInfo(chatId: string) {
    const { data } = await request.get<LarkChatInfo>('/api/lark-chats/chat', { params: { chatId } });
    return data;
}

/**
 * 已绑定态补群头像 / 最新群名。失败静默：不重试、不提示，页面退回默认头像和库里的群名快照。
 * staleTime 拉长，详情页反复开关不会每次都打飞书。
 */
export function useLarkChatInfoQuery(chatId: string | undefined, enabled: boolean) {
    return useQuery({
        queryKey: larkChatInfoKey(chatId ?? ''),
        queryFn: () => fetchLarkChatInfo(chatId ?? ''),
        enabled: Boolean(chatId) && enabled,
        staleTime: 30 * 60_000,
        retry: false,
    });
}

export function useLarkChatQuery(objectType: LarkChatObjectType, objectId: string, enabled = true) {
    return useQuery({
        queryKey: larkChatKey(objectType, objectId),
        queryFn: () => fetchLarkChat({ objectType, objectId }),
        enabled: Boolean(objectId) && enabled,
    });
}

export function useLarkChatSearchQuery(keyword: string, enabled: boolean) {
    return useQuery({
        queryKey: larkChatSearchKey(keyword),
        queryFn: () => searchLarkChats(keyword),
        enabled,
        staleTime: 30_000,
    });
}

/** 群绑定变动时刷新当前对象的绑定和动态同步目标。 */
function useLarkChatMutation<TVars, TData>(
    target: LarkChatTarget,
    mutationFn: (vars: TVars) => Promise<TData>,
    changesBinding = true,
) {
    const queryClient = useQueryClient();
    return useMutation({
        mutationFn,
        onSuccess: () => {
            void queryClient.invalidateQueries({ queryKey: larkChatKey(target.objectType, target.objectId) });
            if (changesBinding) {
                invalidateActivityTimeline(queryClient, target.objectType, target.objectId);
            }
        },
    });
}

export function useCreateLarkChat(target: LarkChatTarget) {
    // recreate=true：已绑定时解除旧关联并另建新群（旧群不解散）
    return useLarkChatMutation(target, async (vars: { name?: string; recreate?: boolean } = {}) => {
        const { data } = await request.post<LarkChatBinding>('/api/lark-chats', { ...target, ...vars });
        return data;
    });
}

export function useBindLarkChat(target: LarkChatTarget) {
    return useLarkChatMutation(target, async (vars: { chatId: string }) => {
        const { data } = await request.post<LarkChatBinding>('/api/lark-chats/bind', { ...target, ...vars });
        return data;
    });
}

export function useRebindLarkChat(target: LarkChatTarget) {
    return useLarkChatMutation(target, async (vars: { chatId: string }) => {
        const { data } = await request.put<LarkChatBinding>('/api/lark-chats/bind', { ...target, ...vars });
        return data;
    });
}

export function useUnbindLarkChat(target: LarkChatTarget) {
    return useLarkChatMutation(target, async () => {
        const { data } = await request.delete<{ ok: boolean }>('/api/lark-chats', { params: target });
        return data;
    });
}

export function useRepairLarkChat(target: LarkChatTarget) {
    return useLarkChatMutation(target, async (vars: { step: 'abee' | 'tab' }) => {
        const { data } = await request.post<LarkChatBinding>('/api/lark-chats/repair', { ...target, ...vars });
        return data;
    }, false);
}

/**
 * 把指定成员补进群。打开群前调用一次，保证当前用户已在群里；
 * 接口幂等，已在群内的人飞书会直接忽略。
 */
export function useJoinLarkChat(target: LarkChatTarget) {
    return useMutation({
        mutationFn: async (vars: { userIds?: string[] } = {}) => {
            const { data } = await request.post<LarkChatMembersResult>('/api/lark-chats/members', {
                ...target,
                ...vars,
            });
            return data;
        },
    });
}
