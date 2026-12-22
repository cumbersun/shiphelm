import {
    IconCalendar, IconCircle, IconCircleCheck, IconCircleDashed, IconCircleX,
    IconClock, IconCode, IconFlask, IconFlask2, IconPencil, IconRocket,
} from '@/ui/icons';

const STATUS_PRESENTATION = {
    pending: { Icon: IconCircle, color: 'var(--requirement-status-neutral)' },
    design: { Icon: IconPencil, color: 'var(--requirement-status-active)' },
    review: { Icon: IconClock, color: 'var(--requirement-status-waiting)' },
    scheduling: { Icon: IconCalendar, color: 'var(--requirement-status-waiting)' },
    development: { Icon: IconCode, color: 'var(--requirement-status-active)' },
    testing: { Icon: IconFlask, color: 'var(--requirement-status-active)' },
    preRelease: { Icon: IconFlask2, color: 'var(--requirement-status-active)' },
    release: { Icon: IconRocket, color: 'var(--requirement-status-active)' },
    completed: { Icon: IconCircleCheck, color: 'var(--requirement-status-completed)' },
    suspended: { Icon: IconClock, color: 'var(--color-text-text-warning)' },
    terminated: { Icon: IconCircleX, color: 'var(--requirement-status-neutral)' },
    inProgress: { Icon: IconCircleDashed, color: 'var(--requirement-status-active)' },
} as const;

type StatusKind = keyof typeof STATUS_PRESENTATION;

// Exact presentation aliases only: preserve custom labels and never infer completion
// from a stage name. Backend remains the source of lifecycle and stage semantics.
const STAGE_KINDS: Readonly<Record<string, StatusKind>> = {
    新建: 'pending', 待启动: 'pending', 需求新建: 'pending',
    设计中: 'design', 需求设计: 'design', UI设计: 'design', UI设计中: 'design',
    待评审: 'review', 需求外审: 'review',
    排期中: 'scheduling', 评估排期: 'scheduling',
    开发中: 'development', 需求开发: 'development', 开发联调: 'development',
    测试中: 'testing', 需求测试: 'testing', 测试验证: 'testing', 验证进行中: 'testing',
    预发测试中: 'preRelease', 预发验证: 'preRelease',
    发布中: 'release', 需求发布: 'release', 生产发布: 'release',
};

export function resolveRequirementStatusPresentation(status: string, label: string) {
    const lifecycle = status.trim();
    if (lifecycle === 'completed' || lifecycle === '已完成') {
        return { kind: 'completed' as const, label: '已完成' };
    }
    if (lifecycle === 'terminated' || lifecycle === '已终止') {
        return { kind: 'terminated' as const, label: '已终止' };
    }
    if (lifecycle === 'suspended' || lifecycle === '挂起') return { kind: 'suspended' as const, label: '挂起' };
    const displayLabel = label.trim() || '进行中';
    const kind = Object.prototype.hasOwnProperty.call(STAGE_KINDS, displayLabel) ? STAGE_KINDS[displayLabel] : 'inProgress';
    return { kind, label: displayLabel };
}

export function RequirementStatusIcon({ status, label = '' }: { status: string; label?: string }) {
    const { kind } = resolveRequirementStatusPresentation(status, label);
    const { Icon, color } = STATUS_PRESENTATION[kind];
    return <Icon size={16} stroke={1.5} style={{ color: kind === 'inProgress' && !['in_progress', '进行中'].includes(status.trim())
        ? 'var(--requirement-status-neutral)' : color }} aria-hidden />;
}
