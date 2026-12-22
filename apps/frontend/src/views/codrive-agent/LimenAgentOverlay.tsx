import { beginAbeeTurn, latestAbeeReplyIndex, observeAbeeReply, observeAbeeThread } from './abeeUsage';
import { useCurrentPageSnapshot } from './context/pageSnapshot';
import { isUnavailableThread } from './limenErrorPresentation';
import {
    useCallback,
    useEffect,
    useLayoutEffect,
    useMemo,
    useRef,
    useState,
    type ChangeEvent,
    type PointerEvent as ReactPointerEvent,
} from 'react';
import { useLocation, useNavigate, useParams } from 'react-router-dom';
import {
    DeleteOutlined,
    HistoryOutlined,
    PaperClipOutlined,
    RedoOutlined,
} from '@ant-design/icons';
import { Button, Modal } from '@gate/gate-ui';
import { PopupMenu } from '@/ui/PopupMenu';
import { agentChromeZIndex, APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { staticMessage } from '@/utils/antdStatic';
import { AGENT_BRAND_TITLE } from './constants/agentCopy';
import type { LocalAgentChip } from './constants/agentCopy';
import { AGENT_CHIP_DISPLAY_COUNT, agentChipHiddenKeys, pickAgentChips } from './agentChipRecommendation';
import { MAX_AUTO_RETRY_ON_DEAD_RUN } from '@/hooks/useLimenThreadStream';
import { LIMEN_UPLOAD_ACCEPT, useLimenFileUpload } from '@/hooks/useLimenFileUpload';
import { useSharedLimenThreadStream } from './LimenThreadStreamContext';

import { useAgentOverlayStore } from './store/agentOverlayStore';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { readSelectedProjectSpaceId } from '@/store/selectedProjectSpaceId';
import { useBugDetailQuery } from '@/api/bugApi';
import { useRequirementQuery } from '@/api/requirementApi';
import { useSpacesQuery } from '@/api/spaceApi';
import { AgentMessageText } from './AgentMessageText';
import { AgentThinkingBlock } from './AgentThinkingBlock';
import { MessageCopyButton } from './MessageCopyButton';
import { AgentErrorBlock } from './AgentErrorBlock';
import { AgentEmptyConversation } from './AgentEmptyConversation';
import { AgentComposerWithUserLookup } from './AgentComposerWithUserLookup';
import { AgentContextBar } from './AgentContextBar';
import { AgentChips } from './AgentChips';
import { AGENT_CHIP_BAR_CLASS, LIMEN_AGENT_MESSAGE_LIST_CLASS } from './agentChatChrome';
import { useAbeeIconSrc } from './useAbeeIconSrc';
import { useLimenEntityResolution } from './useLimenEntityResolution';
import { buildLimenTimeline, resolveLimenTimelineSpacingClass } from './limenMessageAdapter';
import type { LimenTimelineItem } from './limenMessageAdapter';
import { useAgentMessageAutoScroll } from './useAgentMessageAutoScroll';
import {
    getLimenErrorDetail,
    getLimenErrorMessage,
    hasUnfinishedSubagentDispatch,
    SUBAGENT_DISPATCH_HINT,
    SUBAGENT_PENDING_HINT,
    shouldShowSubagentPendingHint,
    getLimenGuidanceMessage,
    shouldShowLimenAutoRetryHint,
    shouldShowLimenErrorBlock,
} from './limenErrorPresentation';
import { buildLimenAgentSubmitText } from '@/utils/limenSubmitText';
import { collectPageContext } from './context/collectPageContext';
import {
    formatClarificationAnswersToQA,
    formatWriteConfirmationApproval,
    getPendingClarificationCard,
    getPendingWriteConfirmation,
    USER_DISMISS_CARD_MESSAGE,
} from '@/utils/limenInterrupt';
import type { ClarificationAnswer, ClarificationCardPayload, WriteConfirmationCardPayload } from '@/utils/limenInterrupt';
import { ClarificationCard } from './ClarificationCard';
import { WriteConfirmCard } from './WriteConfirmCard';
import { LimenThreadListPanel } from './LimenThreadListPanel';
import { LimenFileChip } from './LimenFileChip';
import { LIMEN_IMAGE_ATTACHMENT_EXTENSIONS, LimenAttachmentImage } from './LimenAttachmentImage';
import { EntityListBlock } from './EntityListBlock';
import { resolveAgentRoute } from './navigation/resolveAgentRoute';
import { resolveRequirementNavigationTarget } from './navigation/preserveRequirementDrawer';
import type { AgentEntityListItem, AgentUserMention } from '@/api/codriveAgentTypes';
import {
    FLOATING_AGENT_DEFAULT_OVERLAY_SIZE,
    FLOATING_AGENT_DEFAULT_SIZE,
    clampFloatingAgentPosition,
    getDefaultFloatingAgentPosition,
    measureFloatingAgentLayoutSize,
    resolveFloatingAgentOverlayPosition,
    type FloatingAgentPosition,
    type FloatingAgentSize,
} from './floatingAgentPosition';
import { clampAgentFloatingOverlaySize } from './agentFloatingOverlaySize';
import {
    createAgentFloatingOverlayResizeController,
    resizeAgentFloatingOverlayRect,
    type AgentFloatingOverlayRect,
    type AgentFloatingOverlayResizeController,
    type AgentFloatingOverlayResizeDirection,
} from './agentFloatingOverlayResize';
import {
    createAgentOverlayDragController,
    type AgentOverlayDragController,
    type AgentOverlayDragPhase,
} from './agentOverlayDrag';
import { useAgentFloatingButtonStore } from './store/agentFloatingButtonStore';
import { useAgentFloatingOverlaySizeStore } from './store/agentFloatingOverlaySizeStore';
import {
    AGENT_HALF_WIDTH_MAX_RATIO,
    AGENT_HALF_WIDTH_MIN_RATIO,
    createAgentHalfPanelResizeController,
    type AgentHalfPanelResizeController,
} from './agentHalfPanelResize';
import { useScopedLimenStore } from './store/limenSessionStore';
import { trackAgentEvent } from './telemetry/agentTelemetry';

/**
 * 「历史会话」入口开关（2026-08-14 拍板）：测试阶段保持 true 方便测试；
 * **上线前改为 false**（产品需求明确后再正式放开），清空/重置两项不受此开关影响。
 * 2026-08-27 T121 拍板：对齐线上形态，正式关闭。
 */
const HISTORY_MENU_ENABLED = false;

/**
 * 「新建会话（+）」入口开关（2026-08-27 T121 拍板）：与历史会话同理，对齐线上头部形态
 * 先隐藏；产品需求明确后再放开。清空当前对话（… 菜单里）不受影响，仍可开新上下文。
 */
const NEW_CHAT_BUTTON_ENABLED = false;

/** 与旧 AgentOverlay 相同的 8 向缩放手柄布局（T9-A3 移植）。 */
const FLOATING_RESIZE_HANDLES = [
    ['n', 'left-3 right-3 top-0 h-1.5 cursor-ns-resize'],
    ['ne', 'right-0 top-0 h-3 w-3 cursor-nesw-resize'],
    ['e', 'bottom-3 right-0 top-3 w-1.5 cursor-ew-resize'],
    ['se', 'bottom-0 right-0 h-3 w-3 cursor-nwse-resize'],
    ['s', 'bottom-0 left-3 right-3 h-1.5 cursor-ns-resize'],
    ['sw', 'bottom-0 left-0 h-3 w-3 cursor-nesw-resize'],
    ['w', 'bottom-3 left-0 top-3 w-1.5 cursor-ew-resize'],
    ['nw', 'left-0 top-0 h-3 w-3 cursor-nwse-resize'],
] as const;

const FLOATING_RESIZE_CURSOR: Record<AgentFloatingOverlayResizeDirection, string> = {
    n: 'ns-resize',
    ne: 'nesw-resize',
    e: 'ew-resize',
    se: 'nwse-resize',
    s: 'ns-resize',
    sw: 'nesw-resize',
    w: 'ew-resize',
    nw: 'nwse-resize',
};

/**
 * T50.5（修 BUG-1783 的体验兜底）：limen 侧 run 意外崩溃后被标记中断，前端按 threadId
 * 重连会打到一个已经不存在的 run，SDK 对这类请求统一抛 HTTPError（`status` 字段是真实
 * HTTP 状态码）。isDeadRunNotFound 的判定逻辑已移到 useLimenThreadStream.ts（T55.7
 * 起该 hook 自己也要用它来判断"要不要限次自动重试"，两处共用同一份定义、不再各写一份）。
 * T55.7：dead-run 404 已经改成限次自动重试（见 hook 内 shouldAutoRetryDeadRun），
 * 这里的文案只在自动重试也用尽上限、或压根不是 dead-run 的其它错误时才会展示给用户。
 * T117：getErrorMessage/getErrorDetail 已挪到 limenErrorPresentation.ts（改名
 * getLimenErrorMessage/getLimenErrorDetail），跟同文件里的 shouldShowLimenErrorBlock
 * 是同一类"SDK 错误 → 展示决策"的纯函数，挪过去才能被真正单元测试覆盖。
 */

/** T55.7（T54 压测：2 次"完全静默死亡"，无 error 无重试按钮，界面彻底不动）：停滞看门狗
 * 判定为疑似卡死时展示的文案，和上面 dead-run 的文案区分开——这种情况 SDK 没有抛出任何
 * 错误，是前端主动判定"太久没有进展"，措辞上不应该说成"已自动重试"（没有对应的 404 可重试）。 */
const STALLED_MESSAGE = '长时间没有响应，对话可能已经中断，请点击重试';

type AgentHeaderActionIconName = 'more' | 'add' | 'enlarge' | 'reduce' | 'close';

const AGENT_HEADER_ACTION_ICON_PATHS: Record<AgentHeaderActionIconName, string[]> = {
    more: [
        'M1.25 8.75H3.75V11.25H1.25V8.75Z',
        'M8.75 8.75H11.25V11.25H8.75V8.75Z',
        'M16.25 8.75H18.75V11.25H16.25V8.75Z',
    ],
    add: ['M10.7503 9.24967H17.5V10.7503H10.7503V17.5H9.24967V10.7503H2.5V9.24967H9.24967V2.5H10.7503V9.24967Z'],
    enlarge: [
        'M9.39453 11.6853L5.14404 15.935H7.5V17.4348H3.41634C2.9564 17.4345 2.58301 17.0615 2.58301 16.6015V12.5186H4.08366V14.8738L8.33333 10.6249L9.39453 11.6853Z',
        'M16.5837 2.58374C17.0437 2.58392 17.417 2.95694 17.417 3.41707V7.49992H15.9163V5.14396L11.6667 9.39364L10.6055 8.33325L14.856 4.08358H12.5V2.58374H16.5837Z',
    ],
    reduce: [
        'M2.58301 16.3742L6.8335 12.1245H4.47754V10.6247H8.5612C9.02114 10.625 9.39453 10.998 9.39453 11.458V15.5409H7.89388V13.1857L3.64421 17.4346L2.58301 16.3742Z',
        'M17.4215 3.6307L13.171 7.88037H15.527V9.38021H11.4433C10.9834 9.37987 10.61 9.0069 10.61 8.54688V4.46403H12.1106V6.81917L16.3603 2.57031L17.4215 3.6307Z',
    ],
    close: ['M10.0058 8.94287L15.6593 3.28939L16.7205 4.35059L11.067 10.0041L16.7205 15.6576L15.6593 16.7188L10.0058 11.0653L4.3466 16.7244L3.2854 15.6641L8.94458 10.0041L3.2854 4.34489L4.3466 3.28369L10.0058 8.94287Z'],
};

/** 设计稿头部图标直接内联，避免部署环境拦截 data URI/CSS mask。 */
function AgentHeaderActionIcon({ name }: { name: AgentHeaderActionIconName }) {
    return (
        <svg
            aria-hidden
            className="block h-5 w-5 flex-none"
            viewBox="0 0 20 20"
            fill="none"
            xmlns="http://www.w3.org/2000/svg"
        >
            {AGENT_HEADER_ACTION_ICON_PATHS[name].map((path) => (
                <path key={path} d={path} fill="currentColor" />
            ))}
        </svg>
    );
}

interface LimenMessageListProps {
    timeline: LimenTimelineItem[];
    isLoading: boolean;
    threadId: string | null;
    displayName?: string | null;
    stalled: boolean;
    error: unknown;
    autoRetryAttempt: number;
    /** T117：用户刚点过"停止"——展示一条轻量、非错误语气的提示，跟下面的错误块互斥。 */
    justStopped: boolean;
    /** T125：limen custom 通道的引导/错误事件（429 限流、额度用尽等，run 正常结束、SDK error 不置位）。 */
    guidance: import('@/hooks/useLimenThreadStream').LimenGuidanceEvent | null;
    /** T125：看门狗连续多次判定 run"活着但毫无产出"（约 3 分钟）——亮"仍在执行"提示。 */
    prolonged: boolean;
    /** F25/P-1：本轮派发过 subagent 且还没拿到结果——出错时要额外告诉用户"数据可能已经建好了"。 */
    subagentDispatchPending: boolean;
    pendingWriteConfirmation: WriteConfirmationCardPayload | null;
    pendingCard: ClarificationCardPayload | null;
    openEntity: (item: AgentEntityListItem) => void;
    handleConfirmWrite: () => void;
    handleDismissCard: () => void;
    handleSubmitCard: (answers: ClarificationAnswer[]) => void;
    retry: () => void | Promise<void>;
}

/**
 * T112（BUG-1853）：消息列表单独抽成子组件，只在悬浮窗真正渲染时才 mount。
 *
 * 根因：useAgentMessageAutoScroll 内部靠 ResizeObserver 追底，这个 observer 在
 * useLayoutEffect 里 attach，但依赖数组只有 [scrollToBottom]（稳定引用），只在
 * "调用这个 hook 的组件"首次挂载时跑一次。LimenAgentOverlay 本体在 `!open || !active`
 * 时也不卸载（父级 CodriveAgentFloatingChrome 常驻渲染两个 placement 实例），只是
 * 提前 return null（见下方 712 行）——但 hook 调用在这个 return 之前，于是首次挂载时
 * DOM 还是空的，observer 从未真正 attach 到列表节点上；之后窗口打开、DOM 挂上了，
 * effect 也不会因为稳定依赖而重新触发。表现为：打开悬浮窗停在顶部，流式输出只在
 * "run 开始"那一瞬间追一次底，之后彻底不跟。
 *
 * 把 useAgentMessageAutoScroll 挪到这个子组件里之后，子组件只会在 open && active
 * 时才第一次进入渲染树（挂载），此时 DOM 节点已经就位，observer 在同一次 commit 后
 * 的 layout effect 里正常 attach。仅做平移，不改动内部渲染逻辑/样式。
 */
function LimenMessageList({
    timeline,
    isLoading,
    threadId,
    displayName,
    stalled,
    error,
    autoRetryAttempt,
    justStopped,
    guidance,
    prolonged,
    subagentDispatchPending,
    pendingWriteConfirmation,
    pendingCard,
    openEntity,
    handleConfirmWrite,
    handleDismissCard,
    handleSubmitCard,
    retry,
}: LimenMessageListProps) {
    const replyIndex = latestAbeeReplyIndex(timeline);
    useEffect(() => {
        observeAbeeThread(threadId);
        if (replyIndex === undefined) return;
        const visible = () => observeAbeeReply(threadId, replyIndex);
        visible();
        if (document.visibilityState !== 'hidden') return;
        document.addEventListener('visibilitychange', visible);
        return () => document.removeEventListener('visibilitychange', visible);
    }, [replyIndex, threadId]);
    const hasRunningThinking = timeline.some(
        (item) => item.type === 'thinking' && item.thinking.status === 'running',
    );
    const {
        viewportRef: listRef,
        contentRef: listContentRef,
        onScroll: onListScroll,
    } = useAgentMessageAutoScroll(isLoading, threadId, timeline.length > 0);

    return (
        <div ref={listRef} onScroll={onListScroll} className={LIMEN_AGENT_MESSAGE_LIST_CLASS}>
            <div ref={listContentRef} className="flex min-h-full flex-col">
                {timeline.length === 0 && !isLoading && (
                    <AgentEmptyConversation displayName={displayName} variant="v5" />
                )}
                {timeline.map((item, index) => {
                    const spacingClass = resolveLimenTimelineSpacingClass(timeline[index - 1] ?? null, item);
                    if (item.type === 'user') {
                        return (
                            <div key={item.key} className={['flex w-full justify-end', spacingClass].join(' ')}>
                                {/* T62.4：复制按钮与旧 orchestrator 链路对齐——user 气泡也可复制，
                                    hover-only，pl-7 给左侧按钮留位置。 */}
                                <div className="group/message relative flex max-w-[92%] items-start gap-1.5 pl-7">
                                    <MessageCopyButton text={item.text} className="left-0 top-1/2 -translate-y-1/2" />
                                    <div className="w-fit max-w-full rounded-bl-[10px] rounded-br-[10px] rounded-tl-[10px] rounded-tr-none bg-[var(--agent-user-message-bg)] px-4 py-3">
                                        {item.attachments && item.attachments.length > 0 && (
                                            <div className="mb-1 flex flex-wrap justify-end gap-1">
                                                {item.attachments.map((f) => {
                                                    // T13：图片附件渲染缩略图（经代理拉内容），其余保持文件名 chip。
                                                    const ext = '.' + (f.filename.split('.').pop()?.toLowerCase() ?? '');
                                                    if (LIMEN_IMAGE_ATTACHMENT_EXTENSIONS.has(ext)) {
                                                        return (
                                                            <LimenAttachmentImage
                                                                key={f.file_id}
                                                                threadId={threadId}
                                                                path={f.virtual_path || f.path}
                                                                fileId={f.file_id}
                                                                filename={f.filename}
                                                            />
                                                        );
                                                    }
                                                    return (
                                                        <span
                                                            key={f.file_id}
                                                            className="inline-flex items-center gap-1 rounded-md bg-[color-mix(in_srgb,var(--app-accent)_16%,var(--app-surface))] px-1.5 py-0.5 text-[11px] text-[var(--app-text-muted)]"
                                                        >
                                                            <PaperClipOutlined className="text-[10px]" />
                                                            {f.filename}
                                                        </span>
                                                    );
                                                })}
                                            </div>
                                        )}
                                        {item.text && (
                                            <div className="whitespace-pre-wrap break-words text-[14px] leading-[1.3] text-[var(--agent-user-message-text)]">
                                                {item.text}
                                            </div>
                                        )}
                                    </div>
                                </div>
                            </div>
                        );
                    }
                    if (item.type === 'thinking') {
                        return (
                            <div key={item.key} className={spacingClass}>
                                <AgentThinkingBlock thinking={item.thinking} variant="limenV5" />
                            </div>
                        );
                    }
                    return (
                        <div key={item.key} className={['flex w-full flex-col gap-2.5', spacingClass].join(' ')}>
                            <div className="flex w-full justify-start">
                                {/* T62.4：group/message + relative 配合 MessageCopyButton 的 hover-only
                                    显现；流式中不渲染复制按钮，避免复制到一半的内容。 */}
                                <div className="group/message relative w-full max-w-full text-[var(--agent-message-primary-text)]">
                                    <div className="flex min-w-0 items-start">
                                        <div className="min-w-0 flex-1">
                                            <AgentMessageText text={item.text} streaming={item.streaming} variant="limenPlain" />
                                        </div>
                                        <div className="relative w-5 flex-none self-stretch">
                                            {!item.streaming && (
                                                <MessageCopyButton text={item.text} className="right-0 top-0" />
                                            )}
                                        </div>
                                    </div>
                                    {!item.streaming && item.entityList?.length ? (
                                        <EntityListBlock items={item.entityList} onOpen={openEntity} />
                                    ) : null}
                                </div>
                            </div>
                            {/* T10：view_media 工具失败时统一给友好提示，不完全依赖模型自由措辞
                                （真实原因是 limen 侧 vision_model 兜底链路故障，见任务清单 T10）。 */}
                            {!item.streaming && item.mediaAnalysisFailed && (
                                <AgentErrorBlock text="图片理解工具暂时故障了，建议你上报这个问题，我们会尽快修复。你也可以先直接告诉我图片里的内容，我来帮你继续处理。" />
                            )}
                        </div>
                    );
                })}
                {isLoading && !stalled && !hasRunningThinking && timeline[timeline.length - 1]?.type !== 'thinking' && (
                    <div className={timeline.length > 0 ? 'mt-6' : ''}>
                        <AgentThinkingBlock pending variant="limenV5" />
                    </div>
                )}
                {/* T55.7：限次自动重试进行中的透明提示——避免用户看到"消息发出去后又发了一次"
                    却不知道为什么（对话被意外中断后自动重发属于同一轮，不是新提问）。
                    T64：原来只挂 isLoading，但自动重试的间隙里 isLoading 会短暂回落，而这
                    期间错误块又被 shouldShowLimenErrorBlock 有意抑制住，两个都不显示就成了
                    "界面毫无反馈"的空窗。补上"错误已被抑制"这个分支把空窗填上；重试成功后
                    error 清空、isLoading 也结束，提示随之消失，不会赖着不走。 */}
                {/* F25：派发未收口且这一轮已停下来——给一句中性提示，别让用户对着
                    永远转圈的界面猜。只显示、不给重试按钮：重复提交的风险大于收益。 */}
                {shouldShowSubagentPendingHint({ error, stalled, isLoading, subagentDispatchPending }) && (
                    <div className="mt-2.5 px-2 text-[12px] text-[var(--app-text-secondary)]">
                        {SUBAGENT_PENDING_HINT}
                    </div>
                )}
                {shouldShowLimenAutoRetryHint({ error, stalled, isLoading, autoRetryAttempt }) && (
                    <div className="mt-2.5 px-2 text-[12px] text-[var(--app-text-secondary)]">
                        对话刚才被意外中断，正在自动重试（{autoRetryAttempt}/{MAX_AUTO_RETRY_ON_DEAD_RUN}）…
                    </div>
                )}
                {/* T72.1：与正式回复气泡（949/962 行同款 px-2 外层）对齐左右边缘——
                    两张卡片此前直接挂在列表根节点上，缺这层包装，左边距比回复气泡少 8px。 */}
                {pendingWriteConfirmation && (
                    <div className="mt-2.5 px-2">
                        <WriteConfirmCard
                            payload={pendingWriteConfirmation}
                            disabled={isLoading}
                            onConfirm={handleConfirmWrite}
                            onDismiss={handleDismissCard}
                        />
                    </div>
                )}
                {pendingCard && (
                    <div className="mt-2.5 px-2">
                        <ClarificationCard
                            payload={pendingCard}
                            disabled={isLoading}
                            onSubmit={handleSubmitCard}
                            onDismiss={handleDismissCard}
                        />
                    </div>
                )}
                {/* T125：run 活着但长时间毫无产出（限流重试/长工具都可能）——不打断，
                    亮一条知情提示并指向已有的停止按钮，终结"永远正在生成"的静默循环。 */}
                {prolonged && isLoading && !shouldShowLimenErrorBlock({ error, stalled, autoRetryAttempt }) && (
                    <div className="mt-2.5 px-2 text-[12px] text-[var(--app-text-secondary)]">
                        Abee 仍在执行中，已等待较久——可继续等待，或点击输入框旁的停止按钮结束本次回答
                    </div>
                )}
                {/* T125：limen 把 429/额度类异常吞成 custom 事件、run 正常结束（SDK error
                    不置位）——这是这类失败唯一的信号，按错误块样式展示；error 类给重试。 */}
                {guidance && !shouldShowLimenErrorBlock({ error, stalled, autoRetryAttempt }) && (
                    <div className="mt-2.5 px-2">
                        <AgentErrorBlock text={getLimenGuidanceMessage(guidance)} />
                        {guidance.type === 'error' && (
                            <button
                                type="button"
                                onClick={retry}
                                className="mt-1.5 rounded-md border border-solid border-[var(--app-border)] px-2.5 py-1 text-[12px] text-[var(--app-text)] hover:bg-[var(--app-surface-alt)]"
                            >
                                重试
                            </button>
                        )}
                    </div>
                )}
                {/* T117：用户主动点"停止"——不算错误，轻提示即可，跟下面的错误块互斥
                    （justStopped 只在真正点了停止之后为真，下一轮 submit/retry 会自动
                    清掉；一旦看门狗判定 stalled 或 SDK 真报了 error，走下面的错误块，
                    两者不会同时命中）。 */}
                {justStopped && !shouldShowLimenErrorBlock({ error, stalled, autoRetryAttempt }) && (
                    <div className="mt-2.5 px-2 text-[12px] text-[var(--app-text-secondary)]">
                        已停止本次回答
                    </div>
                )}
                {shouldShowLimenErrorBlock({ error, stalled, autoRetryAttempt }) && (
                    <div className="mt-2.5 px-2">
                        <AgentErrorBlock
                            text={[
                                error ? getLimenErrorMessage(error) : STALLED_MESSAGE,
                                // 只有真派发过 subagent 才补这句，否则是误导（见 SUBAGENT_DISPATCH_HINT 注释）
                                subagentDispatchPending ? SUBAGENT_DISPATCH_HINT : '',
                            ].filter(Boolean).join('\n\n')}
                            detail={error ? getLimenErrorDetail(error) : undefined}
                        />
                        <button
                            type="button"
                            onClick={retry}
                            className="mt-1.5 rounded-md border border-solid border-[var(--app-border)] px-2.5 py-1 text-[12px] text-[var(--app-text)] hover:bg-[var(--app-surface-alt)]"
                        >
                            {isUnavailableThread(error) ? '新建会话' : '重试'}
                        </button>
                    </div>
                )}
            </div>
        </div>
    );
}

/**
 * T3：limen 灰度链路的真实渲染面板（替代 T2 的 LimenDebugPanel 糙脚手架）。
 * 外壳/气泡样式对齐 AgentOverlay（悬浮球+开关本身仍由 useAgentOverlayStore
 * 统一管理，FloatingAgentButton 不用改），内容渲染全部走 LangGraph 语义。
 * T9-A2/A3/A4：拖动/缩放/重置能力从旧 AgentOverlay 等价移植（复用同一批
 * drag/resize 控制器与 size/position store，行为对齐 QC 回归口径）。
 */
export function LimenAgentOverlay({ placement = 'floating' }: { placement?: 'floating' | 'docked' } = {}) {
    const iconSrc = useAbeeIconSrc();
    const isFloating = placement === 'floating';
    const open = useAgentOverlayStore((s) => s.open);
    const mode = useAgentOverlayStore((s) => s.mode);
    const detailOpen = useAgentOverlayStore((s) => s.detailOpen);
    const halfWidthRatio = useAgentOverlayStore((s) => s.halfWidthRatio);
    const setHalfWidthRatio = useAgentOverlayStore((s) => s.setHalfWidthRatio);
    const expandToHalf = useAgentOverlayStore((s) => s.expandToHalf);
    const collapseToDrawer = useAgentOverlayStore((s) => s.collapseToDrawer);
    const collapseOnRouteChange = useAgentOverlayStore((s) => s.collapseOnRouteChange);
    const closeOverlay = useAgentOverlayStore((s) => s.closeOverlay);
    const setUiState = useAgentOverlayStore((s) => s.setUiState);
    // T9-A7：threadId 跨浮窗/半屏实例共享（形态切换不丢会话，历史由 SDK 按 threadId 恢复）。
    // "自动接上最近一次会话"的逻辑（应用重启后 threadId 从 null 开始，不再是空
    // 白新对话）统一收在 LimenThreadStreamProvider 里，这里只读共享状态。
    const threadId = useScopedLimenStore((s) => s.threadId);
    const setThreadId = useScopedLimenStore((s) => s.setThreadId);
    const isHalf = mode === 'half';
    // 浮窗实例只在 drawer 态活跃；半屏实例只在 half 态活跃（同一时刻只渲染一个）。
    const active = isFloating ? !isHalf : isHalf;
    // T48：草稿曾是每实例本地 useState，浮窗↔半屏切换即换实例，草稿必丢（BUG-1769）。
    // 挪进 useAgentOverlayStore 跨实例共享——旧版 AgentOverlay.tsx 一直是这么做的，
    // limen 这边当初重新实现时漏接了这份共享状态，补回去即可，store 侧字段早就有。
    const draft = useScopedLimenStore((s) => s.draft);
    const draftMentions = useScopedLimenStore((s) => s.draftMentions);
    const setDraft = useScopedLimenStore((s) => s.setDraft);
    const setDraftState = useScopedLimenStore((s) => s.setDraftState);
    // T9-A6：本次打开周期内解除页面上下文关联（路由变化自动恢复，与旧版语义一致）。
    const [contextDetached, setContextDetached] = useState(false);
    // T9 第四批：历史会话面板（覆盖在消息区上方，选中即切 threadId）。
    const [historyOpen, setHistoryOpen] = useState(false);
    const [clearConfirmOpen, setClearConfirmOpen] = useState(false);

    // ---- T9-A2/A3：悬浮壳拖动/缩放状态（与旧 AgentOverlay 同构） ----
    const overlayRef = useRef<HTMLElement>(null);
    const overlayDragControllerRef = useRef<AgentOverlayDragController | null>(null);
    const floatingResizeControllerRef = useRef<AgentFloatingOverlayResizeController | null>(null);
    const renderedFloatingPositionRef = useRef<FloatingAgentPosition>({ x: 0, y: 0 });
    const renderedFloatingSizeRef = useRef<FloatingAgentSize>(FLOATING_AGENT_DEFAULT_OVERLAY_SIZE);
    const [floatingMetrics, setFloatingMetrics] = useState<{
        viewport: FloatingAgentSize;
        overlay: FloatingAgentSize;
    }>(() => ({
        viewport: {
            width: typeof window === 'undefined' ? 0 : window.innerWidth,
            height: typeof window === 'undefined' ? 0 : window.innerHeight,
        },
        overlay: FLOATING_AGENT_DEFAULT_OVERLAY_SIZE,
    }));
    const floatingMetricsRef = useRef(floatingMetrics);
    const [floatingMeasured, setFloatingMeasured] = useState(false);
    const [floatingEnterAnimationDone, setFloatingEnterAnimationDone] = useState(false);
    const [temporaryFloatingPosition, setTemporaryFloatingPosition] = useState<FloatingAgentPosition | null>(null);
    const [temporaryFloatingResizeRect, setTemporaryFloatingResizeRect] = useState<AgentFloatingOverlayRect | null>(null);
    const [floatingResizeDirection, setFloatingResizeDirection] = useState<AgentFloatingOverlayResizeDirection | null>(null);
    const [overlayDragPhase, setOverlayDragPhase] = useState<AgentOverlayDragPhase>('idle');

    const ballPosition = useAgentFloatingButtonStore((s) => s.position);
    const floatingSizeUserId = useAgentFloatingButtonStore((s) => s.userId);
    const preferredFloatingSize = useAgentFloatingOverlaySizeStore((s) => s.preferredSize);
    const bindFloatingSizeUser = useAgentFloatingOverlaySizeStore((s) => s.bindUser);
    const persistFloatingSize = useAgentFloatingOverlaySizeStore((s) => s.persistSize);
    const resetFloatingSize = useAgentFloatingOverlaySizeStore((s) => s.resetSize);

    // floating/docked 共用同一份 stream（见 LimenThreadStreamContext 顶部注释）——
    // 不再各自建连接，切换形态不需要重新拉一遍历史。
    const { entry, assistantId, legacyAssistantIds, messages, isLoading, error, submit, retry, stop, autoRetryAttempt, stalled, justStopped, guidance, prolonged } = useSharedLimenThreadStream();
    // T64（QC BUG：鼠标/触摸板滑不动、放大后聊天记录"消失"）：原本是每次 messages/isLoading
    // 变化就无条件 `scrollTop = scrollHeight`，流式输出期间高频触发，用户往上滑一下就被摁回
    // 底部，观感等于"滚轮完全失效"。改用底部锚定控制器：只有用户本来就贴着底部时才追随，
    // 主动往上翻阅后停止追底（阈值判断见 agentMessageAutoScroll.ts，纯 DOM 逻辑、不依赖
    // orchestrator 链路的任何数据结构，limen 侧可安全复用）。
    // T112：控制器本体连同它挂靠的 DOM ref 一起挪进 LimenMessageList 子组件了（见该组件
    // 定义处的根因说明），这里不再直接调用 useAgentMessageAutoScroll。

    // 附件选择、粘贴和拖拽共用同一套校验与上传状态；发送成功后清空。
    const fileUpload = useLimenFileUpload();
    const handleFilesSelected = useCallback(
        (event: ChangeEvent<HTMLInputElement>) => {
            const files = Array.from(event.target.files ?? []);
            if (files.length > 0) void fileUpload.addFiles(files);
            event.target.value = '';
        },
        [fileUpload],
    );

    // T5：page/entity 上下文采集 + 位置指纹增量携带。
    const location = useLocation();
    const navigate = useNavigate();
    const params = useParams();
    const user = useCurrentUserStore((s) => s.user);

    // T9-A1：实体列表点击→白名单路由校验→当前页站内跳转（Abee 保持悬浮，与旧版一致）。
    const openEntity = useCallback(
        (item: AgentEntityListItem) => {
            const result = resolveAgentRoute({
                routeKey: item.routeKey,
                target: { type: item.type, id: item.id, title: item.title },
            });
            if (!result.ok) {
                staticMessage.warning(result.message);
                return;
            }
            trackAgentEvent('agent_navigation_open', { input_kind: 'limen', route_key: item.routeKey });
            // T12：半屏预览抽屉开着时保持窗口形态，只换抽屉里的需求（详见 preserveRequirementDrawer.ts）。
            // limen 面板有自己的实体跳转入口，不走 AgentMessageItem.openEntity——首次修 T12 时
            // 只改了后者，导致修复对 Abee 当前链路完全没生效（2026-08-14 线上实测发现）。
            navigate(resolveRequirementNavigationTarget(result.path, {
                pathname: location.pathname,
                search: location.search,
            }));
        },
        [navigate, location.pathname, location.search],
    );

    const selectedSpaceId = useMemo(() => {
        const fromUrl = new URLSearchParams(location.search).get('spaceId')?.trim();
        return fromUrl || readSelectedProjectSpaceId();
    }, [location.search]);
    const isSpaceAwarePage = location.pathname.startsWith('/project-space/');
    const { data: spacesData } = useSpacesQuery(
        { page: 1, pageSize: 100 },
        isSpaceAwarePage && Boolean(selectedSpaceId),
    );
    const selectedSpace = spacesData?.list.find((space) => space.id === selectedSpaceId);

    // T9-A6：上下文条 label 与 T5 envelope 同源（collectPageContext），只做展示。
    // T11：page_type 一并取出，驱动"按页面推荐快捷问题"。
    const snapshot = useCurrentPageSnapshot();
    const pageContextResult = useMemo(
        () =>
            collectPageContext({
                snapshot,
                pathname: location.pathname,
                search: location.search,
                spaceId: selectedSpaceId,
                spaceName: selectedSpace?.name,
                routeId: params.id ?? null,
                currentUserRoles: user?.roles ?? [],
            }),
        [snapshot, location.pathname, location.search, selectedSpaceId, selectedSpace?.name, params.id, user?.roles],
    );
    const pageBound = !contextDetached && !pageContextResult.defaultDetached;
    const pageType = pageBound ? pageContextResult.context.page_type : undefined;
    const pageContextKey = JSON.stringify([selectedSpaceId, location.pathname, location.search]);

    // T41：绑定到具体需求或 BUG 时，chip 显示 `编号 · 标题`，信封也带上同一份摘要。
    // 复用详情页对应的 query hook：详情页/抽屉刚拉过就是缓存命中，不额外维护一份请求状态。
    const boundRequirementId = pageType === 'requirement_detail'
        ? pageContextResult.context.entity?.id ?? undefined
        : undefined;
    const boundBugId = pageType === 'bug_detail'
        ? pageContextResult.context.entity?.id ?? undefined
        : undefined;
    const { data: boundRequirement } = useRequirementQuery(boundRequirementId);
    const { data: boundBug } = useBugDetailQuery(boundBugId);
    const boundRequirementSummary = useMemo(
        () => (boundRequirementId && boundRequirement
            ? { no: boundRequirement.requirementNo ?? null, title: boundRequirement.title ?? null }
            : null),
        [boundRequirementId, boundRequirement],
    );
    const boundBugSummary = useMemo(
        () => (boundBugId && boundBug
            ? { no: boundBug.bugNo ?? null, title: boundBug.title ?? null }
            : null),
        [boundBugId, boundBug],
    );
    const boundEntitySummary = boundRequirementSummary ?? boundBugSummary;
    /**
     * QC 2026-09-03 第二条：从需求详情点进任务详情后，上下文条仍只显示需求，
     * 看起来就是"助手不知道我在看任务"。
     *
     * 任务不另立为顶层实体（那会改掉后续所有工具调用的主体，影响面太大），
     * 只在这里把它显式标出来。标题取需求详情**已经加载过**的 cards——
     * 抽屉刚渲染完就是缓存命中，不额外发请求；取不到就只标"任务"，不猜。
     *
     * 返回 null 表示"当前不在任务上"，空串表示"在任务上但拿不到标题"。
     */
    const boundWorkItemTitle = useMemo(() => {
        const entity = pageContextResult.context.entity as { section?: string } | undefined;
        if (entity?.section !== 'work_item') return null;
        const item = snapshot?.workItem;
        if (item && item.id === pageContextResult.context.entity?.work_item_id && item.requirementId === boundRequirementId) return item.title;
        const cardId = new URLSearchParams(location.search).get('cardId')?.trim() || '';
        const card = cardId ? boundRequirement?.cards?.[cardId] : undefined;
        return card?.title?.trim() || '';
    }, [pageContextResult.context.entity, location.search, boundRequirement, boundRequirementId, snapshot?.workItem]);

    // 摘要还没到（首帧/缓存未命中）就退回 collectPageContext 的既有 label（"需求详情"），
    // 不显示占位骨架——上下文条只是提示，闪烁比朴素更影响观感。
    const pageContextLabel = useMemo(() => {
        let base = pageContextResult.label;
        if (boundEntitySummary) {
            const { no, title } = boundEntitySummary;
            const parts = [no?.trim(), title?.trim()].filter(Boolean);
            if (parts.length > 0) base = parts.join(' · ');
        }
        if (boundWorkItemTitle === null) return base;
        return `${base} › ${boundWorkItemTitle ? `任务 ${boundWorkItemTitle}` : '任务'}`;
    }, [boundEntitySummary, boundWorkItemTitle, pageContextResult.label]);

    useEffect(() => {
        setContextDetached(false);
    }, [pageContextKey]);

    // T11：切换页面类型时重新抽一批快捷问题；同一页面内切标签/刷新上下文条不重抽。
    // REQ-9603：无创建项目权限时不推荐「创建项目」。依赖取布尔值而不是 user 对象，
    // 避免 /api/user/me 刷新出一个内容相同的新对象就把推荐重抽一遍。
    const canCreateProjectFlag = user?.can_create_project;
    const hiddenChipKeys = useMemo(() => agentChipHiddenKeys({ can_create_project: canCreateProjectFlag }), [canCreateProjectFlag]);
    const [displayedChips, setDisplayedChips] = useState<LocalAgentChip[]>(() => pickAgentChips(pageType, AGENT_CHIP_DISPLAY_COUNT, new Set(), hiddenChipKeys));
    useEffect(() => {
        setDisplayedChips(pickAgentChips(pageType, AGENT_CHIP_DISPLAY_COUNT, new Set(), hiddenChipKeys));
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [pageType, hiddenChipKeys]);
    const handleShuffleChips = useCallback(() => {
        setDisplayedChips((prev) => pickAgentChips(pageType, AGENT_CHIP_DISPLAY_COUNT, new Set(prev.map((c) => c.key)), hiddenChipKeys));
    }, [pageType, hiddenChipKeys]);

    useEffect(() => {
        if (!active) return;
        setUiState(isLoading ? 'running' : 'idle');
    }, [active, isLoading, setUiState]);

    // T9-A8：面板打开/关闭埋点（仅活跃实例上报一次）。
    const openTrackedRef = useRef(false);
    useEffect(() => {
        if (!active) return;
        if (open && !openTrackedRef.current) {
            openTrackedRef.current = true;
            trackAgentEvent('agent_overlay_open', { phase: `limen:${placement}:${mode}` });
        } else if (!open && openTrackedRef.current) {
            openTrackedRef.current = false;
            trackAgentEvent('agent_overlay_close', { phase: `limen:${placement}:${mode}` });
        }
    }, [active, open, mode, placement]);

    // 追底逻辑已收敛进 useAgentMessageAutoScroll（见上方声明处的说明），这里不再手动摁 scrollTop。

    // ---- T9-A3：窗口尺寸按用户记忆 ----
    useEffect(() => {
        if (!isFloating) return;
        bindFloatingSizeUser(floatingSizeUserId);
    }, [bindFloatingSizeUser, floatingSizeUserId]);

    // ---- T9-A3：8 向缩放控制器（window 级 pointer 监听，与旧版一致） ----
    useEffect(() => {
        if (!isFloating || !open) return;

        const controller = createAgentFloatingOverlayResizeController({
            getRect: () => ({
                position: renderedFloatingPositionRef.current,
                size: renderedFloatingSizeRef.current,
            }),
            resizeRect: (start, direction, delta) =>
                resizeAgentFloatingOverlayRect(start, direction, delta, floatingMetricsRef.current.viewport),
            onPhaseChange: setFloatingResizeDirection,
            onRectChange: setTemporaryFloatingResizeRect,
            onCommit: (rect) => {
                persistFloatingSize(rect.size);
                setTemporaryFloatingPosition(rect.position);
                setTemporaryFloatingResizeRect(null);
            },
        });
        floatingResizeControllerRef.current = controller;

        const handlePointerMove = (event: PointerEvent) => {
            if (controller.pointerMove(event)) event.preventDefault();
        };
        const handlePointerUp = (event: PointerEvent) => {
            controller.pointerUp(event.pointerId);
        };
        const handlePointerCancel = (event: PointerEvent) => {
            if (controller.pointerCancel(event.pointerId) === 'cancelled') {
                setTemporaryFloatingResizeRect(null);
            }
        };

        window.addEventListener('pointermove', handlePointerMove, { passive: false });
        window.addEventListener('pointerup', handlePointerUp);
        window.addEventListener('pointercancel', handlePointerCancel);

        return () => {
            window.removeEventListener('pointermove', handlePointerMove);
            window.removeEventListener('pointerup', handlePointerUp);
            window.removeEventListener('pointercancel', handlePointerCancel);
            controller.dispose();
            floatingResizeControllerRef.current = null;
        };
    }, [isFloating, open, persistFloatingSize]);

    // 缩放拖动期间全局光标与禁选（与旧版一致）。
    useEffect(() => {
        if (!floatingResizeDirection) return;
        const previousCursor = document.body.style.cursor;
        const previousUserSelect = document.body.style.userSelect;
        document.body.style.cursor = FLOATING_RESIZE_CURSOR[floatingResizeDirection];
        document.body.style.userSelect = 'none';

        return () => {
            document.body.style.cursor = previousCursor;
            document.body.style.userSelect = previousUserSelect;
        };
    }, [floatingResizeDirection]);

    // ---- T9-A2：标题栏拖动控制器 ----
    useEffect(() => {
        if (!isFloating) return;
        overlayDragControllerRef.current = createAgentOverlayDragController({
            getPosition: () => renderedFloatingPositionRef.current,
            constrainPosition: (next) =>
                clampFloatingAgentPosition(next, floatingMetricsRef.current.viewport, renderedFloatingSizeRef.current),
            onPhaseChange: setOverlayDragPhase,
            onPositionChange: setTemporaryFloatingPosition,
        });

        return () => {
            overlayDragControllerRef.current?.dispose();
            overlayDragControllerRef.current = null;
        };
    }, [isFloating]);

    // 关闭时清空临时拖拽/缩放状态（与旧版一致）。
    useEffect(() => {
        if (!open) {
            setTemporaryFloatingPosition(null);
            setTemporaryFloatingResizeRect(null);
            setFloatingResizeDirection(null);
            overlayDragControllerRef.current?.dispose();
            floatingResizeControllerRef.current?.dispose();
        }
    }, [open]);

    // ---- 视口/自身尺寸测量（决定位置约束边界，与旧版一致） ----
    useLayoutEffect(() => {
        if (!isFloating) return;
        if (!open || !active) {
            setFloatingMeasured(false);
            setFloatingEnterAnimationDone(false);
            return;
        }

        const updateMetrics = () => {
            const overlay = measureFloatingAgentLayoutSize(overlayRef.current, FLOATING_AGENT_DEFAULT_OVERLAY_SIZE);
            const nextMetrics = {
                viewport: { width: window.innerWidth, height: window.innerHeight },
                overlay,
            };
            floatingMetricsRef.current = nextMetrics;
            setFloatingMetrics(nextMetrics);
            setTemporaryFloatingPosition((current) =>
                current ? clampFloatingAgentPosition(current, nextMetrics.viewport, nextMetrics.overlay) : null,
            );
            setFloatingMeasured(true);
        };

        updateMetrics();
        window.addEventListener('resize', updateMetrics);
        const resizeObserver = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(updateMetrics);
        if (overlayRef.current) resizeObserver?.observe(overlayRef.current);

        return () => {
            window.removeEventListener('resize', updateMetrics);
            resizeObserver?.disconnect();
        };
    }, [isFloating, open, active]);

    // ---- T9-A7：半屏左缘拖宽控制器（docked 实例专用，与旧版一致） ----
    const halfResizeControllerRef = useRef<AgentHalfPanelResizeController | null>(null);
    useEffect(() => {
        if (isFloating) return;

        const controller = createAgentHalfPanelResizeController({
            getViewportWidth: () => window.innerWidth,
            onRatioChange: setHalfWidthRatio,
        });
        halfResizeControllerRef.current = controller;

        const handlePointerMove = (event: PointerEvent) => {
            if (controller.pointerMove(event)) event.preventDefault();
        };
        const handlePointerUp = (event: PointerEvent) => {
            controller.pointerUp(event.pointerId);
        };
        const handlePointerCancel = (event: PointerEvent) => {
            controller.pointerCancel(event.pointerId);
        };

        window.addEventListener('pointermove', handlePointerMove, { passive: false });
        window.addEventListener('pointerup', handlePointerUp);
        window.addEventListener('pointercancel', handlePointerCancel);

        return () => {
            window.removeEventListener('pointermove', handlePointerMove);
            window.removeEventListener('pointerup', handlePointerUp);
            window.removeEventListener('pointercancel', handlePointerCancel);
            controller.dispose();
            halfResizeControllerRef.current = null;
        };
    }, [isFloating, setHalfWidthRatio]);

    // 路由变化：半屏自动收起为浮窗（与旧版一致），避免挡住新页面主内容。
    // 详情弹层状态由各页面统一写入 agentOverlayStore.detailOpen；这里仅消费该状态，
    // 不再根据 URL 反向覆盖，避免与需求、BUG、项目抽屉的 effect 产生竞态。
    useEffect(() => {
        if (isFloating) return;
        collapseOnRouteChange();
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [location.pathname]);

    const send = useCallback(
        (text: string, mentions: AgentUserMention[] = []) => {
            const trimmed = text.trim();
            if (!trimmed) return;
            if (fileUpload.isProcessing) {
                staticMessage.warning('附件上传中，请稍候再发送');
                return;
            }
            const uploadedFiles = fileUpload.getUploadedFiles();
            // T51：每条消息都带上 page_context（含 space.id），不再按"位置是否变化"增量携带——
            // 模型在同一 thread 内不会稳定把已知的 space_id 带进后续的写操作调用（实测坐实：
            // Abee 读操作正确带了 space_id，写操作 batch_defaults 却传空），一旦用户有多个
            // 空间，后端兜底会在候选缩到 1 个时静默选用、不问不报错——建错空间且无提示（P0）。
            // T9-A5 / T16 / T103：mentions、图片 platform_url、<uploaded_files> 文件名信号附在尾部。
            // page_context 由 buildLimenAgentSubmitText → buildContextEnvelope 统一组装。
            const finalText = buildLimenAgentSubmitText({
                text: trimmed,
                mentions,
                files: uploadedFiles,
                includeContext: true,
                context: {
                    snapshot,
                    detached: contextDetached,
                    pathname: location.pathname,
                    search: location.search,
                    spaceId: selectedSpaceId,
                    spaceName: selectedSpace?.name,
                    routeId: params.id ?? null,
                    currentUserRoles: user?.roles,
                    user: user ? { id: user.userId, name: user.username, role: user.roles?.[0] } : undefined,
                    // T41：与 chip 同一份摘要，让模型不必为认出当前需求或 BUG 再调一次工具。
                    entitySummary: boundEntitySummary,
                },
            });
            const openId = useAgentOverlayStore.getState().analyticsOpenId;
            submit(finalText, uploadedFiles.length > 0 ? uploadedFiles : undefined, index => {
                trackAgentEvent('agent_message_sent', { input_kind: 'limen', ...beginAbeeTurn(openId, threadId, index) });
            });
            setDraft('');
            fileUpload.clearFiles();
        },
        [submit, threadId, snapshot, location.pathname, location.search, selectedSpaceId, selectedSpace?.name, params.id, user, contextDetached, fileUpload, boundEntitySummary],
    );

    /** 新建会话：当前对话自然留存于 limen（不删除），本期不提供切回入口。 */
    const startNewChat = useCallback(() => {
        if (isLoading) return;
        setThreadId(null);
        setDraft('');
        setHistoryOpen(false);
        fileUpload.clearFiles();
    }, [isLoading, fileUpload, setThreadId, setDraft]);

    // 旧的两个菜单项去留还没和 UI 设计稿确认，先保留入口，行为按 limen 的会话模型
    // 诚实调整——不是简单照搬旧实现（旧的"清空对话历史"调用的是 codriveAgentSse 那套
    // 后端接口，会永久删除消息；limen 这边没有对应接口，且线程模型本来就是"新建=弃用旧线程
    // 但服务端保留"，所以这里不假装能"永久删除"，用词和实际行为对齐）。
    const clearConversationAllowed = Boolean(threadId) && !isLoading;
    const handleClearConversation = useCallback(() => {
        if (!clearConversationAllowed) return;
        setClearConfirmOpen(true);
    }, [clearConversationAllowed]);

    // T9-A4：重置窗口大小和位置（等价移植旧版 handleResetConversation 的窗口部分）。
    const handleResetWindow = useCallback(() => {
        floatingResizeControllerRef.current?.dispose();
        setTemporaryFloatingPosition(null);
        setTemporaryFloatingResizeRect(null);
        setFloatingResizeDirection(null);
        useAgentFloatingButtonStore
            .getState()
            .resetPosition({ width: window.innerWidth, height: window.innerHeight }, FLOATING_AGENT_DEFAULT_SIZE);
        resetFloatingSize();
        staticMessage.success('对话框大小和位置已重置');
    }, [resetFloatingSize]);

    // T6：ask_user_input 澄清/确认卡——不是原生 interrupt，续接方式就是发一条新的
    // human 消息（见 limenInterrupt.ts 注释）；提交答案走 send()（带位置指纹去重逻辑），
    // 取消走 submit() 直发哨兵文本（这是协议控制信号，不是用户在问问题，不需要带页面上下文）。
    const pendingCard = getPendingClarificationCard(messages);
    const handleSubmitCard = useCallback(
        (answers: ClarificationAnswer[]) => {
            if (!pendingCard) return;
            send(formatClarificationAnswersToQA(pendingCard.questions, answers));
        },
        [send, pendingCard],
    );
    const handleDismissCard = useCallback(() => {
        submit(USER_DISMISS_CARD_MESSAGE);
    }, [submit]);

    // T29：写前确认卡。后端已经把这次写操作拦下了（零落库），这里只负责把决定送回去——
    // 确认走 submit() 直发带 token 的续行文本（这是协议控制信号，不需要带页面上下文，
    // 也不能走 send() 的指纹去重：两次确认不同操作的文本可能高度相似）；取消沿用同一条哨兵串。
    const pendingWriteConfirmation = getPendingWriteConfirmation(messages);
    const handleConfirmWrite = useCallback(() => {
        if (!pendingWriteConfirmation) return;
        submit(formatWriteConfirmationApproval(pendingWriteConfirmation));
    }, [submit, pendingWriteConfirmation]);

    // ---- T9-A2/A3：位置/尺寸派生与 header 指针事件（与旧版同构） ----
    const constrainedPreferredFloatingSize = clampAgentFloatingOverlaySize(
        preferredFloatingSize,
        floatingMetrics.viewport,
    );
    const renderedFloatingSize = temporaryFloatingResizeRect?.size ?? constrainedPreferredFloatingSize;
    const resolvedBallPosition =
        ballPosition ?? getDefaultFloatingAgentPosition(floatingMetrics.viewport, FLOATING_AGENT_DEFAULT_SIZE);
    const floatingPosition = resolveFloatingAgentOverlayPosition(
        resolvedBallPosition,
        floatingMetrics.viewport,
        renderedFloatingSize,
    );
    const renderedFloatingPosition =
        temporaryFloatingResizeRect?.position ?? temporaryFloatingPosition ?? floatingPosition;
    renderedFloatingPositionRef.current = renderedFloatingPosition;
    renderedFloatingSizeRef.current = renderedFloatingSize;
    floatingMetricsRef.current = floatingMetrics;

    const releaseHeaderPointer = (event: ReactPointerEvent<HTMLDivElement>) => {
        try {
            if (event.currentTarget.hasPointerCapture(event.pointerId)) {
                event.currentTarget.releasePointerCapture(event.pointerId);
            }
        } catch {
            /* Pointer capture is optional in older embedded webviews. */
        }
    };

    const handleHeaderPointerDown = (event: ReactPointerEvent<HTMLDivElement>) => {
        const accepted = overlayDragControllerRef.current?.pointerDown(event) ?? false;
        if (!accepted) return;
        try {
            event.currentTarget.setPointerCapture(event.pointerId);
        } catch {
            /* Pointer capture is optional in older embedded webviews. */
        }
    };

    const handleHeaderPointerMove = (event: ReactPointerEvent<HTMLDivElement>) => {
        const handled = overlayDragControllerRef.current?.pointerMove(event) ?? false;
        if (handled) event.preventDefault();
    };

    const handleHeaderPointerUp = (event: ReactPointerEvent<HTMLDivElement>) => {
        overlayDragControllerRef.current?.pointerUp(event.pointerId);
        releaseHeaderPointer(event);
    };

    const handleHeaderPointerCancel = (event: ReactPointerEvent<HTMLDivElement>) => {
        overlayDragControllerRef.current?.pointerCancel(event.pointerId);
        releaseHeaderPointer(event);
    };

    const handleFloatingResizePointerDown = (
        direction: AgentFloatingOverlayResizeDirection,
        event: ReactPointerEvent<HTMLDivElement>,
    ) => {
        const accepted = floatingResizeControllerRef.current?.pointerDown(direction, event) ?? false;
        if (!accepted) return;
        overlayDragControllerRef.current?.dispose();
        event.preventDefault();
        event.stopPropagation();
    };

    // F25：subagent 建单场景主线程没有工具结果，实体池是空的——按编号回查补回可点链接。
    //
    // **必须放在下面 `if (!open || !active) return null` 之前**：这是个 hook，放在提前
    // return 之后会导致"关窗时少跑一个 hook、开窗时多跑一个"，React 直接抛 error #310
    // （Rendered more hooks than during the previous render）——2026-09-01 实测：点悬浮球
    // 必现「页面出错了」。本文件 235 行那段注释里"hook 调用在这个 return 之前"说的就是
    // 这条约束，我第一版没照做，栽在同一处。新增 hook 一律加在这一行上方。
    const resolvedEntities = useLimenEntityResolution(messages, selectedSpaceId);

    if (!open || !active) return null;

    const timeline = buildLimenTimeline(messages, isLoading, resolvedEntities);

    const shellClass = isFloating
        ? [
              floatingMeasured && !floatingEnterAnimationDone
                  ? 'codrive-agent-overlay-enter'
                  : floatingMeasured
                    ? ''
                    : 'invisible',
              'pointer-events-auto fixed flex flex-col overflow-hidden rounded-[20px] bg-[var(--color-bg-primary,var(--app-surface))] shadow-[0_4px_14px_var(--app-shadow-pop)]',
          ].join(' ')
        : 'relative flex h-full min-h-0 flex-none flex-col overflow-hidden border-l [border-left-style:solid] [border-left-color:var(--app-border)] bg-[var(--color-bg-primary,var(--app-surface))]';

    return (
        <aside
            ref={overlayRef}
            aria-label={`${AGENT_BRAND_TITLE} 会话（limen）`}
            data-agent-cursor-scope="true"
            style={{
                zIndex: agentChromeZIndex(isFloating ? APP_OVERLAY_Z_INDEX.agentFloating : APP_OVERLAY_Z_INDEX.agentDocked),
                ...(isFloating
                    ? {
                          left: renderedFloatingPosition.x,
                          top: renderedFloatingPosition.y,
                          width: renderedFloatingSize.width,
                          height: renderedFloatingSize.height,
                          transformOrigin: `${floatingPosition.origin.x}px ${floatingPosition.origin.y}px`,
                      }
                    : {
                          width: `${halfWidthRatio * 100}vw`,
                          minWidth: `${AGENT_HALF_WIDTH_MIN_RATIO * 100}vw`,
                          maxWidth: `${AGENT_HALF_WIDTH_MAX_RATIO * 100}vw`,
                      }),
            }}
            className={shellClass}
            onAnimationEnd={() => setFloatingEnterAnimationDone(true)}
        >
            {isFloating &&
                FLOATING_RESIZE_HANDLES.map(([direction, handleClassName]) => (
                    <div
                        key={direction}
                        aria-hidden
                        data-agent-floating-resize-handle={direction}
                        onPointerDown={(event) => handleFloatingResizePointerDown(direction, event)}
                        className={['absolute z-30 touch-none select-none', handleClassName].join(' ')}
                    />
                ))}
            {!isFloating && (
                <div
                    role="separator"
                    aria-label="调整 Agent 面板宽度"
                    aria-orientation="vertical"
                    aria-valuemin={35}
                    aria-valuemax={60}
                    aria-valuenow={Math.round(halfWidthRatio * 100)}
                    data-agent-half-resize-handle="true"
                    onPointerDown={(event) => {
                        const accepted = halfResizeControllerRef.current?.pointerDown(event) ?? false;
                        if (accepted) event.preventDefault();
                    }}
                    className="absolute inset-y-0 left-0 z-20 w-2 cursor-col-resize touch-none select-none"
                />
            )}
            {isFloating && (
            <style>{`
                .codrive-agent-overlay-enter {
                    animation: codriveAgentOverlayExpand 180ms cubic-bezier(0.2, 0.8, 0.2, 1) both;
                }
                @keyframes codriveAgentOverlayExpand {
                    from { opacity: 0.35; transform: scale(0.84); }
                    to { opacity: 1; transform: scale(1); }
                }
                @media (prefers-reduced-motion: reduce) {
                    .codrive-agent-overlay-enter { animation: none; }
                }
            `}</style>
            )}
            <div className="flex h-14 flex-none select-none items-center gap-2 px-4 py-2">
                <div
                    data-agent-header-drag-region="true"
                    data-drag-phase={isFloating ? overlayDragPhase : undefined}
                    onPointerDown={isFloating ? handleHeaderPointerDown : undefined}
                    onPointerMove={isFloating ? handleHeaderPointerMove : undefined}
                    onPointerUp={isFloating ? handleHeaderPointerUp : undefined}
                    onPointerCancel={isFloating ? handleHeaderPointerCancel : undefined}
                    style={
                        isFloating
                            ? {
                                  cursor: overlayDragPhase === 'dragging' ? 'grabbing' : 'grab',
                                  touchAction: 'none',
                              }
                            : undefined
                    }
                    className="flex min-w-0 flex-1 items-center gap-2 self-stretch"
                >
                    <span
                        aria-hidden
                        className="agent-bee-icon relative h-8 w-8 flex-none overflow-hidden rounded-full bg-[var(--color-bg-secondary,var(--app-surface-alt))]"
                    >
                        <img
                            alt=""
                            src={iconSrc}
                            draggable={false}
                            className="absolute left-1/2 top-[-5px] h-[50px] w-[50px] max-w-none -translate-x-1/2 object-cover brightness-[1.04]"
                        />
                    </span>
                    <span className="flex-none font-tag text-[16px] font-semibold leading-[1.3] text-[var(--app-text)]">{AGENT_BRAND_TITLE}</span>
                    <span className="min-w-2 flex-1" />
                </div>
                <div className="ml-auto flex flex-none items-center gap-5">
                    <PopupMenu>
                    <PopupMenu.Trigger>
                        <button
                            type="button"
                            title="更多操作"
                            aria-label="更多操作"
                            className="flex h-7 w-7 flex-none items-center justify-center rounded-md text-[var(--agent-header-action-color)] transition-colors hover:text-[var(--agent-header-action-hover-color)]"
                        >
                            <AgentHeaderActionIcon name="more" />
                        </button>
                    </PopupMenu.Trigger>
                    <PopupMenu.Content
                        align="end"
                        size="sm"
                        classNames={{ content: 'agent-companion-portal' }}
                        styles={{ content: { zIndex: agentChromeZIndex(APP_OVERLAY_Z_INDEX.agentPopup) } }}
                        menu={[
                            ...(HISTORY_MENU_ENABLED
                                ? [{
                                    key: 'history',
                                    icon: <HistoryOutlined aria-hidden />,
                                    label: '历史会话',
                                    onClick: () => setHistoryOpen(true),
                                }]
                                : []),
                            {
                                key: 'clear-history',
                                icon: <DeleteOutlined aria-hidden />,
                                label: '清空当前对话',
                                disabled: !clearConversationAllowed,
                                onClick: handleClearConversation,
                            },
                            {
                                key: 'reset-window',
                                icon: <RedoOutlined aria-hidden />,
                                label: '重置对话框',
                                disabled: !isFloating,
                                onClick: handleResetWindow,
                            },
                        ]}
                    />
                </PopupMenu>
                {!detailOpen && (
                    <button
                        type="button"
                        onClick={isHalf ? collapseToDrawer : expandToHalf}
                        title={isHalf ? '收起为浮窗' : '展开半屏'}
                        aria-label={isHalf ? '收起为浮窗' : '展开半屏'}
                        aria-pressed={isHalf}
                        className="flex h-7 w-7 flex-none items-center justify-center rounded-md text-[var(--agent-header-action-color)] transition-colors hover:text-[var(--agent-header-action-hover-color)]"
                    >
                        {isHalf ? (
                            <AgentHeaderActionIcon name="reduce" />
                        ) : (
                            <AgentHeaderActionIcon name="enlarge" />
                        )}
                    </button>
                )}
                {NEW_CHAT_BUTTON_ENABLED && (
                    <button
                        type="button"
                        onClick={startNewChat}
                        disabled={isLoading || (!threadId && timeline.length === 0)}
                        title="新建会话"
                        aria-label="新建会话"
                        className="flex h-7 w-7 flex-none items-center justify-center rounded-md text-[var(--agent-header-action-color)] transition-colors hover:text-[var(--agent-header-action-hover-color)] disabled:cursor-not-allowed disabled:opacity-40"
                    >
                        <AgentHeaderActionIcon name="add" />
                    </button>
                )}
                <button
                    type="button"
                    onClick={closeOverlay}
                    title="关闭"
                    aria-label={`关闭 ${AGENT_BRAND_TITLE}`}
                    className="flex h-7 w-7 flex-none items-center justify-center rounded-md text-[var(--agent-header-action-color)] transition-colors hover:text-[var(--agent-header-action-hover-color)]"
                >
                    <AgentHeaderActionIcon name="close" />
                </button>
                </div>
            </div>

            {pageBound && pageContextLabel && (
                <AgentContextBar
                    density="compact"
                    label={pageContextLabel}
                    onDismiss={() => setContextDetached(true)}
                />
            )}

            <LimenMessageList
                timeline={timeline}
                isLoading={isLoading}
                threadId={threadId}
                displayName={user?.username}
                stalled={stalled}
                error={error}
                autoRetryAttempt={autoRetryAttempt}
                justStopped={justStopped}
                guidance={guidance}
                prolonged={prolonged}
                subagentDispatchPending={hasUnfinishedSubagentDispatch(messages as never)}
                pendingWriteConfirmation={pendingWriteConfirmation}
                pendingCard={pendingCard}
                openEntity={openEntity}
                handleConfirmWrite={handleConfirmWrite}
                handleDismissCard={handleDismissCard}
                handleSubmitCard={handleSubmitCard}
                retry={isUnavailableThread(error) ? startNewChat : retry}
            />

            {historyOpen && (
                <LimenThreadListPanel
                    entry={entry}
                    assistantId={assistantId}
                    legacyAssistantIds={legacyAssistantIds}
                    currentThreadId={threadId}
                    onSelect={(nextThreadId) => {
                        setThreadId(nextThreadId);
                        setHistoryOpen(false);
                    }}
                    onClose={() => setHistoryOpen(false)}
                />
            )}

            <div className={AGENT_CHIP_BAR_CLASS}>
                <div className="flex items-center gap-2">
                    <AgentChips
                        chips={displayedChips}
                        disabled={isLoading}
                        onSelect={(chip) => {
                            trackAgentEvent('agent_chip_clicked', { input_kind: 'limen', chip_key: chip.key });
                            send(chip.text);
                        }}
                    />
                    <button
                        type="button"
                        onClick={handleShuffleChips}
                        disabled={isLoading}
                        title="换一批推荐问题"
                        aria-label="换一批推荐问题"
                        className="flex h-7 w-7 flex-none items-center justify-center rounded-full text-[var(--app-text-muted)] hover:bg-[color-mix(in_srgb,var(--app-text)_8%,var(--app-surface-alt))] hover:text-[var(--app-accent)] disabled:cursor-not-allowed disabled:opacity-40"
                    >
                        <RedoOutlined className="text-[11px]" />
                    </button>
                </div>
            </div>

            <AgentComposerWithUserLookup
                draft={draft}
                mentions={draftMentions}
                onDraftChange={setDraftState}
                onSend={(text, mentions) => send(text, mentions)}
                uiState={isLoading ? 'running' : 'idle'}
                lastSentText={null}
                onStop={stop}
                attachmentPreview={
                    fileUpload.pendingFiles.length > 0
                        ? fileUpload.pendingFiles.map((file) => (
                              <LimenFileChip
                                  key={file.id}
                                  file={file}
                                  onRemove={() => fileUpload.removeFile(file.id)}
                              />
                          ))
                        : null
                }
                leadingAction={(
                    <>
                        <input
                            ref={fileUpload.fileInputRef}
                            type="file"
                            multiple
                            hidden
                            accept={LIMEN_UPLOAD_ACCEPT}
                            onChange={handleFilesSelected}
                        />
                        <button
                            type="button"
                            onClick={fileUpload.openFilePicker}
                            disabled={isLoading}
                            title="添加附件（支持图片、表格、HTML 和文档，也可拖拽至输入框上传）"
                            aria-label="添加附件"
                            className="inline-flex h-4 flex-none items-center gap-1 p-0 font-tag text-[12px] font-normal leading-[1.3] text-[var(--agent-composer-secondary-text)] transition-colors hover:text-[var(--app-text)] disabled:cursor-not-allowed disabled:opacity-40"
                        >
                            <svg
                                width="16"
                                height="16"
                                viewBox="0 0 16 16"
                                fill="none"
                                aria-hidden
                            >
                                <path
                                    d="M11.0067 1.40431C11.713 1.438 12.5091 1.69003 13.0952 2.27606C13.6152 2.79602 13.8719 3.51087 13.9233 4.16147C13.9726 4.78545 13.8407 5.49976 13.3895 5.95965L13.3901 5.9603L7.69874 11.9362C7.69539 11.9397 7.69176 11.9432 7.68832 11.9466C6.55185 13.0831 5.09713 12.6686 4.50733 11.8822C3.89744 11.0686 4.11694 9.83694 4.84783 9.10614L9.40121 4.55275L10.2495 5.40171L5.69614 9.95444C5.2886 10.3619 5.29367 10.9308 5.46762 11.1628C5.66175 11.4213 6.2663 11.6679 6.83611 11.1016L12.521 5.13283L12.5314 5.12176C12.641 5.01201 12.7632 4.70857 12.7274 4.25588C12.6933 3.82499 12.5231 3.40127 12.2469 3.12502C11.9226 2.80067 11.4382 2.62616 10.9494 2.60288C10.4336 2.57831 10.0799 2.72512 9.96501 2.83986L4.27361 8.53192C4.26079 8.54473 4.24717 8.55677 4.23324 8.56838C4.0431 8.72686 3.6088 9.26538 3.3921 9.98765C3.18435 10.6803 3.1872 11.4983 3.7684 12.3119C4.1913 12.9038 4.8842 13.2648 5.62322 13.3783C6.35718 13.4909 7.03633 13.3446 7.44548 13.0534L12.5314 7.96811L12.9559 8.39194L13.3797 8.81642L8.25733 13.9388C8.23728 13.9589 8.21556 13.9778 8.19288 13.9948C7.46046 14.5439 6.41451 14.7138 5.44158 14.5645C4.45718 14.4134 3.44256 13.9206 2.79184 13.0098C1.95002 11.8314 1.95279 10.6099 2.24301 9.64259C2.51431 8.73836 3.04713 8.01664 3.42465 7.68296L9.11671 1.99155C9.57106 1.53729 10.3275 1.37196 11.0067 1.40431Z"
                                    fill="currentColor"
                                />
                            </svg>
                            <span>上传附件</span>
                        </button>
                    </>
                )}
                onPasteFiles={(files) => void fileUpload.addFiles(files)}
                onDropFiles={(files) => void fileUpload.addFiles(files)}
            />
            <Modal
                classNames={{ root: 'agent-companion-portal' }}
                opened={clearConfirmOpen}
                onClose={() => setClearConfirmOpen(false)}
                title="清空当前对话？"
                type="sm"
                zIndex={APP_OVERLAY_Z_INDEX.agentPopup}
            >
                <p className="m-0 text-[14px] leading-6 text-[var(--color-text-text-primary,var(--app-text))]">将开始一个新对话；原对话内容仍保留在服务端，本期暂不提供找回入口。</p>
                <Modal.Footer className="flex justify-end gap-2">
                    <Button type="secondary" h={32} radius={99} onClick={() => setClearConfirmOpen(false)}>取消</Button>
                    <Button type="red" h={32} radius={99} onClick={() => { setClearConfirmOpen(false); startNewChat(); }}>确认清空</Button>
                </Modal.Footer>
            </Modal>
        </aside>
    );
}
