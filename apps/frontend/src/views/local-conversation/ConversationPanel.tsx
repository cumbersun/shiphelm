import { forwardRef, useImperativeHandle, useRef, type ComponentProps, type ReactNode } from 'react';
import { ArrowDown } from 'lucide-react';
import { ConversationComposer, type ConversationComposerProps } from './ConversationComposer';
import { QueuePanel } from './QueuePanel';
import { ConversationLoading } from './ConversationLoading';
import { ConversationMessageRail } from './ConversationMessageRail';
import { ConversationTurns, createTimelineMemory, TimelineMemoryProvider, type LoadRunEvents } from './RunTimeline';
import type { OpenConversationFile } from './ConversationMarkdown';
import { useConversationReading } from './useConversationReading';
import type { Run, Snapshot } from './session';
import './execution.css';

export interface ConversationPanelHandle { jumpToLatest: () => void }
export interface ConversationPanelProps {
    onRetrySend?: () => void;
    selection: string;
    readingKey?: string;
    state: Snapshot;
    historyReady?: boolean;
    historyPending?: boolean;
    refreshing?: boolean;
    loadOlder?: () => void;
    loadRunEvents?: LoadRunEvents;
    onRetryHistory?: () => void;
    onCheck?: () => void;
    onOpenFile?: OpenConversationFile;
    onCancel: (run: Run) => void;
    header?: ReactNode;
    empty: ReactNode;
    afterMessages?: ReactNode;
    composerUnavailable?: ReactNode;
    composerBefore?: ReactNode;
    queue?: ComponentProps<typeof QueuePanel>;
    composer?: Omit<ConversationComposerProps, 'stopPending' | 'localFinished'>;
}

// ExecutionWorkspace owns real sessions; Workflow supplies a local adapter.
// Both use the same message, reading, queue and composer behavior here.
export const ConversationPanel = forwardRef<ConversationPanelHandle, ConversationPanelProps>(function ConversationPanel({
    onRetrySend, selection, readingKey, state, historyReady = true, historyPending, refreshing,
    loadOlder, loadRunEvents, onRetryHistory, onCheck, onOpenFile, onCancel,
    header, empty, afterMessages, composerUnavailable, composerBefore, queue, composer,
}, ref) {
    const timelineMemory = useRef(createTimelineMemory());
    const hasConversationContent = !!state.pendingSend || state.messages.length > 0 || !!state.runs?.length;
    const activity = JSON.stringify([state.pendingSend?.id,state.messages.map((message) => [message.id, message.content.length]), state.runs?.map((run) => {
        const events = state.events?.[run.id] ?? [];
        return [run.id, run.status, Math.max(run.persisted_through_seq, events[events.length - 1]?.seq ?? 0)];
    })]);
    const reading = useConversationReading(readingKey, selection, historyReady, activity, loadOlder ? {
        hasOlder: state.hasOlder, loading: state.loadingOlder, error: state.olderError, load: loadOlder,
    } : undefined);
    useImperativeHandle(ref, () => ({ jumpToLatest: reading.jumpToLatest }));
    return <div className="cli-chat cli-chat-with-rail">
        {header}
        <div className="cli-message-viewport">
            <div className="cli-message-scroll" role="region" aria-label="对话消息" tabIndex={0} ref={reading.scrollRef} onScroll={reading.onScroll}>
                <div className="cli-message-stream" ref={reading.streamRef}>
                    {historyReady && state.hasOlder && <div className="cli-history-pagination"><button type="button" className="cli-history-more" disabled={state.loadingOlder} onClick={loadOlder}>{state.loadingOlder ? '加载中…' : state.olderError ? '加载失败，点击重试' : '加载更早的对话'}</button></div>}
                    {historyReady && state.historyError && <div className="cli-history-error" role="alert"><span>{state.status}</span><button onClick={onRetryHistory}>重新加载会话</button></div>}
                    {historyPending ? <ConversationLoading key={selection} /> : !historyReady ? <div className="cli-history-error" role="alert"><p>{state.status}</p><button onClick={onRetryHistory}>重新加载会话</button></div> : !state.pendingSend && !state.messages.length && !state.busy && !state.runs?.length ? empty : <TimelineMemoryProvider value={timelineMemory.current}>
                        <ConversationTurns onRetrySend={onRetrySend} key={selection} state={state} refreshing={refreshing} onCheck={onCheck} onOpenFile={onOpenFile} onCancel={onCancel} loadRunEvents={loadRunEvents} />
                    </TimelineMemoryProvider>}
                    {afterMessages}
                </div>
            </div>
            <ConversationMessageRail key={selection} scrollRef={reading.scrollRef} streamRef={reading.streamRef} ready={historyReady && !historyPending} onNavigate={reading.jumpToAnchor} />
            {historyReady && !historyPending && hasConversationContent && reading.away && <div className="cli-latest-dock"><button type="button" className="cli-latest" aria-label="回到最新消息" onClick={reading.jumpToLatest}><ArrowDown size={14} aria-hidden /><span>{reading.unread ? '有新内容 · 回到最新' : '回到最新消息'}</span></button></div>}
        </div>
        <div className="cli-composer-area">
            {composerUnavailable || <>
                {composerBefore}
                {queue && <QueuePanel key={selection} {...queue} />}
                {composer && <ConversationComposer {...composer} stopPending={state.stopPending} localFinished={state.localFinished} />}
            </>}
        </div>
    </div>;
});
