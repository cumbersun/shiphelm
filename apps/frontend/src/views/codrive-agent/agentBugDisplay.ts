const BUG_PLATFORM_VALUE_LABELS: Record<string, string> = {
    blocker: '致命 P0',
    critical: '严重 P1',
    major: '主要 P2',
    minor: '次要 P3',
    trivial: '轻微 P4',
    new: '新建',
    handling: '处理中',
    resolved: '已解决',
    verifying: '验证中',
    closed: '已关闭',
    reopened: '重新打开',
    rejected: '已拒绝',
    suspended: '已挂起',
};

/** 兼容旧历史实体卡片中已经持久化的 Bug 原始枚举值。 */
export function localizeAgentBugSubtitle(subtitle: string): string {
    return subtitle
        .split(/\s*·\s*/)
        .map((part) => BUG_PLATFORM_VALUE_LABELS[part.trim().toLowerCase()] ?? part)
        .join(' · ');
}

/** 兼容旧历史动作结果；新结果由 Orchestrator 直接生成平台中文字段文案。 */
export function localizeAgentBugActionText(text: string): string {
    return Object.entries(BUG_PLATFORM_VALUE_LABELS)
        .sort(([left], [right]) => right.length - left.length)
        .reduce(
            (localized, [value, label]) =>
                localized.replace(
                    new RegExp(
                        `((?:严重程度|严重级别|状态)[^。；\\n]{0,64})\\b${value}\\b`,
                        'gi',
                    ),
                    `$1${label}`,
                ),
            text,
        );
}
