/**
 * @file src/components/activity/ProjectProgressHealthStatus.tsx
 * @description 项目进展动态与概览共用的健康度展示。
 */

const PROGRESS_HEALTH_META: Record<string, { label: string; color: string }> = {
    normal: { label: '进展正常', color: '#2BC235' },
    at_risk: { label: '存在风险', color: '#FF9447' },
    off_track: { label: '进展偏离', color: '#F7594B' },
};

export function getProjectProgressHealthMeta(riskType?: string) {
    const normalized = riskType?.trim().toLowerCase() ?? '';
    return PROGRESS_HEALTH_META[normalized];
}

export function ProjectProgressHealthStatus({ riskType }: { riskType?: string }) {
    const meta = getProjectProgressHealthMeta(riskType);
    if (!meta) return null;
    return (
        <span className="inline-flex items-center gap-1 text-[14px] font-medium leading-[1.3]" style={{ color: meta.color }}>
            <span aria-hidden className="size-1 rounded-full" style={{ backgroundColor: meta.color }} />
            {meta.label}
        </span>
    );
}
