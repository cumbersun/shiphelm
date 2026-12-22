import { appMessage } from '@/utils/appMessage';
import { Select as WorkflowSelect, Tooltip } from '@gate/gate-ui';
import { useWorkflowsQuery } from '../workflow/workflowApi';
import { useState, useRef, useLayoutEffect, useMemo, useEffect } from 'react';
import { Button, Checkbox, Input, Select, Tag, Switch, Modal } from 'antd';
import { PlusOutlined, DeleteOutlined, HolderOutlined, ArrowLeftOutlined, EyeOutlined, EditOutlined } from '@ant-design/icons';
import type { DefaultTaskRule, TemplateDetail, TemplateDevelopmentFlow, TemplateNodeSkill, PatchTemplatePayload } from '@/api/requirementTemplateApi';
import { usePatchTemplateMutation } from '@/api/requirementTemplateApi';
import { useGlobalSkillsQuery } from '@/api/spaceSkillApi';
import { useRolesQuery } from '@/api/rolesApi';
import { MindMapView } from '@/views/requirement-lifecycle/MindMapView';
import type { WorkflowCardState } from '@/types/requirementWorkflow';
import { showErrorToast } from '@/utils/errorToast';
import { buildRoleCatalogOptions } from '@/utils/roleCatalogOptions';
import { templateSkillOptions, templateSkillVisibilityLabel } from './templateSkillOptions';
import { EmptyState } from '@/ui/EmptyState';

// ─── Constants ──────────────────────────────────────────────────────────────────

const PHASE_CODE_OPTIONS = [
    { value: 'START', label: '启动' },
    { value: 'RESEARCH', label: '需求设计' },
    { value: 'REVIEW', label: '需求外审' },
    { value: 'SCHEDULING', label: '评估排期' },
    { value: 'IMPLEMENT', label: '开发联调' },
    { value: 'TEST', label: '测试验证' },
    { value: 'PRE_RELEASE', label: '预发验证' },
    { value: 'RELEASE', label: '生产发布' },
    { value: 'DESIGN', label: '设计（历史）' },
    { value: 'ACCEPTANCE', label: '验收（历史）' },
    { value: 'ASSESSMENT', label: '需求评估' },
    { value: 'LOCAL_REVIEW', label: '本地审核' },
];

const SERIES_OPTIONS = [
    { value: 'P', label: 'P系列卡片' },
    { value: 'D', label: 'D系列卡片' },
    { value: 'U', label: 'U系列卡片' },
    { value: 'V', label: 'V系列卡片' },
    { value: 'T', label: 'T系列卡片' },
    { value: 'M', label: 'M系列卡片' },
    { value: 'O', label: 'O系列卡片' },
];

const DEFAULT_ROLE_BY_SERIES: Record<string, string> = {
    P: 'PD',
    D: 'UI',
    U: 'UI',
    V: 'BE',
    T: 'QC',
    M: 'PM',
    O: 'OPS',
};

const STATUS_OPTIONS = [
    { value: 'DRAFT', label: '草稿' },
    { value: 'PUBLISHED', label: '已发布' },
    { value: 'ARCHIVED', label: '已归档' },
];


// ─── Editable types ─────────────────────────────────────────────────────────────

interface EditableNode {
    _key: string;
    nodeCode: string;
    title: string;
    statusText: string;
    description: string;
    series: string;
    category: string;
    roleId: string;
    roleKey: string;
    nodeType: string;
    canSkip: boolean;
    skipTaskGeneration: boolean;
    defaultTaskRules: DefaultTaskRule[] | null;
    promptTemplate: string;
    skills: TemplateNodeSkill[];
    applied: boolean;
    persisted: boolean;
}

interface EditablePhase {
    _key: string;
    phaseCode: string;
    phaseName: string;
    ownerRoleId: string;
    nodes: EditableNode[];
}

interface ValidationIssue {
    key: string;
    message: string;
    phaseKey?: string;
    nodeKey?: string;
}

interface EditorBasics {
    name: string;
    description: string;
    status: string;
    isDefault: boolean;
    developmentFlow?: TemplateDevelopmentFlow;
}

interface EditorSnapshot {
    basic: EditorBasics;
    phases: Array<{
        key: string;
        code: string;
        name: string;
        order: number;
        nodes: Array<{
            key: string;
            code: string;
            title: string;
            statusText: string;
            description: string;
            series: string;
            category: string;
            roleKey: string;
            canSkip: boolean;
            skipTaskGeneration: boolean;
    defaultTaskRules: DefaultTaskRule[] | null;
            applied: boolean;
            order: number;
            skills: string[];
        }>;
    }>;
}

// ─── Helpers ────────────────────────────────────────────────────────────────────

let _uid = 0;
const uid = () => `k${++_uid}`;

function textValue(value: unknown): string {
    return typeof value === 'string' ? value : '';
}

function trimmedText(value: unknown): string {
    return textValue(value).trim();
}

function buildNodeCode(phaseCode: string, index: number): string {
    return `${phaseCode.toLowerCase()}_${index + 1}`.slice(0, 16);
}

function nextAvailablePhaseCode(phases: EditablePhase[]): string {
    const used = new Set(phases.map((phase) => phase.phaseCode));
    return PHASE_CODE_OPTIONS.find((option) => !used.has(option.value))?.value ?? '';
}

function phaseNameFromCode(phaseCode: string): string {
    return PHASE_CODE_OPTIONS.find((option) => option.value === phaseCode)?.label ?? '新阶段';
}

function normalizeCardRoleCategory(roleKey: unknown, series: string): string {
    const normalized = roleKeysToCategory(normalizeRoleKeys(roleKey));
    if (normalized === 'DESIGN') return 'UI';
    return normalized || DEFAULT_ROLE_BY_SERIES[series] || 'PD';
}

function normalizeRoleKeys(value: unknown): string[] {
    const raw = Array.isArray(value) ? value : textValue(value).split(',');
    const result: string[] = [];
    raw.forEach((item) => {
        const normalized = textValue(item).trim().toUpperCase();
        if (!normalized) return;
        if (!result.includes(normalized)) result.push(normalized);
    });
    return result;
}

function roleKeysToCategory(roleKeys: string[]): string {
    return roleKeys.join(',');
}

function firstRoleKey(value: unknown): string {
    return normalizeRoleKeys(value)[0] ?? '';
}

function fromTemplate(template: TemplateDetail): EditablePhase[] {
    return [...template.phases]
        .sort((a, b) => a.phaseOrder - b.phaseOrder)
        .map((phase) => ({
            _key: phase.id,
            phaseCode: textValue(phase.phaseCode),
            phaseName: textValue(phase.phaseName),
            ownerRoleId: textValue(phase.ownerRoleId),
            nodes: [...(phase.nodes ?? [])]
                .sort((a, b) => a.sortOrder - b.sortOrder)
                .map((node) => ({
                    _key: node.id,
                    nodeCode: textValue(node.nodeCode),
                    title: textValue(node.title),
                    statusText: textValue(node.statusText),
                    description: textValue(node.description),
                    series: textValue(node.series),
                    category: normalizeCardRoleCategory(node.category || node.roleKey || '', node.series),
                    roleId: textValue(node.roleId),
                    roleKey: firstRoleKey(node.roleKey || node.category || '') || firstRoleKey(DEFAULT_ROLE_BY_SERIES[node.series]) || 'PD',
                    nodeType: textValue(node.nodeType) || 'WORKFLOW_CARD',
                    canSkip: node.canSkip,
                    skipTaskGeneration: node.skipTaskGeneration ?? false,
                    defaultTaskRules: node.defaultTaskRules?.map((rule) => ({ ...rule, taskSubType: rule.taskKind === 'operation' ? (rule.taskSubType ?? 'default') : null })) ?? null,
                    promptTemplate: textValue(node.promptTemplate),
                    skills: node.skills ?? [],
                    applied: true,
                    persisted: true,
                })),
        }));
}

function toPayload(basic: EditorBasics, phases: EditablePhase[]): PatchTemplatePayload {
    return {
        name: basic.name,
        description: basic.description,
        status: basic.status,
        isDefault: basic.status === 'PUBLISHED' && basic.isDefault,
        developmentFlow: basic.developmentFlow,
        phases: phases.map((phase, pi) => ({
            phaseCode: phase.phaseCode,
            phaseName: phase.phaseName,
            phaseOrder: pi + 1,
            ownerRoleId: phase.ownerRoleId,
            nodes: phase.nodes.filter((node) => node.applied).map((node, ni) => ({
                nodeCode: node.nodeCode || buildNodeCode(phase.phaseCode, ni),
                title: node.title,
                statusText: node.statusText,
                description: node.description,
                series: node.series,
                category: normalizeCardRoleCategory(node.category || node.roleKey, node.series),
                roleId: node.roleId || '',
                roleKey: firstRoleKey(node.roleKey || node.category) || firstRoleKey(DEFAULT_ROLE_BY_SERIES[node.series]) || 'PD',
                nodeType: node.nodeType || 'WORKFLOW_CARD',
                sortOrder: ni + 1,
                canSkip: node.canSkip,
                skipTaskGeneration: node.skipTaskGeneration,
                defaultTaskRules: node.defaultTaskRules?.map((rule) => ({ ...rule, taskSubType: rule.taskKind === 'operation' ? (rule.taskSubType ?? 'default') : null })) ?? null,
                promptTemplate: node.promptTemplate,
                skills: (node.skills ?? []).map((s, si) => ({
                    skillId: s.skillId,
                    sortOrder: si + 1,
                    isDefault: s.isDefault,
                })),
            })),
        })),
    };
}

