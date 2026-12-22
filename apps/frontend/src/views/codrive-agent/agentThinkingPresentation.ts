import type {
    ThinkingBlock,
    ThinkingOutcome,
    ThinkingStep,
} from './sse/agentStreamReducer';

export type ThinkingPresentation = {
    running: boolean;
    summary: string;
    metrics: string | null;
    currentStepId: string | null;
    outcome?: ThinkingOutcome;
};

const COMPLETED_STEP_COPY = new Map<string, string>([
    ['正在理解你的请求。', '理解你的请求完成。'],
    ['正在理解你的需求。', '理解你的需求完成。'],
    ['正在读取当前页面和最近对话。', '读取当前页面和最近对话完成。'],
    ['正在结合当前信息确认范围。', '结合当前信息确认范围完成。'],
    ['正在判断需要使用哪个处理技能。', '确认处理方式完成。'],
    ['正在确认处理方式。', '确认处理方式完成。'],
    ['已确定处理技能，正在准备工具。', '准备所需信息完成。'],
    ['已理解需求，正在准备所需信息。', '已理解需求，准备所需信息完成。'],
    ['正在查询并生成回复。', '查找信息并整理结果完成。'],
    ['正在查找信息并整理结果。', '查找信息并整理结果完成。'],
]);

export function stripThinkingStepTerminalPeriod(text: string): string {
    return text.trimEnd().replace(/[。.．]+$/, '');
}

export function stripThinkingSummaryTerminalPunctuation(text: string): string {
    return text.trimEnd().replace(/[。.．…]+$/, '');
}

export function resolveCompletedStepText(step: ThinkingStep): string {
    if (step.kind === 'tool' && step.toolStatus === 'failed') {
        return stripThinkingStepTerminalPeriod(step.text);
    }

    const text = step.text.trim();
    const fixedCopy = COMPLETED_STEP_COPY.get(text);
    if (fixedCopy) return stripThinkingStepTerminalPeriod(fixedCopy);

    const prepared = text.match(/^已确定(.+?)[，,]\s*正在(.+?)[。.．…]*$/);
    if (prepared) {
        return stripThinkingStepTerminalPeriod(
            `已确定${prepared[1]}，${prepared[2]}完成。`,
        );
    }

    const running = text.match(/^正在(.+?)[。.．…]*$/);
    if (running) {
        return stripThinkingStepTerminalPeriod(`${running[1]}完成。`);
    }

    return stripThinkingStepTerminalPeriod(text);
}

export function resolveThinkingPresentation(
    thinking: ThinkingBlock,
): ThinkingPresentation {
    const running = thinking.status === 'running';
    const stepCount = thinking.steps.length;

    if (running) {
        return {
            running: true,
            summary: thinking.summary || '正在处理…',
            metrics: null,
            currentStepId: stepCount > 0
                ? thinking.steps[stepCount - 1].id
                : null,
        };
    }

    const outcome = thinking.outcome ?? 'completed';
    const summary =
        outcome === 'cancelled'
            ? '已终止'
            : outcome === 'failed'
              ? '处理失败'
              : '已完成';

    return {
        running: false,
        summary,
        metrics: `${stepCount} 个处理步骤`,
        currentStepId: null,
        outcome,
    };
}

export function shouldShowPendingThinking(
    running: boolean,
    activeThinking: ThinkingBlock | null | undefined,
    renderedThinking: ThinkingBlock | null | undefined,
): boolean {
    const currentThinkingAlreadyRendered =
        renderedThinking?.status === 'running' &&
        Boolean(renderedThinking.steps.length);
    return running && !activeThinking?.steps.length && !currentThinkingAlreadyRendered;
}

type EmptyConversationInput = {
    messageCount: number;
    historyStatus: 'idle' | 'loading' | 'ready' | 'error';
    running: boolean;
    hasThinking: boolean;
};

export function shouldShowEmptyConversation({
    messageCount,
    historyStatus,
    running,
    hasThinking,
}: EmptyConversationInput): boolean {
    return (
        historyStatus === 'ready' &&
        messageCount === 0 &&
        !running &&
        !hasThinking
    );
}
