/** REQ-1963 presentation only. Urgency and action decisions remain backend-owned. */
export const taskProgressResultLabels: Record<string, string> = {
    BLOCKED: '阻塞待解', POSSIBLE_BLOCKER: '疑似卡点', ARTIFACT_PENDING_RETURN: '产物待回传',
    CONFIRM_COMPLETE: '待确认完成', ACTION_REQUIRED: '需要推进', SCHEDULE_MISSING: '排期待补充',
    NO_ACTION: '暂无待推进项', ON_TRACK: '进展正常', COMPLETED: '已完成',
};

export function taskProgressStatusLabel(progress: { resultType: string; actionRequired: boolean; urgency: string }, detail = false): string {
    if (progress.resultType === 'COMPLETED') return '已完成';
    if (!progress.actionRequired) return '暂不需要行动';
    if (progress.resultType === 'SCHEDULE_MISSING') return '信息不完整';
    return detail && progress.urgency === 'RED' ? '需要行动-需立即处理' : '需要行动';
}

export function taskProgressTone(urgency: string) {
    const tokens = urgency === 'RED'
        ? { foreground: '--color-text-text-error', background: '--color-cmpt-redfunct-bg' }
        : urgency === 'YELLOW'
            ? { foreground: '--color-text-text-warning', background: '--color-cmpt-orange-bg' }
            : urgency === 'GREEN'
                ? { foreground: '--color-text-text-success', background: '--color-cmpt-greenfunct-bg' }
                : { foreground: '--color-text-text-tertiary', background: '--color-cmpt-input' };
    const color = `var(${tokens.foreground})`;
    return {
        color,
        stripBackground: `var(${tokens.background})`,
        commentBackground: `color-mix(in srgb, ${color} 4%, transparent)`,
        commentBorder: `color-mix(in srgb, ${color} 20%, transparent)`,
    };
}
