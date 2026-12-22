import { useEffect, useMemo, useRef, useState } from 'react';
import { Avatar, Button, Tooltip, showNotification } from '@gate/gate-ui';
import { Dialog } from '@/ui/Dialog';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { extractApiErrorMessage } from '@/utils/apiErrorMessage';
import {
    useBindLarkChat,
    useCreateLarkChat,
    useJoinLarkChat,
    useLarkChatInfoQuery,
    useLarkChatQuery,
    useLarkChatSearchQuery,
    useRebindLarkChat,
    useRepairLarkChat,
    useUnbindLarkChat,
    type LarkChatObjectType,
    type LarkChatSearchItem,
    type LarkChatSkippedUser,
} from '@/api/larkChatApi';
import larkChatDefaultAvatarUrl from '@/assets/svg/lark-chat-default-avatar.svg';
import { COLLAB_CHAT_OVERLAY_Z_INDEX, CollabChatAction, CollabChatActions } from './CollabChatAction';
import { COLLAB_CHAT_PANEL_ATTR, CollabChatSearchList } from './CollabChatSearchList';
import { COLLAB_CHAT_COPY } from './collabChatCopy';

/** 正文 16px/1.5、主文字色（稿子 BM1 400 16px） */
const COLLAB_CHAT_DIALOG_TEXT_CLASS =
    'm-0 text-[16px] font-normal leading-[1.5] text-[var(--color-text-text-primary,#070808)]';

/** 稿子里两个按钮等宽铺满、间距 12px；gate-ui 的 Footer 只有 padding，得自己起 flex */
const COLLAB_CHAT_DIALOG_FOOTER_CLASS = 'flex w-full items-center gap-3';

/** 两个按钮等宽铺满、40px 高的胶囊 */
const COLLAB_CHAT_DIALOG_BUTTON_CLASS = '!h-10 !min-h-10 !flex-1 !rounded-[99px]';

/**
 * 协作群（REQ-3933，Figma 6180-4829 / 交互 6180-4883）。
 *
 * 未绑定：显式「创建协作群」「绑定现有群」按钮；绑定搜索保留原确认流程。
 * 已绑定：展示群名（点击打开 Lark 群，点前先把自己加进群）+ 换绑 / 解绑。
 */