function snapshotEditorState(basic: EditorBasics, phases: EditablePhase[]): EditorSnapshot {
    return {
        basic: {
            name: trimmedText(basic.name),
            description: trimmedText(basic.description),
            status: textValue(basic.status),
            isDefault: basic.isDefault,
            developmentFlow: basic.developmentFlow,
        },
        phases: phases.map((phase, phaseIndex) => ({
            key: phase._key,
            code: textValue(phase.phaseCode),
            name: trimmedText(phase.phaseName),
            order: phaseIndex + 1,
            nodes: phase.nodes.map((node, nodeIndex) => ({
                key: node._key,
                code: textValue(node.nodeCode),
                title: trimmedText(node.title),
                statusText: trimmedText(node.statusText),
                description: trimmedText(node.description),
                series: textValue(node.series),
                category: textValue(node.category),
                roleKey: textValue(node.roleKey),
                canSkip: node.canSkip,
                skipTaskGeneration: node.skipTaskGeneration,
                defaultTaskRules: node.defaultTaskRules,
                applied: node.applied,
                order: nodeIndex + 1,
                skills: [...(node.skills ?? [])]
                    .sort((a, b) => a.sortOrder - b.sortOrder)
                    .map((skill) => `${skill.skillId}:${skill.isDefault ? '1' : '0'}`),
            })),
        })),
    };
}

function serializeEditorState(basic: EditorBasics, phases: EditablePhase[]): string {
    return JSON.stringify(snapshotEditorState(basic, phases));
}

function collectValidationIssues(basic: EditorBasics, phases: EditablePhase[]): ValidationIssue[] {
    const issues: ValidationIssue[] = [];
    if (!trimmedText(basic.name)) {
        issues.push({ key: 'basic.name', message: '请填写模板名称' });
    }
    if (basic.developmentFlow?.enabled && !basic.developmentFlow.phaseCodes.length) {
        issues.push({ key: 'basic.developmentFlow', message: '请至少选择一个研发阶段' });
    }
    phases.forEach((phase) => {
        if (!trimmedText(phase.phaseName)) {
            issues.push({ key: `${phase._key}.name`, phaseKey: phase._key, message: '请填写阶段名称' });
        }
        if (!phase.phaseCode) {
            issues.push({ key: `${phase._key}.code`, phaseKey: phase._key, message: '请选择阶段类型' });
        }
        phase.nodes.forEach((node) => {
            if (!node.applied) return;
            if (!phase.phaseCode || !trimmedText(phase.phaseName)) {
                issues.push({ key: `${node._key}.phase`, phaseKey: phase._key, nodeKey: node._key, message: '请选择卡片所属阶段' });
            }
            if (!trimmedText(node.title)) {
                issues.push({ key: `${node._key}.title`, phaseKey: phase._key, nodeKey: node._key, message: '请填写卡片名称' });
            }
            if ([...trimmedText(node.title)].length > 20) {
                issues.push({ key: `${node._key}.titleLength`, phaseKey: phase._key, nodeKey: node._key, message: '卡片名称不能超过20个字符' });
            }
            (node.defaultTaskRules ?? []).forEach((rule, index) => {
                if (!rule.title.trim() || !rule.roleId || !['delivery', 'operation'].includes(rule.taskKind)
                    || (rule.taskKind === 'operation' && !['default', 'review', 'release'].includes(rule.taskSubType ?? 'default'))) {
                    issues.push({ key: `${node._key}.rule.${index}`, phaseKey: phase._key, nodeKey: node._key, message: '请补全默认任务的名称、角色和类型' });
                }
            });
            if (!node.series) {
                issues.push({ key: `${node._key}.series`, phaseKey: phase._key, nodeKey: node._key, message: '请选择卡片类型' });
            }
            if (normalizeRoleKeys(node.category).length === 0) {
                issues.push({ key: `${node._key}.role`, phaseKey: phase._key, nodeKey: node._key, message: '请选择卡片责任人' });
            }
        });
    });
    const phaseCodeCounts = new Map<string, number>();
    phases.forEach((phase) => {
        if (!phase.phaseCode) return;
        phaseCodeCounts.set(phase.phaseCode, (phaseCodeCounts.get(phase.phaseCode) ?? 0) + 1);
    });
    phases.forEach((phase) => {
        if (phase.phaseCode && (phaseCodeCounts.get(phase.phaseCode) ?? 0) > 1) {
            issues.push({ key: `${phase._key}.duplicateCode`, phaseKey: phase._key, message: '阶段类型不能重复，请调整阶段类型' });
        }
    });
    return issues;
}

function buildChangeSummary(before: EditorSnapshot, after: EditorSnapshot): string[] {
    const changes: string[] = [];
    if (before.basic.isDefault !== after.basic.isDefault) changes.push(after.basic.isDefault ? '设为默认模板' : '取消默认模板');
    if (before.basic.name !== after.basic.name) changes.push(`模板名称：${before.basic.name || '空'} → ${after.basic.name || '空'}`);
    if (before.basic.status !== after.basic.status) changes.push(`模板状态：${before.basic.status} → ${after.basic.status}`);
    if (before.basic.description !== after.basic.description) changes.push('模板描述已修改');
    if (Boolean(before.basic.developmentFlow?.enabled) !== Boolean(after.basic.developmentFlow?.enabled)) {
        changes.push(after.basic.developmentFlow?.enabled ? '允许跳过研发流程' : '关闭研发流程跳过');
    }
    if (after.basic.developmentFlow?.enabled && Boolean(before.basic.developmentFlow?.defaultSkipped) !== Boolean(after.basic.developmentFlow.defaultSkipped)) {
        changes.push(after.basic.developmentFlow.defaultSkipped ? '新建需求默认跳过研发流程' : '新建需求默认开启研发流程');
    }
    if (JSON.stringify(before.basic.developmentFlow?.phaseCodes ?? []) !== JSON.stringify(after.basic.developmentFlow?.phaseCodes ?? [])) {
        const selectedPhases = after.phases.filter((phase) => after.basic.developmentFlow?.phaseCodes.includes(phase.code));
        changes.push(`研发阶段调整为：${selectedPhases.map((phase) => phase.name).join('、') || '未选择'}`);
    }

    const beforePhaseMap = new Map(before.phases.map((phase) => [phase.key, phase]));
    const afterPhaseMap = new Map(after.phases.map((phase) => [phase.key, phase]));
    after.phases.forEach((phase) => {
        const prev = beforePhaseMap.get(phase.key);
        if (!prev) {
            changes.push(`新增阶段：${phase.name}`);
            return;
        }
        if (prev.name !== phase.name) changes.push(`阶段改名：${prev.name} → ${phase.name}`);
        if (prev.code !== phase.code) changes.push(`阶段类型调整：${phase.name}`);
        if (prev.order !== phase.order) changes.push(`阶段顺序调整：${phase.name} #${prev.order} → #${phase.order}`);
    });
    before.phases.forEach((phase) => {
        if (!afterPhaseMap.has(phase.key)) changes.push(`删除阶段：${phase.name}`);
    });

    const beforeNodeMap = new Map(before.phases.flatMap((phase) => phase.nodes.map((node) => [node.key, { ...node, phaseName: phase.name }])));
    const afterNodeMap = new Map(after.phases.flatMap((phase) => phase.nodes.map((node) => [node.key, { ...node, phaseName: phase.name }])));
    afterNodeMap.forEach((node, key) => {
        const prev = beforeNodeMap.get(key);
        if (!prev) {
            changes.push(`${node.applied ? '新增并应用' : '新增未应用'}卡片：${node.title}`);
            return;
        }
        if (prev.applied !== node.applied) changes.push(`${node.applied ? '应用' : '停用'}卡片：${node.title || prev.title}`);
        if (prev.title !== node.title) changes.push(`卡片改名：${prev.title} → ${node.title}`);
        if (prev.statusText !== node.statusText) changes.push(`需求状态调整：${node.title}`);
        if (prev.phaseName !== node.phaseName) changes.push(`卡片移动阶段：${node.title} → ${node.phaseName}`);
        if (prev.order !== node.order) changes.push(`卡片顺序调整：${node.title} #${prev.order} → #${node.order}`);
        if (prev.series !== node.series || prev.category !== node.category) changes.push(`卡片类型/责任人调整：${node.title}`);
        if (JSON.stringify(prev.defaultTaskRules) !== JSON.stringify(node.defaultTaskRules)) changes.push(`默认任务定义调整：${node.title}`);
        if (prev.canSkip !== node.canSkip) changes.push(`跳过规则调整：${node.title}`);
        if (prev.skipTaskGeneration !== node.skipTaskGeneration) changes.push(`默认任务生成调整：${node.title} → ${node.skipTaskGeneration ? '跳过' : '生成'}`);
        if (prev.description !== node.description) changes.push(`卡片说明已修改：${node.title}`);
        if (prev.skills.join('|') !== node.skills.join('|')) changes.push(`Skills 已调整：${node.title}`);
    });
    beforeNodeMap.forEach((node, key) => {
        if (!afterNodeMap.has(key)) changes.push(`删除未生效卡片：${node.title}`);
    });
    return changes;
}

