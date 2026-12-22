import { useMemo } from 'react';
import { useNavigate, useLocation } from 'react-router-dom';
import { Avatar } from '@gate/gate-ui';
import type { Message } from '@langchain/langgraph-sdk';
import type { AgentEntityListItem } from '@/api/codriveAgentTypes';
import { staticMessage } from '@/utils/antdStatic';
import {
    formatClarificationAnswersToQA,
    formatWriteConfirmationApproval,
    USER_DISMISS_CARD_MESSAGE,
    type ClarificationAnswer,
    type ClarificationCardPayload,
    type WriteConfirmationCardPayload,
} from '@/utils/limenInterrupt';
import { AgentMessageText } from '@/views/codrive-agent/AgentMessageText';
import { AgentErrorBlock } from '@/views/codrive-agent/AgentErrorBlock';
import { ClarificationCard } from '@/views/codrive-agent/ClarificationCard';
import './activityAbeeReply.css';
import { WriteConfirmCard } from '@/views/codrive-agent/WriteConfirmCard';
import { EntityListBlock } from '@/views/codrive-agent/EntityListBlock';
import {
    buildLimenTimeline,
    collectEntityItemsFromMessages,
    resolveLimenTimelineSpacingClass,
    type LimenTimelineItem,
} from '@/views/codrive-agent/limenMessageAdapter';
import { useLimenEntityResolution } from '@/views/codrive-agent/useLimenEntityResolution';
import { resolveAgentRoute } from '@/views/codrive-agent/navigation/resolveAgentRoute';
import { resolveRequirementNavigationTarget } from '@/views/codrive-agent/navigation/preserveRequirementDrawer';
import { trackAgentEvent } from '@/views/codrive-agent/telemetry/agentTelemetry';
import { readSelectedProjectSpaceId } from '@/store/selectedProjectSpaceId';
import { ABEE_AVATAR_URL } from './abeeAvatar';
import { formatAbsoluteTime } from './activityTimelineShared';
import { resolveActivityAbeeLimenTurn } from './activityAbeeLimenStream';
import { linkifyEntityCodesInMarkdown } from './activityAbeeEntityLinks';
import { useOptionalSharedLimenThreadStreamLive } from '@/views/codrive-agent/LimenThreadStreamContext';

export type ActivityAbeeStreamReply = {
    id: string;
    status: 'streaming' | 'awaiting_user' | 'completed' | 'error';
    content: string;
    error?: string;
    createdAt: number;
    threadItemId?: string;
    baselineMessageCount?: number;
};

export type ActivityAbeeLimenReplyProps = {
    reply: ActivityAbeeStreamReply;
    /** 当前 limen 线程消息；仅活跃回复传入，用于按消息类型渲染完整 UI */
    messages?: readonly Message[] | null;
    isLoading?: boolean;
    onContinue?: (text: string) => void;
};

function renderTurnItem(item: LimenTimelineItem, previous: LimenTimelineItem | null, onOpenEntity: (item: AgentEntityListItem) => void) {
    const spacingClass = resolveLimenTimelineSpacingClass(previous, item);
    if (item.type === 'user') return null;
    // 动态区不展示 Overlay 进度条（处理中｜正在理解…），仅保留卡片头「思考中」。
    if (item.type === 'thinking') return null;
    return (
        <div key={item.key} className={['flex w-full flex-col gap-2.5', spacingClass].join(' ')}>
            <div className="flex w-full justify-start">
                <div className="w-full max-w-full text-[var(--agent-message-primary-text,var(--app-text))]">
                    <AgentMessageText text={item.text} streaming={item.streaming} variant="limenPlain" />
                    {!item.streaming && item.entityList?.length ? (
                        <EntityListBlock items={item.entityList} onOpen={onOpenEntity} />
                    ) : null}
                </div>
            </div>
            {!item.streaming && item.mediaAnalysisFailed ? (
                <AgentErrorBlock text="图片理解工具暂时故障了，建议你上报这个问题，我们会尽快修复。你也可以先直接告诉我图片里的内容，我来帮你继续处理。" />
            ) : null}
        </div>
    );
}