export function CollabChatField({
    objectType,
    objectId,
    className,
    beforeMutate,
}: {
    objectType: LarkChatObjectType;
    objectId: string;
    className?: string;
    /** 建群 / 绑定 / 换绑前先跑一下（如等侧栏成员保存完）；返回 false 就不发请求 */
    beforeMutate?: () => Promise<boolean>;
}) {
    const target = useMemo(() => ({ objectType, objectId }), [objectType, objectId]);
    const currentUserId = useCurrentUserStore((state) => state.user?.userId);

    const bindingQuery = useLarkChatQuery(objectType, objectId);
    const binding = bindingQuery.data;
    const bound = Boolean(binding?.chatId);
    // 自动拉群（Figma 6515-139279）：群名直接替换掉「自动拉群」那一项，不再单列群名行；
    // 绑定现有群（6180-4883）：radio 文字不变，群名单独一行带换绑 / 解绑。
    // 只有后端明确说 auto 才走自动拉群那套；字段缺失（老数据 / 旧后端）按手工展示，
    // 否则会连解绑入口都没有
    const autoBound = bound && binding?.bindSource === 'auto';

    // 只在「绑定现有群」态补头像：自动拉群态的展示没有头像位，新建的群也没有自定义头像。
    // 拿不到（机器人被踢、群解散、飞书抖动）或 CDN 图加载失败，都退回下面那张兜底默认头像。
    const chatInfo = useLarkChatInfoQuery(binding?.chatId, bound && !autoBound).data;
    const displayChatName = chatInfo?.name || binding?.name || binding?.chatId;

    const [picking, setPicking] = useState(false);
    const [keyword, setKeyword] = useState('');
    const [debouncedKeyword, setDebouncedKeyword] = useState('');
    const [pendingChat, setPendingChat] = useState<LarkChatSearchItem | null>(null);
    const [unbindOpen, setUnbindOpen] = useState(false);
    const [recreateOpen, setRecreateOpen] = useState(false);
    // 入群失败名单只在写接口的响应里，GET 不返回（binding 表也没存），
    // 所以在组件里记住最近一次建群 / 绑定 / 换绑的结果；刷新页面后消失是预期的。
    const [lastSkipped, setLastSkipped] = useState<LarkChatSkippedUser[]>([]);
    const [preparing, setPreparing] = useState(false);

    // 搜索防抖，避免每敲一个字打一次飞书
    useEffect(() => {
        const timer = window.setTimeout(() => setDebouncedKeyword(keyword.trim()), 300);
        return () => window.clearTimeout(timer);
    }, [keyword]);

    const searchQuery = useLarkChatSearchQuery(debouncedKeyword, picking && debouncedKeyword !== '');

    // 点组件外面收起搜索面板；确认弹窗是 Portal 渲染的，开着时不处理，
    // 否则点弹窗按钮会先把面板关掉
    const rootRef = useRef<HTMLDivElement>(null);
    useEffect(() => {
        if (!picking || pendingChat) return;
        const handlePointerDown = (event: MouseEvent) => {
            const target = event.target;
            if (!(target instanceof Node)) return;
            if (rootRef.current?.contains(target)) return;
            // 面板是 Portal 渲染的，不在 rootRef 里；点面板内部不算点外部
            if (target instanceof Element && target.closest(`[${COLLAB_CHAT_PANEL_ATTR}]`)) return;
            setPicking(false);
            setKeyword('');
        };
        document.addEventListener('mousedown', handlePointerDown);
        return () => document.removeEventListener('mousedown', handlePointerDown);
    }, [picking, pendingChat]);

    const createChat = useCreateLarkChat(target);
    const bindChat = useBindLarkChat(target);
    const rebindChat = useRebindLarkChat(target);
    const unbindChat = useUnbindLarkChat(target);
    const repairChat = useRepairLarkChat(target);
    const joinChat = useJoinLarkChat(target);

    const busy = preparing || createChat.isPending || bindChat.isPending || rebindChat.isPending
        || unbindChat.isPending || repairChat.isPending;

    // 群成员取自后端当前成员，所以要等调用方的保存落库后再发写请求
    const runAfterPrepare = async (action: () => void) => {
        if (!beforeMutate) {
            action();
            return;
        }
        setPreparing(true);
        let ready = false;
        try {
            ready = await beforeMutate();
        } catch {
            ready = false;
        } finally {
            setPreparing(false);
        }
        if (ready) action();
    };

    const notifySuccess = (message: string) => {
        showNotification({ type: 'success', message });
    };

    const notifyError = (error: unknown) => {
        // axios 错误的后端报文在 response.data 上
        const payload = (error as { response?: { data?: unknown } })?.response?.data ?? error;
        showNotification({ type: 'error', message: extractApiErrorMessage(payload, '操作失败，请重试') });
    };

    const handleSelectMode = (mode: 'auto' | 'bind') => {
        if (busy) return;
        if (mode === 'bind') {
            // 已绑定时点这一项等于换绑入口：选完群会走 rebind
            setPicking(true);
            return;
        }
        if (bound) {
            // 已绑定还点「自动拉群」＝重新拉一个群，会断开旧关联，先确认
            setRecreateOpen(true);
            return;
        }
        setPicking(false);
        runCreate(false);
    };

    const runCreate = (recreate: boolean) => void runAfterPrepare(() => createChat.mutate({ recreate }, {
            onSuccess: (data) => {
                setLastSkipped(data.skipped ?? []);
                setRecreateOpen(false);
                setPicking(false);
                setKeyword('');
                notifySuccess(recreate ? COLLAB_CHAT_COPY.successRecreate : COLLAB_CHAT_COPY.successCreate);
            },
            onError: notifyError,
        }));

    const handlePickChat = (item: LarkChatSearchItem) => setPendingChat(item);

    const handleConfirmChat = () => {
        if (!pendingChat) return;
        const rebinding = bound;
        const chatName = pendingChat.name;
        const chatId = pendingChat.chatId;
        const mutation = rebinding ? rebindChat : bindChat;
        void runAfterPrepare(() => mutation.mutate({ chatId }, {
            onSuccess: (data) => {
                setLastSkipped(data.skipped ?? []);
                setPendingChat(null);
                setPicking(false);
                setKeyword('');
                notifySuccess(rebinding
                    ? COLLAB_CHAT_COPY.successRebind(chatName)
                    : COLLAB_CHAT_COPY.successBind(chatName));
            },
            onError: notifyError,
        }));
    };

    const handleUnbind = () => {
        unbindChat.mutate(undefined, {
            onSuccess: () => {
                setLastSkipped([]);
                setUnbindOpen(false);
                setPicking(false);
                notifySuccess(COLLAB_CHAT_COPY.successUnbind);
            },
            onError: notifyError,
        });
    };

    // 点群名打开 Lark 群：先把自己补进群（接口幂等，已在群内飞书会忽略），再跳转
    const handleOpenChat = () => {
        const url = binding?.chatUrl;
        if (!url) return;
        const openChat = () => window.open(url, '_blank', 'noopener');
        if (!currentUserId) {
            openChat();
            return;
        }
        joinChat.mutate({ userIds: [currentUserId] }, {
            onSettled: openChat,
        });
    };

    const confirmCopy = pendingChat
        ? (bound ? COLLAB_CHAT_COPY.confirmRebind : COLLAB_CHAT_COPY.confirmBind)()
        : null;

    return (
        <div ref={rootRef} className={['flex w-full min-w-0 flex-col gap-2 pb-[120px]', className].filter(Boolean).join(' ')}>
            <p className="m-0 text-[13px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)]">
                {COLLAB_CHAT_COPY.title}
            </p>

            <CollabChatActions>
                <CollabChatAction
                    icon="group"
                    disabled={busy}
                    // 群名可能很长，占满一行时第二项自然换行，与稿子一致
                    label={autoBound ? (binding?.name || binding?.chatId || COLLAB_CHAT_COPY.modeAuto) : '创建协作群'}
                    tooltip={autoBound ? COLLAB_CHAT_COPY.openChat : undefined}
                    truncate={autoBound}
                    onSelect={() => (autoBound ? handleOpenChat() : handleSelectMode('auto'))}
                />
                <CollabChatAction
                    icon={!autoBound && (picking || bound) ? 'group' : 'link'}
                    disabled={busy}
                    label={COLLAB_CHAT_COPY.modeBind}
                    onSelect={() => handleSelectMode('bind')}
                />
            </CollabChatActions>

            {bound && binding && !autoBound ? (
                <div className="flex w-full min-w-0 items-center gap-2">
                    <Tooltip label={COLLAB_CHAT_COPY.openChat} withinPortal zIndex={COLLAB_CHAT_OVERLAY_Z_INDEX}>
                        <button
                            // 稿子里群名是个 hug 内容的胶囊，hover 才出底色；不铺满整行，
                            // 所以这里不给 flex-1，长群名靠 min-w-0 + truncate 收
                            className="flex min-w-0 shrink cursor-pointer items-center gap-1 rounded-[999px] border-0 bg-transparent p-1 text-left transition-colors hover:bg-[var(--color-cmpt-button-soft,#f5f6f7)]"
                            type="button"
                            onClick={handleOpenChat}
                        >
                            {/* children 是 Avatar 的 placeholder：src 为空或图片加载失败时显示 */}
                            <Avatar rounded size={20} src={chatInfo?.avatar || null}>
                                <img alt="" aria-hidden="true" className="size-full" src={larkChatDefaultAvatarUrl} />
                            </Avatar>
                            <span className="min-w-0 truncate text-[13px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)]">
                                {displayChatName}
                            </span>
                        </button>
                    </Tooltip>
                    <button
                        className="shrink-0 cursor-pointer border-0 bg-transparent p-0 text-[13px] leading-[1.3] text-[var(--color-link-default,#0068ff)] disabled:cursor-not-allowed disabled:opacity-50"
                        disabled={busy}
                        type="button"
                        onClick={() => setPicking(true)}
                    >
                        {COLLAB_CHAT_COPY.rebind}
                    </button>
                    <button
                        className="shrink-0 cursor-pointer border-0 bg-transparent p-0 text-[13px] leading-[1.3] text-[var(--color-link-default,#0068ff)] disabled:cursor-not-allowed disabled:opacity-50"
                        disabled={busy}
                        type="button"
                        onClick={() => setUnbindOpen(true)}
                    >
                        {COLLAB_CHAT_COPY.unbind}
                    </button>
                </div>
            ) : null}

            {picking ? (
                <CollabChatSearchList
                    disabled={busy}
                    items={searchQuery.data ?? []}
                    keyword={keyword}
                    loading={searchQuery.isFetching || keyword.trim() !== debouncedKeyword}
                    selectedChatId={binding?.chatId}
                    onKeywordChange={setKeyword}
                    onSelect={handlePickChat}
                />
            ) : null}

            {bound && binding ? (
                <CollabChatIssues
                    abeeJoined={binding.abeeJoined}
                    busy={repairChat.isPending}
                    skipped={lastSkipped}
                    tabCreated={binding.tabCreated}
                    onRepair={(step) => repairChat.mutate({ step }, {
                        onSuccess: (data) => {
                            // 接口 200 不代表这一步成了，看对应标记
                            const done = step === 'abee' ? data.abeeJoined : data.tabCreated;
                            if (done) {
                                notifySuccess(COLLAB_CHAT_COPY.successRepair);
                                return;
                            }
                            showNotification({ type: 'warning', message: COLLAB_CHAT_COPY.repairStillFailed });
                        },
                        onError: notifyError,
                    })}
                />
            ) : null}

            <Dialog open={Boolean(pendingChat)} onOpenChange={(open) => { if (!open) setPendingChat(null); }}>
                {/* 需求详情是抽屉里的页面，弹窗不抬到抽屉之上会被盖住 */}
                <Dialog.Content
                    title={confirmCopy?.title ?? ''}
                    // xs = 384px，正好是稿子 6192-175684 的宽度；sm 是 480px
                    type="xs"
                    withCloseButton
                    zIndex={COLLAB_CHAT_OVERLAY_Z_INDEX}
                >
                    <p className={COLLAB_CHAT_DIALOG_TEXT_CLASS} style={{ overflowWrap: 'anywhere' }}>
                        {confirmCopy?.confirmationPrefix}「<strong>{pendingChat?.name}</strong>」?
                    </p>
                    <p className={COLLAB_CHAT_DIALOG_TEXT_CLASS}>
                        {confirmCopy?.description}
                    </p>
                    <Dialog.Footer className={COLLAB_CHAT_DIALOG_FOOTER_CLASS}>
                        <Button className={COLLAB_CHAT_DIALOG_BUTTON_CLASS} disabled={busy} type="secondary" onClick={() => setPendingChat(null)}>
                            {COLLAB_CHAT_COPY.cancel}
                        </Button>
                        <Button
                            className={COLLAB_CHAT_DIALOG_BUTTON_CLASS}
                            loading={preparing || bindChat.isPending || rebindChat.isPending}
                            type="primary"
                            onClick={handleConfirmChat}
                        >
                            {confirmCopy?.confirmText}
                        </Button>
                    </Dialog.Footer>
                </Dialog.Content>
            </Dialog>

            <Dialog open={recreateOpen} onOpenChange={setRecreateOpen}>
                <Dialog.Content
                    title={COLLAB_CHAT_COPY.confirmRecreate(displayChatName ?? '').title}
                    type="xs"
                    withCloseButton
                    zIndex={COLLAB_CHAT_OVERLAY_Z_INDEX}
                >
                    <p className={COLLAB_CHAT_DIALOG_TEXT_CLASS}>
                        {COLLAB_CHAT_COPY.confirmRecreate(displayChatName ?? '').description}
                    </p>
                    <Dialog.Footer className={COLLAB_CHAT_DIALOG_FOOTER_CLASS}>
                        <Button className={COLLAB_CHAT_DIALOG_BUTTON_CLASS} disabled={busy} type="secondary" onClick={() => setRecreateOpen(false)}>
                            {COLLAB_CHAT_COPY.cancel}
                        </Button>
                        <Button
                            className={COLLAB_CHAT_DIALOG_BUTTON_CLASS}
                            loading={preparing || createChat.isPending}
                            type="primary"
                            onClick={() => runCreate(true)}
                        >
                            {COLLAB_CHAT_COPY.confirmRecreate(displayChatName ?? '').confirmText}
                        </Button>
                    </Dialog.Footer>
                </Dialog.Content>
            </Dialog>

            <Dialog open={unbindOpen} onOpenChange={setUnbindOpen}>
                <Dialog.Content
                    title={COLLAB_CHAT_COPY.confirmUnbind(displayChatName ?? '').title}
                    type="xs"
                    withCloseButton
                    zIndex={COLLAB_CHAT_OVERLAY_Z_INDEX}
                >
                    <p className={COLLAB_CHAT_DIALOG_TEXT_CLASS}>
                        {COLLAB_CHAT_COPY.confirmUnbind(displayChatName ?? '').description}
                    </p>
                    <Dialog.Footer className={COLLAB_CHAT_DIALOG_FOOTER_CLASS}>
                        <Button className={COLLAB_CHAT_DIALOG_BUTTON_CLASS} disabled={busy} type="secondary" onClick={() => setUnbindOpen(false)}>
                            {COLLAB_CHAT_COPY.cancel}
                        </Button>
                        <Button
                            className={COLLAB_CHAT_DIALOG_BUTTON_CLASS}
                            loading={unbindChat.isPending}
                            type="primary"
                            onClick={handleUnbind}
                        >
                            {COLLAB_CHAT_COPY.confirmUnbind(displayChatName ?? '').confirmText}
                        </Button>
                    </Dialog.Footer>
                </Dialog.Content>
            </Dialog>
        </div>
    );
}