function previewWithDevelopmentSkipped(phases: EditablePhase[], phaseCodes: string[]) {
    const first = phases.find((phase) => phaseCodes.includes(phase.phaseCode) && phase.nodes.some((node) => node.applied));
    return phases.flatMap((phase) => {
        if (!phaseCodes.includes(phase.phaseCode)) return [phase];
        const nodes = phase.nodes.filter((node) => node.applied);
        const retained = nodes.filter((node) => node.skipTaskGeneration);
        if (phase === first) {
            const anchor = nodes[0];
            retained.splice(anchor.skipTaskGeneration ? 1 : 0, 0, { ...anchor, _key: 'manual-followup', title: '进行中', statusText: '进行中', series: 'M' });
        }
        return retained.length ? [{ ...phase, nodes: retained }] : [];
    });
}

function buildPreviewData(phases: EditablePhase[]) {
    const phaseEntries: Array<[string, { title: string; phaseOrder: number; cards: { id: string; title: string; series?: string; statusText?: string }[] }]> =
        phases.map((phase, pi) => [
            phase.phaseCode + '_' + pi,
            {
                title: phase.phaseName,
                phaseOrder: pi + 1,
                cards: phase.nodes.filter((node) => node.applied).map((node, ni) => ({
                    id: node._key + '_' + ni,
                    title: node.title,
                    series: node.series,
                    statusText: node.statusText,
                })),
            },
        ]);

    const cardStates: Record<string, WorkflowCardState> = {};
    phases.forEach((phase, pi) => {
        phase.nodes.filter((node) => node.applied).forEach((node, ni) => {
            cardStates[node._key + '_' + ni] = {
                status: 'active',
                statusText: node.statusText,
                title: node.title,
                series: node.series as WorkflowCardState['series'],
                phaseCode: phase.phaseCode,
                phaseName: phase.phaseName,
                phaseOrder: pi + 1,
                sortOrder: ni + 1,
            };
        });
    });

    return { phases: phaseEntries, cardStates };
}

// ─── Scaled preview ─────────────────────────────────────────────────────────────

function ScaledPreview({ phases }: { phases: EditablePhase[] }) {
    const containerRef = useRef<HTMLDivElement>(null);
    const [contentScale, setContentScale] = useState(1);
    const { phases: previewPhases, cardStates } = buildPreviewData(phases);

    useLayoutEffect(() => {
        setContentScale(1);
        const frame = requestAnimationFrame(() => {
            if (!containerRef.current) return;
            const el = containerRef.current.querySelector('.min-w-max') as HTMLElement | null;
            if (!el) return;
            const nw = el.offsetWidth;
            const available = containerRef.current.clientWidth - 40;
            setContentScale(nw > available ? available / nw : 1);
        });
        return () => cancelAnimationFrame(frame);
    }, [phases]);

    return (
        <div ref={containerRef} className="w-full px-2">
            <MindMapView phases={previewPhases} cardStates={cardStates} noBorder contentScale={contentScale} />
        </div>
    );
}

// ─── Drag list hook ──────────────────────────────────────────────────────────────

function useDragSort<T>(
    items: T[],
    onReorder: (items: T[]) => void,
) {
    const dragIdx = useRef(-1);
    const [overIdx, setOverIdx] = useState(-1);

    function dragProps(idx: number) {
        return {
            draggable: true as const,
            onDragStart: () => { dragIdx.current = idx; },
            onDragOver: (e: React.DragEvent) => { e.preventDefault(); setOverIdx(idx); },
            onDragLeave: () => setOverIdx(-1),
            onDrop: (e: React.DragEvent) => {
                e.preventDefault();
                setOverIdx(-1);
                const from = dragIdx.current;
                if (from === idx) return;
                const next = [...items];
                const [moved] = next.splice(from, 1);
                next.splice(idx, 0, moved);
                onReorder(next);
                dragIdx.current = -1;
            },
            style: {
                opacity: dragIdx.current === idx && overIdx !== -1 ? 0.4 : 1,
                boxShadow: overIdx === idx && dragIdx.current !== idx ? '0 -2px 0 var(--app-accent)' : undefined,
            } as React.CSSProperties,
        };
    }

    return dragProps;
}

// ─── Phase list item ─────────────────────────────────────────────────────────────

interface PhaseListItemProps {
    phase: EditablePhase;
    idx: number;
    isSelected: boolean;
    hasIssue: boolean;
    inDevelopmentFlow: boolean;
    dragProps: Record<string, unknown>;
    onSelect: () => void;
    onUpdate: (patch: Partial<EditablePhase>) => void;
    onDelete: () => void;
}

function PhaseListItem({ phase, idx, isSelected, hasIssue, inDevelopmentFlow, dragProps, onSelect, onUpdate, onDelete }: PhaseListItemProps) {
    const [editingField, setEditingField] = useState<'name' | 'code' | null>(null);
    const appliedCount = phase.nodes.filter(n => n.applied).length;
    const totalCount = phase.nodes.length;

    return (
        <div
            {...dragProps as any}
            onClick={() => { setEditingField(null); onSelect(); }}
            className={`group flex cursor-pointer flex-col gap-1.5 rounded-xl border border-solid px-3 py-2.5 shadow-sm transition-all ${
                isSelected
                    ? 'border-[var(--app-accent)] bg-[var(--app-accent-soft)]'
                    : hasIssue
                        ? 'border-[var(--app-danger)] bg-[color-mix(in_srgb,var(--app-danger)_6%,var(--app-surface))]'
                        : 'border-[var(--app-border)] bg-[var(--app-surface)] hover:border-[var(--app-accent-soft)] hover:bg-[var(--app-surface-alt)] hover:shadow-md'
            }`}
        >
            {/* 标题行：拖拽点 | 序号 | 名称（可编辑）| 问题标记 | 删除 */}
            <div className="flex items-center gap-2">
                <HolderOutlined className="shrink-0 cursor-grab text-[var(--app-text-muted)] opacity-0 group-hover:opacity-100" />
                <span className={`inline-flex h-[18px] min-w-[18px] shrink-0 items-center justify-center rounded-full px-1 text-[10px] font-bold ${isSelected ? 'bg-[var(--app-accent)] text-white' : 'bg-[var(--app-accent-soft)] text-[var(--app-accent)]'}`}>
                    {idx + 1}
                </span>
                {editingField === 'name' ? (
                    <Input
                        size="small"
                        autoFocus
                        defaultValue={phase.phaseName}
                        className="!h-5 min-w-0 flex-1 !text-[12px]"
                        onClick={(e) => e.stopPropagation()}
                        onBlur={(e) => { onUpdate({ phaseName: e.target.value }); setEditingField(null); }}
                        onKeyDown={(e) => {
                            if (e.key === 'Enter') e.currentTarget.blur();
                            if (e.key === 'Escape') setEditingField(null);
                        }}
                    />
                ) : (
                    <span
                        className={`truncate text-[12px] font-semibold ${isSelected ? 'text-[var(--app-accent)]' : 'text-[var(--app-text)]'} hover:underline`}
                        title="点击编辑名称"
                        onClick={(e) => { e.stopPropagation(); setEditingField('name'); }}
                    >
                        {phase.phaseName || '未命名阶段'}
                    </span>
                )}
                {hasIssue && <Tag color="red" className="!m-0 !shrink-0 !px-1 !py-0 !text-[10px] !leading-[16px]">需修正</Tag>}
                <Button
                    type="text"
                    size="small"
                    danger
                    disabled={phase.nodes.some((n) => n.persisted)}
                    title={phase.nodes.some((n) => n.persisted) ? '阶段内存在已生效卡片，暂不允许删除' : '删除阶段'}
                    icon={<DeleteOutlined />}
                    onClick={(e) => { e.stopPropagation(); onDelete(); }}
                    className="!ml-auto !h-5 !w-5 !shrink-0 !p-0 opacity-0 group-hover:opacity-100"
                />
            </div>
            {/* 元信息行：标签（可编辑）| 卡片数 */}
            <div className="flex items-center gap-2">
                <HolderOutlined className="shrink-0 opacity-0" aria-hidden />
                {editingField === 'code' ? (
                    <Select
                        size="small"
                        autoFocus
                        open
                        defaultValue={phase.phaseCode}
                        options={PHASE_CODE_OPTIONS}
                        className="!text-[10px]"
                        style={{ minWidth: 90 }}
                        onClick={(e) => e.stopPropagation()}
                        onChange={(value) => { onUpdate({ phaseCode: value }); setEditingField(null); }}
                        onBlur={() => setEditingField(null)}
                    />
                ) : (
                    <Tag
                        className={`!m-0 !cursor-pointer !px-1 !py-0 !text-[10px] !leading-[16px] group-hover:!bg-white/90 hover:opacity-80 ${isSelected ? '!bg-white/90' : ''}`}
                        title="点击切换类型"
                        onClick={(e) => { e.stopPropagation(); setEditingField('code'); }}
                    >
                        {PHASE_CODE_OPTIONS.find((item) => item.value === phase.phaseCode)?.label ?? phase.phaseCode}
                    </Tag>
                )}
                {inDevelopmentFlow && <Tag color="blue" className="!m-0 !px-1 !text-[10px]">研发流程</Tag>}
                <span className="ml-auto text-[10px]">
                    <span className={appliedCount === totalCount && totalCount > 0 ? 'font-medium text-[var(--app-accent)]' : 'text-[var(--app-text)]'}>{appliedCount}</span>
                    <span className="text-[var(--app-text-muted)]">/{totalCount} 卡片</span>
                </span>
            </div>
        </div>
    );
}