/**
 * 动态区 Abee 流式回复：复用 LimenAgentOverlay 的消息类型渲染（正文 / 实体列表 /
 * 澄清卡 / 写前确认卡）。不展示 Overlay 思考进度条，仅用卡片头「思考中」示意。
 * 待确认时不落库，由 onContinue 把用户决定送回 limen。
 */
export function ActivityAbeeLimenReply({
    reply,
    messages = null,
    isLoading = false,
    onContinue,
}: ActivityAbeeLimenReplyProps) {
    const navigate = useNavigate();
    const location = useLocation();
    const limenStream = useOptionalSharedLimenThreadStreamLive();
    void limenStream?.streamRevision;
    void limenStream?.streamActivitySignal;
    const baseline = reply.baselineMessageCount ?? 0;
    const isLiveTurn = reply.status === 'streaming' || reply.status === 'awaiting_user';
    // 流式阶段必须读共享 limen 快照；父组件传入的 messages 可能在 token 更新间滞后。
    const liveMessages = isLiveTurn
        ? (limenStream?.messages ?? messages ?? null)
        : (messages ?? limenStream?.messages ?? null);
    const useLimenUi = Boolean(
        liveMessages && reply.baselineMessageCount != null && reply.status !== 'error',
    );

    const limenLoading = reply.status === 'streaming'
        ? Boolean(limenStream?.isLoading ?? isLoading)
        : Boolean(isLoading);

    const resolution = useLimenUi && liveMessages
        ? resolveActivityAbeeLimenTurn(liveMessages, baseline, limenLoading)
        : null;

    const turnMessages = useLimenUi && liveMessages ? liveMessages.slice(baseline) : [];
    const spaceId = readSelectedProjectSpaceId();
    const resolvedEntities = useLimenEntityResolution(liveMessages ?? [], spaceId);
    const timeline = useLimenUi
        ? buildLimenTimeline(
            [...turnMessages],
            limenLoading || reply.status === 'streaming',
            resolvedEntities,
        )
        : [];

    const entityMapForLinks = useMemo(() => {
        const slice = liveMessages && reply.baselineMessageCount != null
            ? liveMessages.slice(baseline)
            : [];
        const map = collectEntityItemsFromMessages(slice);
        for (const [code, item] of resolvedEntities) {
            if (!map.has(code)) map.set(code, item);
        }
        return map;
    }, [liveMessages, baseline, reply.baselineMessageCount, resolvedEntities]);

    const clarification: ClarificationCardPayload | null =
        resolution?.kind === 'awaiting_user' ? resolution.clarification : null;
    const writeConfirmation: WriteConfirmationCardPayload | null =
        resolution?.kind === 'awaiting_user' ? resolution.writeConfirmation : null;

    const thinking = reply.status === 'streaming' || isLoading;
    const awaitingUser = reply.status === 'awaiting_user'
        || resolution?.kind === 'awaiting_user';
    // 优先读 limen 消息快照（随 streamRevision 刷新）；reply.content 仅作 Panel 同步副本。
    const streamBody = resolution?.assistantText || reply.content || '';
    const displayBody = linkifyEntityCodesInMarkdown(streamBody, entityMapForLinks);
    const showPrimaryText = reply.status === 'streaming' || Boolean(streamBody.trim());

    const openEntity = (item: AgentEntityListItem) => {
        const result = resolveAgentRoute({
            routeKey: item.routeKey,
            target: { type: item.type, id: item.id, title: item.title },
        });
        if (!result.ok) {
            staticMessage.warning(result.message);
            return;
        }
        trackAgentEvent('agent_navigation_open', { input_kind: 'limen', route_key: item.routeKey });
        navigate(resolveRequirementNavigationTarget(result.path, {
            pathname: location.pathname,
            search: location.search,
        }));
    };

    const handleSubmitClarification = (answers: ClarificationAnswer[]) => {
        if (!clarification || !onContinue) return;
        onContinue(formatClarificationAnswersToQA(clarification.questions, answers));
    };

    const handleConfirmWrite = () => {
        if (!writeConfirmation || !onContinue) return;
        onContinue(formatWriteConfirmationApproval(writeConfirmation));
    };

    const handleDismiss = () => {
        onContinue?.(USER_DISMISS_CARD_MESSAGE);
    };

    return (
        <div
            aria-label="Abee 回复"
            /* Figma 6138-282107 / 6151-282449：Abee 回复与普通回复同构，不再套灰底卡片 */
            /* 「思考中」正文区还是空的，gap 会在头像行下方留出 8px 空白，此时不要间距 */
            className={thinking && !streamBody.trim() ? 'flex flex-col' : 'flex flex-col gap-2'}
            data-abee-reply={awaitingUser ? 'awaiting_user' : reply.status}
        >
            <div className="flex h-8 items-center gap-1">
                <Avatar autoContrast name="Abee" rounded size={20} src={ABEE_AVATAR_URL} />
                <span className="text-[12px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)]">Abee</span>
                {thinking ? (
                    <span className="activity-abee-thinking text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                        思考中
                    </span>
                ) : awaitingUser ? (
                    <span className="text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                        等待确认
                    </span>
                ) : (
                    <time className="text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
                        {formatAbsoluteTime(reply.createdAt)}
                    </time>
                )}
            </div>

            {reply.status === 'error' ? (
                <p className="m-0 text-sm text-[var(--color-text-text-error,#e11d48)]">
                    {reply.error || 'Abee 回复失败'}
                </p>
            ) : useLimenUi ? (
                <div className="flex flex-col">
                    {showPrimaryText ? (
                        <AgentMessageText
                            key={reply.id}
                            streaming={reply.status === 'streaming' && thinking}
                            text={displayBody}
                            variant="limenPlain"
                        />
                    ) : (
                        timeline.map((item, index) => renderTurnItem(item, timeline[index - 1] ?? null, openEntity))
                    )}
                    {showPrimaryText && reply.status !== 'streaming' ? timeline.map((item) => {
                        if (item.type !== 'assistant' || item.streaming) return null;
                        if (!item.entityList?.length && !item.mediaAnalysisFailed) return null;
                        return (
                            <div key={item.key} className="mt-2.5 flex flex-col gap-2.5">
                                {item.entityList?.length ? (
                                    <EntityListBlock items={item.entityList} onOpen={openEntity} />
                                ) : null}
                                {item.mediaAnalysisFailed ? (
                                    <AgentErrorBlock text="图片理解工具暂时故障了，建议你上报这个问题，我们会尽快修复。你也可以先直接告诉我图片里的内容，我来帮你继续处理。" />
                                ) : null}
                            </div>
                        );
                    }) : null}
                    {writeConfirmation ? (
                        <div className="mt-2.5">
                            <WriteConfirmCard
                                disabled={isLoading}
                                payload={writeConfirmation}
                                variant="moments"
                                onConfirm={handleConfirmWrite}
                                onDismiss={handleDismiss}
                            />
                        </div>
                    ) : null}
                    {clarification ? (
                        <div className="mt-2.5">
                            <ClarificationCard
                                disabled={isLoading}
                                payload={clarification}
                                variant="moments"
                                onDismiss={handleDismiss}
                                onSubmit={handleSubmitClarification}
                            />
                        </div>
                    ) : null}
                </div>
            ) : reply.content ? (
                <AgentMessageText
                    text={linkifyEntityCodesInMarkdown(reply.content, entityMapForLinks)}
                    streaming={thinking}
                    variant="limenPlain"
                />
            ) : null}
        </div>
    );
}