/** 部分失败提示（PRD 2.9）：绑定仍成立，只重试失败的那一步 */
function CollabChatIssues({
    abeeJoined,
    busy,
    skipped,
    tabCreated,
    onRepair,
}: {
    abeeJoined: boolean;
    busy: boolean;
    skipped?: LarkChatSkippedUser[];
    tabCreated: boolean;
    onRepair: (step: 'abee' | 'tab') => void;
}) {
    const skippedList = skipped ?? [];
    if (abeeJoined && tabCreated && skippedList.length === 0) return null;

    return (
        <div className="flex flex-col gap-1">
            {!abeeJoined ? (
                <IssueRow busy={busy} text={COLLAB_CHAT_COPY.abeeMissing} onRetry={() => onRepair('abee')} />
            ) : null}
            {!tabCreated ? (
                <IssueRow busy={busy} text={COLLAB_CHAT_COPY.tabMissing} onRetry={() => onRepair('tab')} />
            ) : null}
            {skippedList.length > 0 ? (
                <Tooltip
                    label={skippedList
                        .map((item) => `${item.userName || item.userId}：${COLLAB_CHAT_COPY.skippedReason(item.reason)}`)
                        .join('\n')}
                    multiline
                    withinPortal
                    zIndex={COLLAB_CHAT_OVERLAY_Z_INDEX}
                >
                    <span className="text-[12px] leading-[1.3] text-[var(--color-text-text-tertiary,#a0a3a7)]">
                        {COLLAB_CHAT_COPY.skippedTip(skippedList.length)}
                    </span>
                </Tooltip>
            ) : null}
        </div>
    );
}

function IssueRow({ busy, text, onRetry }: { busy: boolean; text: string; onRetry: () => void }) {
    return (
        <div className="flex items-center gap-2">
            <span className="text-[12px] leading-[1.3] text-[var(--color-text-text-tertiary,#a0a3a7)]">{text}</span>
            <button
                className="cursor-pointer border-0 bg-transparent p-0 text-[12px] leading-[1.3] text-[var(--color-link-default,#0068ff)] disabled:cursor-not-allowed disabled:opacity-50"
                disabled={busy}
                type="button"
                onClick={onRetry}
            >
                {COLLAB_CHAT_COPY.retry}
            </button>
        </div>
    );
}