// ─── Column header ───────────────────────────────────────────────────────────────

function ColHeader({ title, onAdd }: { title: string; onAdd?: () => void }) {
    return (
        <div className="flex items-center justify-between pb-2 mb-2 border-b [border-bottom-style:solid] [border-bottom-color:var(--app-border)]">
            <span className="text-[12px] font-semibold text-[var(--app-text-muted)] uppercase tracking-wide">{title}</span>
            {onAdd && (
                <Button type="text" size="small" icon={<PlusOutlined />} onClick={onAdd} className="!h-5 !w-5 !p-0" />
            )}
        </div>
    );
}

// ─── Main editor ────────────────────────────────────────────────────────────────

export interface TemplateEditorViewProps {
    template: TemplateDetail;
    onBack: () => void;
}

export function TemplateEditorView({ template, onBack }: TemplateEditorViewProps) {
    const workflowOptions = useWorkflowsQuery();
    const initialPhases = useMemo(() => fromTemplate(template), [template]);
    const [view, setView] = useState<'edit' | 'preview'>('edit');
    const [basic, setBasic] = useState<EditorBasics>(() => ({
        name: template.name,
        description: template.description ?? '',
        status: template.status,
        isDefault: template.isDefault ?? false,
        developmentFlow: template.developmentFlow,
    }));
    const [selectingDevelopmentPhases, setSelectingDevelopmentPhases] = useState(false);
    const [phases, setPhases] = useState<EditablePhase[]>(() => initialPhases);
    const [selectedPhaseIdx, setSelectedPhaseIdx] = useState<number | null>(phases.length > 0 ? 0 : null);
    const [selectedNodeIdx, setSelectedNodeIdx] = useState<number | null>(null);
    const { mutate: patch, isPending } = usePatchTemplateMutation();
    const { data: skillsData, isLoading: isSkillsLoading } = useGlobalSkillsQuery();
    const {
        data: rolesCatalog = [],
        isLoading: isRolesLoading,
        isError: isRolesError,
    } = useRolesQuery();
    const roleOptions = useMemo(() => buildRoleCatalogOptions(rolesCatalog), [rolesCatalog]);
    const savedSnapshotRef = useRef(serializeEditorState(basic, initialPhases));

    const developmentFlow = basic.developmentFlow;
    const developmentPhases = phases.filter((phase) => developmentFlow?.phaseCodes.includes(phase.phaseCode));
    const selectedPhase = selectedPhaseIdx !== null ? phases[selectedPhaseIdx] : null;
    const selectedNode = selectedPhase && selectedNodeIdx !== null ? selectedPhase.nodes[selectedNodeIdx] : null;
    const currentSnapshot = useMemo(() => serializeEditorState(basic, phases), [basic, phases]);
    const hasUnsavedChanges = currentSnapshot !== savedSnapshotRef.current;
    const validationIssues = useMemo(() => collectValidationIssues(basic, phases), [basic, phases]);
    const phaseIssueKeys = useMemo(() => new Set(validationIssues.map((issue) => issue.phaseKey).filter(Boolean)), [validationIssues]);
    const nodeIssueKeys = useMemo(() => new Set(validationIssues.map((issue) => issue.nodeKey).filter(Boolean)), [validationIssues]);
    const selectedNodeHasIssue = selectedNode ? nodeIssueKeys.has(selectedNode._key) : false;

    useEffect(() => {
        const handleBeforeUnload = (event: BeforeUnloadEvent) => {
            if (!hasUnsavedChanges) return;
            event.preventDefault();
            event.returnValue = '';
        };
        window.addEventListener('beforeunload', handleBeforeUnload);
        return () => window.removeEventListener('beforeunload', handleBeforeUnload);
    }, [hasUnsavedChanges]);

    // ── Phase operations ───────────────────────────────────────────────────────

    const phaseDragProps = useDragSort(phases, (next) => {
        setPhases(next);
        if (selectedPhaseIdx !== null) {
            // Find the previously selected phase by key and update index
            const key = phases[selectedPhaseIdx]?._key;
            const newIdx = next.findIndex((p) => p._key === key);
            setSelectedPhaseIdx(newIdx >= 0 ? newIdx : null);
        }
    });

    const addPhase = () => {
        const phaseCode = nextAvailablePhaseCode(phases);
        if (!phaseCode) { appMessage.warning('所有阶段类型均已使用'); return; }
        const next: EditablePhase = {
            _key: uid(),
            phaseCode,
            phaseName: phaseNameFromCode(phaseCode),
            ownerRoleId: '',
            nodes: [],
        };
        setPhases((prev) => [...prev, next]);
        setSelectedPhaseIdx(phases.length);
        setSelectedNodeIdx(null);
    };

    const removePhase = (idx: number) => {
        if (phases[idx]?.nodes.some((node) => node.persisted)) {
            appMessage.warning('阶段内存在已生效卡片，暂不允许删除');
            return;
        }
        setPhases((prev) => prev.filter((_, i) => i !== idx));
        const code = phases[idx]?.phaseCode;
        if (code && developmentFlow?.phaseCodes.includes(code)) {
            setBasic((prev) => ({ ...prev, developmentFlow: { ...developmentFlow, phaseCodes: developmentFlow.phaseCodes.filter((value) => value !== code) } }));
        }
        setSelectedPhaseIdx((prev) => {
            if (prev === null) return null;
            if (prev === idx) return null;
            return prev > idx ? prev - 1 : prev;
        });
        setSelectedNodeIdx(null);
    };

    const updatePhase = (idx: number, patch: Partial<EditablePhase>) => {
        setPhases((prev) => prev.map((p, i) => (i === idx ? { ...p, ...patch } : p)));
        const nextCode = patch.phaseCode;
        const currentCode = phases[idx]?.phaseCode;
        if (nextCode && currentCode && developmentFlow?.phaseCodes.includes(currentCode)) {
            const phaseCodes = [...new Set(developmentFlow.phaseCodes.map((code) => code === currentCode ? nextCode : code))];
            setBasic((prev) => ({ ...prev, developmentFlow: { ...developmentFlow, phaseCodes } }));
        }
    };


    // ── Node operations ────────────────────────────────────────────────────────

    const nodeDragProps = useDragSort(
        selectedPhase?.nodes ?? [],
        (next) => {
            if (selectedPhaseIdx === null) return;
            setPhases((prev) =>
                prev.map((p, i) => (i === selectedPhaseIdx ? { ...p, nodes: next } : p)),
            );
            if (selectedNodeIdx !== null) {
                const key = selectedPhase?.nodes[selectedNodeIdx]?._key;
                const newIdx = next.findIndex((n) => n._key === key);
                setSelectedNodeIdx(newIdx >= 0 ? newIdx : null);
            }
        },
    );

    const addNode = () => {
        if (selectedPhaseIdx === null) return;
        const phase = phases[selectedPhaseIdx];
        if (phase.nodes.length > 0) { appMessage.warning('每个阶段只能添加一个主流程节点'); return; }
        const next: EditableNode = {
            _key: uid(),
            nodeCode: buildNodeCode(phase.phaseCode, phase.nodes.length),
            title: '新节点',
            statusText: '',
            description: '',
            series: 'P',
            category: 'PD',
            roleId: '',
            roleKey: 'PD',
            nodeType: 'WORKFLOW_CARD',
            canSkip: true,
            skipTaskGeneration: false,
            defaultTaskRules: [],
            promptTemplate: '',
            skills: [],
            applied: false,
            persisted: false,
        };
        setPhases((prev) =>
            prev.map((p, i) =>
                i === selectedPhaseIdx ? { ...p, nodes: [...p.nodes, next] } : p,
            ),
        );
        setSelectedNodeIdx(phase.nodes.length);
    };

    const removeNode = (nodeIdx: number) => {
        if (selectedPhaseIdx === null) return;
        if (phases[selectedPhaseIdx]?.nodes[nodeIdx]?.persisted) {
            appMessage.warning('已生效的卡片暂不允许删除');
            return;
        }
        setPhases((prev) =>
            prev.map((p, i) =>
                i === selectedPhaseIdx
                    ? { ...p, nodes: p.nodes.filter((_, ni) => ni !== nodeIdx) }
                    : p,
            ),
        );
        setSelectedNodeIdx((prev) => {
            if (prev === null) return null;
            if (prev === nodeIdx) return null;
            return prev > nodeIdx ? prev - 1 : prev;
        });
    };

    const updateNode = (nodeIdx: number, patch: Partial<EditableNode>) => {
        if (selectedPhaseIdx === null) return;
        setPhases((prev) =>
            prev.map((p, pi) =>
                pi === selectedPhaseIdx
                    ? {
                          ...p,
                          nodes: p.nodes.map((n, ni) =>
                              ni === nodeIdx ? { ...n, ...patch } : n,
                          ),
                      }
                    : p,
            ),
        );
    };

    const updateSelectedNode = (patch: Partial<EditableNode>) => {
        if (selectedNodeIdx === null) return;
        updateNode(selectedNodeIdx, patch);
    };

    const moveSelectedNodeToPhase = (nextPhaseIdx: number) => {
        if (selectedPhaseIdx === null || selectedNodeIdx === null || nextPhaseIdx === selectedPhaseIdx) return;
        const currentNode = phases[selectedPhaseIdx]?.nodes[selectedNodeIdx];
        if (!currentNode || !phases[nextPhaseIdx]) return;
        if (phases[nextPhaseIdx].nodes.length > 0) { appMessage.warning('目标阶段已有主流程节点'); return; }
        setPhases((prev) => prev.map((phase, phaseIdx) => {
            if (phaseIdx === selectedPhaseIdx) {
                return { ...phase, nodes: phase.nodes.filter((_, nodeIdx) => nodeIdx !== selectedNodeIdx) };
            }
            if (phaseIdx === nextPhaseIdx) {
                return { ...phase, nodes: [...phase.nodes, currentNode] };
            }
            return phase;
        }));
        setSelectedPhaseIdx(nextPhaseIdx);
        setSelectedNodeIdx(phases[nextPhaseIdx].nodes.length);
    };

    const updateTaskRule = (index: number, patch: Partial<DefaultTaskRule>) => {
        if (!selectedNode) return;
        updateSelectedNode({ defaultTaskRules: (selectedNode.defaultTaskRules ?? []).map((rule, i) => i === index ? { ...rule, ...patch } : rule) });
    };
    const moveTaskRule = (index: number, offset: number) => {
        const rules = [...(selectedNode?.defaultTaskRules ?? [])];
        const target = index + offset;
        if (target < 0 || target >= rules.length) return;
        [rules[index], rules[target]] = [rules[target], rules[index]];
        updateSelectedNode({ defaultTaskRules: rules });
    };

    const updateSelectedNodeSkills = (updater: (skills: TemplateNodeSkill[]) => TemplateNodeSkill[]) => {
        if (selectedPhaseIdx === null || selectedNodeIdx === null) return;
        setPhases((prev) =>
            prev.map((phase, phaseIdx) => {
                if (phaseIdx !== selectedPhaseIdx) return phase;
                return {
                    ...phase,
                    nodes: phase.nodes.map((node, nodeIdx) =>
                        nodeIdx === selectedNodeIdx ? { ...node, skills: updater(node.skills ?? []) } : node,
                    ),
                };
            }),
        );
    };

    const availableSkills = useMemo(
        () => templateSkillOptions(skillsData?.list),
        [skillsData?.list],
    );

    const availableSkillById = useMemo(
        () => new Map(availableSkills.map((skill) => [skill.id, skill])),
        [availableSkills],
    );

    const selectedAvailableNodeSkills = useMemo(
        () => [...(selectedNode?.skills ?? [])].filter((skill) => availableSkillById.has(skill.skillId)),
        [availableSkillById, selectedNode?.skills],
    );

    const addSkillToSelectedNode = (skillId: string) => {
        const skill = availableSkillById.get(skillId);
        if (!skill) return;
        updateSelectedNodeSkills((current) => {
            if (current.some((item) => item.skillId === skill.id)) return current;
            return [
                ...current,
                {
                    id: `new_${skill.id}`,
                    skillId: skill.id,
                    skillKey: skill.skillKey,
                    name: skill.displayName || skill.name || skill.skillKey,
                    sortOrder: current.length + 1,
                    isDefault: current.length === 0,
                    visibility: skill.visibility,
                },
            ];
        });
    };

    const removeSkillFromSelectedNode = (skillId: string) => {
        updateSelectedNodeSkills((current) => {
            const next = current.filter((item) => item.skillId !== skillId);
            return next.map((item, index) => ({
                ...item,
                sortOrder: index + 1,
                isDefault: next.some((skill) => skill.isDefault) ? item.isDefault : index === 0,
            }));
        });
    };

    const setDefaultSkillForSelectedNode = (skillId: string) => {
        updateSelectedNodeSkills((current) =>
            current.map((item, index) => ({ ...item, sortOrder: index + 1, isDefault: item.skillId === skillId })),
        );
    };

    const handleBack = () => {
        if (!hasUnsavedChanges) {
            onBack();
            return;
        }
        Modal.confirm({
            title: '有未保存的模板配置',
            content: '离开后当前修改不会保存，确认返回吗？',
            okText: '确认返回',
            cancelText: '继续编辑',
            onOk: onBack,
        });
    };

    const submitSave = () => {
        patch(
            { id: template.id, payload: toPayload(basic, phases) },
            {
                onSuccess: () => {
                    savedSnapshotRef.current = serializeEditorState(basic, phases);
                    appMessage.success('保存成功');
                },
                onError: (err: Error) => showErrorToast(err, '保存失败'),
            },
        );
    };

    // ── Save ──────────────────────────────────────────────────────────────────

    const handleSave = () => {
        if (basic.status === 'PUBLISHED') {
            if (phases.length === 0) {
                appMessage.warning('发布前请至少配置一个阶段');
                return;
            }
            const emptyPhase = phases.find((p) => p.nodes.filter((n) => n.applied).length === 0);
            if (emptyPhase) {
                appMessage.warning(`阶段「${emptyPhase.phaseName}」下没有已启用的卡片，发布前请先添加`);
                return;
            }
        }
        if (validationIssues.length > 0) {
            appMessage.warning(validationIssues[0].message);
            const firstIssue = validationIssues[0];
            if (firstIssue.phaseKey) {
                const phaseIdx = phases.findIndex((phase) => phase._key === firstIssue.phaseKey);
                if (phaseIdx >= 0) setSelectedPhaseIdx(phaseIdx);
            }
            if (firstIssue.nodeKey && firstIssue.phaseKey) {
                const phase = phases.find((item) => item._key === firstIssue.phaseKey);
                const nodeIdx = phase?.nodes.findIndex((node) => node._key === firstIssue.nodeKey) ?? -1;
                if (nodeIdx >= 0) setSelectedNodeIdx(nodeIdx);
            }
            return;
        }
        const before = JSON.parse(savedSnapshotRef.current) as EditorSnapshot;
        const after = snapshotEditorState(basic, phases);
        const changes = buildChangeSummary(before, after);
        if (changes.length === 0) {
            appMessage.info('没有需要保存的改动');
            return;
        }
        Modal.confirm({
            title: '确认保存模板配置？',
            width: 560,
            okText: '保存',
            cancelText: '再检查一下',
            content: (
                <div className="mt-3 flex max-h-[360px] flex-col gap-2 overflow-y-auto">
                    <div className="text-[12px] text-[var(--app-text-muted)]">本次将保存以下变更：</div>
                    {changes.slice(0, 12).map((change, index) => (
                        <div key={`${change}_${index}`} className="rounded-lg bg-[var(--app-surface-alt)] px-3 py-2 text-[12px] text-[var(--app-text)]">
                            {change}
                        </div>
                    ))}
                    {changes.length > 12 && (
                        <div className="text-[12px] text-[var(--app-text-muted)]">还有 {changes.length - 12} 项变更未展示</div>
                    )}
                </div>
            ),
            onOk: submitSave,
        });
    };

    // ── Render ────────────────────────────────────────────────────────────────

    return (
        <div className="flex h-full flex-col">
            {/* ── Top bar ── */}
            <div className="flex shrink-0 items-center gap-3 border-b [border-bottom-style:solid] [border-bottom-color:var(--app-border)] px-4 py-2.5">
                <Button
                    type="text"
                    size="small"
                    icon={<ArrowLeftOutlined />}
                    onClick={handleBack}
                    className="!text-[var(--app-text-muted)]"
                >
                    返回
                </Button>
                <span className="flex-1 truncate text-[13px] font-medium text-[var(--app-text)]">
                    {basic.name || template.name}
                </span>
                {hasUnsavedChanges && <Tag color="orange" className="!m-0">未保存</Tag>}
                {validationIssues.length > 0 && <Tag color="red" className="!m-0">{validationIssues.length} 个待修正</Tag>}
                <div className="flex items-center gap-1 rounded-lg border border-solid border-[var(--app-border)] bg-[var(--app-surface-alt)] p-0.5">
                    <button
                        type="button"
                        onClick={() => setView('edit')}
                        className={`flex items-center gap-1 rounded-md px-2.5 py-1 text-[12px] transition-colors ${
                            view === 'edit'
                                ? 'bg-[var(--app-surface)] text-[var(--app-text)] shadow-sm'
                                : 'text-[var(--app-text-muted)] hover:text-[var(--app-text)]'
                        }`}
                    >
                        <EditOutlined className="!text-[10px]" /> 编辑
                    </button>
                    <button
                        type="button"
                        onClick={() => setView('preview')}
                        className={`flex items-center gap-1 rounded-md px-2.5 py-1 text-[12px] transition-colors ${
                            view === 'preview'
                                ? 'bg-[var(--app-surface)] text-[var(--app-text)] shadow-sm'
                                : 'text-[var(--app-text-muted)] hover:text-[var(--app-text)]'
                        }`}
                    >
                        <EyeOutlined className="!text-[10px]" /> 预览流程
                    </button>
                </div>
                <Button
                    type="primary"
                    size="small"
                    loading={isPending}
                    disabled={!hasUnsavedChanges && validationIssues.length === 0}
                    onClick={handleSave}
                >
                    保存
                </Button>
            </div>

            {/* ── Preview ── */}
            {view === 'preview' && (
                <div className="flex-1 overflow-y-auto px-6 py-5">
                    {developmentFlow?.enabled && <ColHeader title="按模板执行" />}
                    <ScaledPreview phases={phases} />
                    {developmentFlow?.enabled && developmentFlow.phaseCodes.length > 0 && (
                        <div className="mt-5">
                            <ColHeader title="跳过研发流程后" />
                            <ScaledPreview phases={previewWithDevelopmentSkipped(phases, developmentFlow.phaseCodes)} />
                        </div>
                    )}
                </div>
            )}

            {/* ── 4-column edit ── */}
            {view === 'edit' && (
                <div className="flex min-h-0 flex-1 divide-x divide-[var(--app-border)]">

                    {/* Col 1 — Basic info */}
                    <div className="flex min-w-0 flex-1 flex-col gap-3 overflow-y-auto p-4">
                        <ColHeader title="基本信息" />
                        <label className="flex flex-col gap-1">
                            <span className="text-[11px] font-medium text-[var(--app-text-secondary)]"><span className="mr-0.5 text-red-500">*</span>模板名称</span>
                            <Input
                                size="small"
                                value={basic.name}
                                status={!trimmedText(basic.name) ? 'error' : undefined}
                                onChange={(e) => setBasic((b) => ({ ...b, name: e.target.value }))}
                            />
                        </label>
                        <label className="flex flex-col gap-1">
                            <span className="text-[11px] font-medium text-[var(--app-text-secondary)]">模板标识</span>
                            <Input size="small" value={template.templateKey} disabled />
                        </label>
                        <label className="flex flex-col gap-1">
                            <span className="text-[11px] font-medium text-[var(--app-text-secondary)]">描述</span>
                            <Input.TextArea
                                size="small"
                                rows={3}
                                value={basic.description}
                                onChange={(e) => setBasic((b) => ({ ...b, description: e.target.value }))}
                            />
                        </label>
                        <label className="flex flex-col gap-1">
                            <span className="text-[11px] font-medium text-[var(--app-text-secondary)]">状态</span>
                            <Select
                                size="small"
                                value={basic.status}
                                options={STATUS_OPTIONS}
                                onChange={(v) => setBasic((b) => ({ ...b, status: v, isDefault: v === 'PUBLISHED' && b.isDefault }))}
                            />
                        </label>
                        <div className="flex items-center justify-between gap-3 rounded-lg border border-solid border-[var(--app-border)] px-3 py-2">
                            <div>
                                <div className="text-[12px] font-medium">默认模板</div>
                                <div className="text-[10px] text-[var(--app-text-muted)]">仅已发布模板可设置；保存后替换原默认模板，对所有空间生效。</div>
                            </div>
                            <Switch size="small" aria-label="默认模板" checked={basic.isDefault} disabled={basic.status !== 'PUBLISHED'} onChange={(isDefault) => setBasic((b) => ({ ...b, isDefault }))} />
                        </div>
                        <div className="flex flex-col gap-2 rounded-lg border border-solid border-[var(--app-border)] px-3 py-2">
                            <div className="text-[12px] font-semibold">研发流程</div>
                            <div className="flex items-center justify-between gap-3 text-[12px]">
                                <span>允许跳过研发流程</span>
                                <Switch
                                    size="small"
                                    aria-label="允许跳过研发流程"
                                    checked={developmentFlow?.enabled ?? false}
                                    onChange={(enabled) => {
                                        setBasic((prev) => ({ ...prev, developmentFlow: { ...prev.developmentFlow, enabled, phaseCodes: prev.developmentFlow?.phaseCodes ?? [] } }));
                                        if (!enabled) setSelectingDevelopmentPhases(false);
                                    }}
                                />
                            </div>
                            {developmentFlow?.enabled && (
                                <>
                                    <div className="flex items-center justify-between gap-3 text-[12px]">
                                        <span>新建需求时默认开启研发流程</span>
                                        <Switch
                                            size="small"
                                            aria-label="新建需求时默认开启研发流程"
                                            checked={!developmentFlow.defaultSkipped}
                                            onChange={(checked) => setBasic((prev) => ({ ...prev, developmentFlow: { ...developmentFlow, defaultSkipped: !checked } }))}
                                        />
                                    </div>
                                    <div className="text-[11px] text-[var(--app-text-muted)]">关闭后，新建需求默认跳过所选阶段，由 PD 在「进行中」节点完成执行跟进。</div>
                                    <div className="flex flex-wrap items-center justify-between gap-2 text-[12px]">
                                        <span>研发阶段 · {developmentPhases.length}</span>
                                        <Button
                                            size="small"
                                            type="link"
                                            aria-expanded={selectingDevelopmentPhases}
                                            onClick={() => setSelectingDevelopmentPhases((open) => !open)}
                                        >
                                            {selectingDevelopmentPhases ? '完成选择' : '选择阶段'}
                                        </Button>
                                    </div>
                                    {selectingDevelopmentPhases ? (
                                        <Checkbox.Group<string>
                                            aria-label="选择研发阶段"
                                            className="!grid gap-y-1.5"
                                            options={phases.map((phase) => ({ value: phase.phaseCode, label: phase.phaseName }))}
                                            value={developmentFlow.phaseCodes}
                                            onChange={(phaseCodes) => setBasic((prev) => ({ ...prev, developmentFlow: { ...developmentFlow, phaseCodes } }))}
                                        />
                                    ) : (
                                        <div className="flex flex-wrap gap-1">
                                            {developmentPhases.map((phase) => <Tag key={phase._key} className="!m-0">{phase.phaseName}</Tag>)}
                                        </div>
                                    )}
                                    {developmentPhases.length === 0 && (
                                        <div role="alert" className="text-[11px] text-[var(--app-danger)]">请至少选择一个研发阶段</div>
                                    )}
                                </>
                            )}
                        </div>
                    </div>

                    {/* Col 2 — Phases */}
                    <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
                        <div className="shrink-0 px-4 pt-4">
                            <ColHeader title="阶段配置" onAdd={addPhase} />
                        </div>
                        <div className="flex-1 overflow-y-auto px-4 pb-4">
                        {phases.length === 0 ? (
                            <div className="flex flex-1 items-center justify-center">
                                <EmptyState label="暂无阶段" />
                            </div>
                        ) : (
                            <div className="flex flex-col gap-2 pt-0.5">
                                {phases.map((phase, idx) => (
                                    <PhaseListItem
                                        key={phase._key}
                                        phase={phase}
                                        idx={idx}
                                        isSelected={selectedPhaseIdx === idx}
                                        hasIssue={phaseIssueKeys.has(phase._key)}
                                        inDevelopmentFlow={developmentFlow?.enabled === true && developmentFlow.phaseCodes.includes(phase.phaseCode)}
                                        dragProps={phaseDragProps(idx)}
                                        onSelect={() => { setSelectedPhaseIdx(idx); setSelectedNodeIdx(null); }}
                                        onUpdate={(patch) => updatePhase(idx, patch)}
                                        onDelete={() => removePhase(idx)}
                                    />
                                ))}
                            </div>
                        )}
                        </div>
                    </div>

                    {/* Col 3 — Nodes */}
                    <div className="flex min-w-0 flex-1 flex-col overflow-y-auto p-4">
                        <ColHeader
                            title={selectedPhase ? selectedPhase.phaseName : '卡片'}
                            onAdd={selectedPhase && selectedPhase.nodes.length === 0 ? addNode : undefined}
                        />
                        {!selectedPhase ? (
                            <div className="flex flex-1 items-center justify-center">
                                <span className="text-[12px] text-[var(--app-text-muted)]">← 选择阶段查看卡片</span>
                            </div>
                        ) : selectedPhase.nodes.length === 0 ? (
                            <div className="flex flex-1 items-center justify-center">
                                <EmptyState label="暂无节点" />
                            </div>
                        ) : (
                            <div className="flex flex-col gap-1">
                                {selectedPhase.nodes.map((node, nodeIdx) => {
                                    const isNodeSelected = selectedNodeIdx === nodeIdx;
                                    return (
                                    <div
                                        key={node._key}
                                        {...nodeDragProps(nodeIdx)}
                                        onClick={() => setSelectedNodeIdx(nodeIdx)}
                                        className={`group flex cursor-pointer items-center gap-2 rounded-xl border border-solid px-3 py-2 transition-colors ${
                                            isNodeSelected
                                                ? 'border-[var(--app-accent)] bg-[var(--app-accent-soft)]'
                                                : nodeIssueKeys.has(node._key)
                                                    ? 'border-[var(--app-danger)] bg-[color-mix(in_srgb,var(--app-danger)_6%,var(--app-surface))]'
                                                    : 'border-[var(--app-border)] bg-[var(--app-surface)] hover:border-[var(--app-accent-soft)] hover:bg-[var(--app-surface-alt)]'
                                        } ${node.applied ? '' : 'opacity-60'}`}
                                    >
                                        <HolderOutlined className="shrink-0 cursor-grab text-[var(--app-text-muted)] opacity-0 group-hover:opacity-100" />
                                        <div className="flex min-w-0 flex-1 flex-col gap-1">
                                            <div className="flex items-center gap-2">
                                                <span className="inline-flex h-[18px] min-w-[18px] shrink-0 items-center justify-center rounded px-1 text-[10px] font-bold bg-orange-100 text-orange-500">
                                                    {nodeIdx + 1}
                                                </span>
                                                <span className={`truncate text-[12px] font-medium ${isNodeSelected ? 'text-[var(--app-accent)]' : 'text-[var(--app-text)]'}`}>
                                                    {node.title || '未命名卡片'}
                                                </span>
                                                {!node.applied && <Tag className={`!m-0 !text-[10px] group-hover:!bg-white/90 ${isNodeSelected ? '!bg-white/90' : ''}`}>未应用</Tag>}
                                                {nodeIssueKeys.has(node._key) && <Tag color="red" className="!m-0 !text-[10px]">需修正</Tag>}
                                            </div>
                                            <div className="flex flex-wrap items-center gap-1.5 text-[10px] text-[var(--app-text-muted)]">
                                                <Tag className={`!m-0 !px-2.5 !py-0 !leading-[14px] !text-[10px] group-hover:!bg-white/90 ${isNodeSelected ? '!bg-white/90' : ''}`}>
                                                    {node.series || '?'}{node.category ? <span> · {node.category}</span> : ''}
                                                </Tag>
                                            </div>
                                        </div>
                                        <Tooltip label={node.persisted ? '已生效卡片不可取消应用' : '打开后保存生效'}>
                                            <Switch
                                                size="small"
                                                checked={node.applied}
                                                disabled={node.persisted}
                                                onClick={(_, e) => e.stopPropagation()}
                                                onChange={(checked) => updateNode(nodeIdx, { applied: checked })}
                                            />
                                        </Tooltip>
                                        <Button
                                            type="text"
                                            size="small"
                                            danger
                                            disabled={node.persisted}
                                            title={node.persisted ? '已生效卡片暂不允许删除' : '删除卡片'}
                                            icon={<DeleteOutlined />}
                                            onClick={(e) => { e.stopPropagation(); removeNode(nodeIdx); }}
                                            className="!h-5 !w-5 !shrink-0 !p-0 opacity-0 group-hover:opacity-100"
                                        />
                                    </div>
                                    );
                                })}
                            </div>
                        )}
                    </div>

                    {/* Col 4 — Card config */}
                    <div className="flex min-w-0 flex-[1.2] flex-col overflow-y-auto p-4">
                        <ColHeader title={selectedNode ? '卡片配置' : '卡片配置'} />
                        {!selectedNode ? (
                            <div className="flex flex-1 items-center justify-center">
                                <span className="text-[12px] text-[var(--app-text-muted)]">← 选择卡片后在这里配置详情</span>
                            </div>
                        ) : (
                            <div className="flex flex-col gap-4">
                                <div className="rounded-2xl border border-solid border-[var(--app-border)] bg-[var(--app-surface-alt)] p-3">
                                    <div className="mb-3 flex items-center justify-between gap-3">
                                        <div className="min-w-0">
                                            <div className="truncate text-[13px] font-semibold text-[var(--app-text)]">
                                                {selectedNode.title || '未命名卡片'}
                                            </div>
                                            <div className="mt-1 flex flex-wrap items-center gap-1.5 text-[11px] text-[var(--app-text-muted)]">
                                                <Tag color={selectedNode.persisted ? 'green' : selectedNode.applied ? 'orange' : 'default'} className="!m-0 !text-[10px]">
                                                    {selectedNode.persisted ? '已生效' : selectedNode.applied ? '保存后生效' : '未应用'}
                                                </Tag>
                                                {selectedNodeHasIssue && <Tag color="red" className="!m-0 !text-[10px]">需修正</Tag>}
                                                <span>{selectedNode.persisted ? '可编辑，不可删除' : '打开应用并保存后生效'}</span>
                                            </div>
                                        </div>
                                        <Tooltip label={selectedNode.persisted ? '已生效卡片不可取消应用' : '打开后保存生效'}>
                                            <Switch
                                                checked={selectedNode.applied}
                                                disabled={selectedNode.persisted}
                                                checkedChildren="应用"
                                                unCheckedChildren="停用"
                                                onChange={(checked) => updateSelectedNode({ applied: checked })}
                                            />
                                        </Tooltip>
                                    </div>
                                    <div className="grid grid-cols-2 gap-3">
                                        <label className="col-span-2 flex flex-col gap-1">
                                            <span className="text-[11px] font-medium text-[var(--app-text-secondary)]"><span className="mr-0.5 text-red-500">*</span>卡片名称（不超过20个字符）</span>
                                            <Input
                                                size="small"
                                                value={selectedNode.title}
                                                maxLength={20}
                                                showCount
                                                status={selectedNodeHasIssue && (!trimmedText(selectedNode.title) || [...trimmedText(selectedNode.title)].length > 20) ? 'error' : undefined}
                                                placeholder="请输入卡片名称"
                                                onChange={(e) => updateSelectedNode({ title: e.target.value })}
                                            />
                                        </label>
                                        <label className="col-span-2 flex flex-col gap-1">
                                            <span className="text-[11px] font-medium text-[var(--app-text-secondary)]">需求状态</span>
                                            <Input
                                                size="small"
                                                value={selectedNode.statusText}
                                                placeholder="可选，展示在需求详情上的状态文案"
                                                onChange={(e) => updateSelectedNode({ statusText: e.target.value })}
                                            />
                                        </label>
                                        <label className="col-span-2 flex flex-col gap-1">
                                            <span className="text-[11px] font-medium text-[var(--app-text-secondary)]"><span className="mr-0.5 text-red-500">*</span>所属阶段</span>
                                            <Select
                                                size="small"
                                                value={selectedPhaseIdx ?? undefined}
                                                options={phases.map((phase, index) => ({ value: index, label: phase.phaseName }))}
                                                onChange={moveSelectedNodeToPhase}
                                            />
                                        </label>
                                        <label className="flex flex-col gap-1">
                                            <span className="text-[11px] font-medium text-[var(--app-text-secondary)]"><span className="mr-0.5 text-red-500">*</span>卡片类型</span>
                                            <Select
                                                size="small"
                                                value={selectedNode.series}
                                                status={selectedNodeHasIssue && !selectedNode.series ? 'error' : undefined}
                                                options={SERIES_OPTIONS}
                                                onChange={(series) => {
                                                    const category = DEFAULT_ROLE_BY_SERIES[series] || selectedNode.category;
                                                    updateSelectedNode({ series, category, roleKey: category, roleId: '' });
                                                }}
                                            />
                                        </label>
                                        <label className="flex flex-col gap-1">
                                            <span className="text-[11px] font-medium text-[var(--app-text-secondary)]"><span className="mr-0.5 text-red-500">*</span>卡片责任角色</span>
                                            <Select
                                                size="small"
                                                mode="multiple"
                                                value={normalizeRoleKeys(selectedNode.category)}
                                                status={selectedNodeHasIssue && normalizeRoleKeys(selectedNode.category).length === 0 ? 'error' : undefined}
                                                loading={isRolesLoading}
                                                notFoundContent={isRolesError ? '角色加载失败' : '暂无可用角色'}
                                                options={roleOptions}
                                                onChange={(roles) => {
                                                    const roleKeys = normalizeRoleKeys(roles);
                                                    updateSelectedNode({ category: roleKeysToCategory(roleKeys), roleKey: roleKeys[0] ?? '', roleId: '' });
                                                }}
                                            />
                                        </label>
                                        <label className="col-span-2 flex flex-col gap-1">
                                            <span className="text-[11px] font-medium text-[var(--app-text-secondary)]">说明</span>
                                            <Input.TextArea
                                                size="small"
                                                rows={3}
                                                value={selectedNode.description}
                                                placeholder="可选，说明该卡片的产出或注意事项"
                                                onChange={(e) => updateSelectedNode({ description: e.target.value })}
                                            />
                                        </label>
                                        <div className="col-span-2 flex items-center justify-between rounded-lg border border-solid border-[var(--app-border)] bg-[var(--app-surface)] px-3 py-2">
                                            <div>
                                                <div className="text-[12px] font-medium text-[var(--app-text)]">允许需求中跳过</div>
                                                <div className="text-[10px] text-[var(--app-text-muted)]">关闭后该卡片在需求流程中不可跳过</div>
                                            </div>
                                            <Switch size="small" checked={selectedNode.canSkip} onChange={(canSkip) => updateSelectedNode({ canSkip })} />
                                        </div>
                                        <div className="col-span-2 rounded-lg border border-solid border-[var(--app-border)] p-3 space-y-3">
                                            <div className="font-medium">默认任务配置</div>
                                            <div className="text-[12px] text-[var(--app-text-muted)]">每条任务按所选角色的每位需求成员分别生成；无成员则不生成。</div>
                                            {selectedNode.defaultTaskRules === null ? (
                                                <div className="text-[12px]">当前沿用节点角色生成任务。<Button size="small" onClick={() => updateSelectedNode({ defaultTaskRules: [] })}>配置默认任务</Button></div>
                                            ) : (
                                                <>
                                                    {selectedNode.defaultTaskRules.length === 0 && <div className="text-[12px] text-[var(--app-text-muted)]">未配置默认任务，该节点不自动生成任务。</div>}
                                                    {selectedNode.defaultTaskRules.map((rule, index) => (
                                                        <div key={rule.ruleKey} className="space-y-2 rounded border border-solid border-[var(--app-border)] p-2">
                                                            <Input aria-label={`默认任务${index + 1}名称`} placeholder="任务名称" maxLength={255} value={rule.title} onChange={(e) => updateTaskRule(index, { title: e.target.value })} />
                                                            <Select aria-label={`默认任务${index + 1}角色`} className="w-full" placeholder="选择角色" value={rule.roleId || undefined} options={(rolesCatalog ?? []).map((role) => ({ value: role.roleId, label: `${role.roleName} · ${role.roleKey}` }))} onChange={(roleId) => updateTaskRule(index, { roleId })} />
                                                            <Select aria-label={`默认任务${index + 1}类型`} className="w-full" value={rule.taskKind} options={[{ value: 'delivery', label: '交付型' }, { value: 'operation', label: '操作型' }]} onChange={(taskKind) => updateTaskRule(index, { taskKind, taskSubType: taskKind === 'operation' ? (rule.taskSubType ?? 'default') : null })} />
                                                            {rule.taskKind === 'operation' && <Select aria-label={`默认任务${index + 1}子类型`} className="w-full" value={rule.taskSubType ?? 'default'} options={[{ value: 'default', label: '默认类型' }, { value: 'review', label: '评审类型' }, { value: 'release', label: '发布类型' }]} onChange={(taskSubType) => updateTaskRule(index, { taskSubType })} />}
                                                            <WorkflowSelect aria-label={`默认任务${index + 1}Workflow`} placeholder="普通任务（不关联 Workflow）" clearable value={rule.workflowId || null} data={(workflowOptions.data || []).filter((workflow) => workflow.scopeType === 'ORGANIZATION' && workflow.currentVersion).map((workflow) => ({ value: workflow.id, label: `${workflow.name} · ${workflow.currentVersion}` }))} onChange={(value: string | null) => updateTaskRule(index, { workflowId: value || undefined })} />
                                                            <div className="flex gap-2">
                                                                <Button size="small" disabled={index === 0} onClick={() => moveTaskRule(index, -1)}>上移</Button>
                                                                <Button size="small" disabled={index === selectedNode.defaultTaskRules!.length - 1} onClick={() => moveTaskRule(index, 1)}>下移</Button>
                                                                <Button size="small" danger onClick={() => updateSelectedNode({ defaultTaskRules: selectedNode.defaultTaskRules!.filter((_, i) => i !== index) })}>删除任务</Button>
                                                            </div>
                                                        </div>
                                                    ))}
                                                    <Button size="small" icon={<PlusOutlined />} onClick={() => updateSelectedNode({ defaultTaskRules: [...selectedNode.defaultTaskRules!, { ruleKey: crypto.randomUUID(), title: '', roleId: '', taskKind: 'delivery', taskSubType: null }] })}>添加默认任务</Button>
                                                </>
                                            )}
                                        </div>
                                        <div className="col-span-2 flex items-center justify-between gap-3 rounded-lg border border-solid border-[var(--app-border)] bg-[var(--app-surface)] px-3 py-2">
                                            <div>
                                                <div className="text-[12px] font-medium">跳过默认任务生成</div>
                                                <div className="text-[10px] text-[var(--app-text-muted)]">新需求中该节点自动完成，不生成普通默认任务；独立审查任务不受此开关控制，已创建需求不变。</div>
                                            </div>
                                            <Switch size="small" aria-label="跳过默认任务生成" checked={selectedNode.skipTaskGeneration} onChange={(skipTaskGeneration) => updateSelectedNode({ skipTaskGeneration })} />
                                        </div>
                                    </div>
                                </div>

                                <div className="rounded-2xl border border-solid border-[var(--app-border)] bg-[var(--app-surface)] p-3">
                                    <div className="mb-3 flex items-center justify-between gap-3">
                                        <div>
                                            <div className="text-[12px] font-semibold text-[var(--app-text)]">Skills</div>
                                            <div className="text-[10px] text-[var(--app-text-muted)]">配置该卡片可调用的能力</div>
                                        </div>
                                        <Select
                                            showSearch
                                            size="small"
                                            placeholder="添加 Skill"
                                            loading={isSkillsLoading}
                                            value={undefined}
                                            optionFilterProp="label"
                                            onChange={addSkillToSelectedNode}
                                            className="min-w-[180px]"
                                            popupMatchSelectWidth={false}
                                            dropdownStyle={{ minWidth: 400 }}
                                            options={availableSkills
                                                .filter((skill) => !(selectedNode.skills ?? []).some((item) => item.skillId === skill.id))
                                                .map((skill) => ({
                                                    value: skill.id,
                                                    label: `${skill.displayName || skill.name || skill.skillKey}（${skill.skillKey}）`,
                                                }))}
                                        />
                                    </div>
                                    {selectedAvailableNodeSkills.length === 0 ? (
                                        <div className="flex items-center justify-center py-8">
                                            <EmptyState label="暂无绑定 Skill" />
                                        </div>
                                    ) : null}
                                    <div className="flex flex-col gap-2">
                                        {selectedAvailableNodeSkills
                                            .sort((a, b) => a.sortOrder - b.sortOrder)
                                            .map((skill) => {
                                                const maturityLabel = templateSkillVisibilityLabel(
                                                    availableSkillById.get(skill.skillId)?.visibility ?? skill.visibility,
                                                );
                                                return (
                                                    <div
                                                        key={skill.id}
                                                        className="flex items-center gap-2 rounded-lg border border-solid border-[var(--app-border)] bg-[var(--app-surface-alt)] px-3 py-2"
                                                    >
                                                        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
                                                            <Tooltip label={skill.name} position="top-start">
                                                                <span className="truncate text-[12px] font-medium text-[var(--app-text)]">
                                                                    {skill.name}
                                                                </span>
                                                            </Tooltip>
                                                            <span className="text-[10px] text-[var(--app-text-muted)]">
                                                                {skill.skillKey}
                                                            </span>
                                                        </div>
                                                        {maturityLabel && (
                                                            <Tag className="!m-0 shrink-0 !px-1.5 !py-0 !text-[10px] !leading-4">
                                                                {maturityLabel}
                                                            </Tag>
                                                        )}
                                                        {skill.isDefault && (
                                                            <Tag color="blue" className="!text-[10px] !px-1.5 !py-0 !leading-4 shrink-0">
                                                                默认
                                                            </Tag>
                                                        )}
                                                        {!skill.isDefault && (
                                                            <Button size="small" type="link" className="!text-[11px] !px-1" onClick={() => setDefaultSkillForSelectedNode(skill.skillId)}>
                                                                设默认
                                                            </Button>
                                                        )}
                                                        <Button
                                                            type="text"
                                                            size="small"
                                                            danger
                                                            icon={<DeleteOutlined />}
                                                            onClick={() => removeSkillFromSelectedNode(skill.skillId)}
                                                        />
                                                    </div>
                                                );
                                            })}
                                            </div>
                                </div>
                            </div>
                        )}
                    </div>
                </div>
            )}
        </div>
    );
}
