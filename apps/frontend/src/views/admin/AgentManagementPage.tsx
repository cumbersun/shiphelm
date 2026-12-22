import styles from '@/views/project-space/ProjectSpaceManagementRenewal.module.css';
import { DIALOG_CLOSE_BUTTON_CLASS_NAME } from '@/ui/compactDialogStyles';
import '@/ui/dialogCloseButton.css';
import { UseInTaskDialog } from '@/views/requirement-lifecycle/UseInTaskDialog';
import { buildRequirementWorkItemExecutionPath } from '@/views/requirement-lifecycle/requirementDetailPreview';
import { useEffect, useState, type MouseEvent as ReactMouseEvent } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { Button as GateButton, Checkbox as GateCheckbox, Switch as GateSwitch, Textarea as GateTextarea, showNotification } from '@gate/gate-ui';
import {
    useAddPlatformAgentMutation,
    useAgentDetailQuery,
    useAgentSkillsQuery,
    useAgentsQuery,
    useCreateAgentMutation,
    useDeleteAgentMutation,
    usePatchAgentMutation,
    usePlatformAddedQuery,
    usePlatformAgentsQuery,
    usePutAgentSkillsMutation,
    useSetAgentFavoriteMutation,
} from '@/api/agentApi';
import type { AgentChangeLogItem, AgentSkillItemDTO, AgentUsageRecordItem } from '@/api/agentApi';
import { type SkillOverview, type SkillOverviewCard } from '@/api/spaceSkillApi';
import { useUserSkillsQuery } from '@/api/globalSkillApi';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { DangerConfirmDialog, Dialog, PageHeader, RightDrawer, SearchInput, SectionLoading } from '@/ui';
import { AgentHubList } from './AgentHubList';
import { AgentHubDetail, type AgentHubDetailTab } from './AgentHubDetail';
import { CreateAgentModal } from './CreateAgentModal';
import { copyText } from '@/utils/clipboard';
import { EmptyState } from '@/ui/EmptyState';
import { IconArrowUp, IconTrash } from '@/ui/icons';
import { HUB_DETAIL_TOOL_BUTTON_CLASS } from '@/components/hub/HubDetailLayout';
import { isBlankAreaClick } from '@/utils/blankAreaClick';
import { REQUIREMENT_DETAIL_PREVIEW_DRAWER_MIN_WIDTH, REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH } from '@/views/requirement-lifecycle/requirementDetailPreview';

const EMPTY_AGENT_SKILLS: AgentSkillItemDTO[] = [];

interface AgentItem {
    canDelete?: boolean;
    id: string;
    name: string;
    description: string;
    instruction: string;
    owner: string;
    ownerAvatarUrl?: string;
    readOnly?: boolean;
    scopeType?: 'PRIVATE' | 'PUBLIC';
    scene?: string;
    skills?: string[];
    callCount?: number;
    favoriteCount?: number;
    isFavorited?: boolean;
    version?: string;
    changeLogs?: AgentChangeLogItem[];
    usageRecords?: AgentUsageRecordItem[];
    overview?: SkillOverview;
    createdAt: string;
    updatedAt: string;
}

type RightPanel = { kind: 'empty' } | { kind: 'create' } | { kind: 'detail'; agentId: string } | { kind: 'platform'; agentId: string };

const EMPTY_AGENT_OVERVIEW: SkillOverview = {
    oneLineOverview: '',
    capabilities: [],
    outcomes: [],
    suitableScenarios: [],
    unsuitableScenarios: [],
    requiredInputs: [],
    expectedOutputs: [],
};

function normalizeAgentOverview(overview?: SkillOverview, fallback = ''): SkillOverview {
    return {
        ...EMPTY_AGENT_OVERVIEW,
        ...overview,
        oneLineOverview: overview?.oneLineOverview ?? fallback,
        capabilities: overview?.capabilities ?? [],
        outcomes: overview?.outcomes ?? [],
        suitableScenarios: overview?.suitableScenarios ?? [],
        unsuitableScenarios: overview?.unsuitableScenarios ?? [],
        requiredInputs: overview?.requiredInputs ?? [],
        expectedOutputs: overview?.expectedOutputs ?? [],
    };
}

function splitOverviewLines(value: string): string[] {
    return value.split(/\n+/).map((item) => item.trim()).filter(Boolean);
}

function compactOverview(overview: SkillOverview): SkillOverview {
    const compactCards = (cards?: SkillOverviewCard[]) => (cards ?? [])
        .map((card) => ({ title: card.title.trim(), description: card.description.trim() }))
        .filter((card) => card.title || card.description);
    return {
        oneLineOverview: overview.oneLineOverview.trim(),
        capabilities: compactCards(overview.capabilities),
        outcomes: compactCards(overview.outcomes),
        suitableScenarios: overview.suitableScenarios.map((item) => item.trim()).filter(Boolean),
        unsuitableScenarios: overview.unsuitableScenarios.map((item) => item.trim()).filter(Boolean),
        requiredInputs: overview.requiredInputs.map((item) => item.trim()).filter(Boolean),
        expectedOutputs: overview.expectedOutputs.map((item) => item.trim()).filter(Boolean),
    };
}

function AgentEditDialog({
    agent,
    open,
    onOpenChange,
}: {
    agent: AgentItem | null;
    open: boolean;
    onOpenChange: (open: boolean) => void;
}) {
    const patchAgent = usePatchAgentMutation();
    const [overview, setOverview] = useState<SkillOverview>(EMPTY_AGENT_OVERVIEW);

    useEffect(() => {
        setOverview(normalizeAgentOverview(agent?.overview, agent?.description));
    }, [agent, open]);

    const updateOverviewList = (key: 'suitableScenarios' | 'unsuitableScenarios' | 'requiredInputs' | 'expectedOutputs', value: string) => {
        setOverview((current) => ({ ...current, [key]: splitOverviewLines(value) }));
    };

    const textareaStyles = (height: number, multiline = false) => ({
        container: { width: '100%', height, minHeight: height, padding: 0, border: 'none', borderRadius: multiline ? 8 : 6, background: 'var(--color-cmpt-input,#F5F6F7)', boxShadow: 'none' },
        wrapper: { width: '100%', height: '100%' },
        input: { boxSizing: 'border-box' as const, width: '100%', height, minHeight: height, maxHeight: height, padding: multiline ? '12px' : '11px 8px', border: 'none', borderRadius: multiline ? 8 : 6, background: 'transparent', fontSize: 14, fontWeight: 500, lineHeight: multiline ? '21px' : '18px', color: 'var(--color-text-text-primary,#070808)', boxShadow: 'none' },
    });

    const handleSave = () => {
        if (!agent) return;

        const nextOverview = compactOverview(overview);

        patchAgent.mutate(
            {
                id: agent.id,
                patch: {
                    overview: { ...nextOverview, capabilities: overview.capabilities, outcomes: overview.outcomes },
                },
            },
            {
                onSuccess: () => {
                    showNotification({ type: 'success', message: 'Agent 概览已更新' });
                    onOpenChange(false);
                },
            },
        );
    };

    return (
        <Dialog open={open} onOpenChange={onOpenChange}>
            <Dialog.Content
                type="md"
                title={`编辑 ${agent?.name ?? ''} 的概览`}
                classNames={{ close: DIALOG_CLOSE_BUTTON_CLASS_NAME }}
                withCloseButton
                closeOnClickOutside={!patchAgent.isPending}
                closeOnEscape={!patchAgent.isPending}
                styles={{
                    overlay: { background: 'var(--color-bg-mask,rgba(0,0,0,0.5))' },
                    content: { boxSizing: 'border-box', width: 588, height: 574, maxWidth: 'calc(100vw - 48px)', maxHeight: 'calc(100dvh - 48px)', flex: '0 1 auto', borderRadius: 12, background: 'var(--color-layer-1,var(--app-surface))', padding: 0 },
                    header: { boxSizing: 'border-box', height: 74, flexShrink: 0, padding: '32px 32px 16px', gap: 16 },
                    title: { fontSize: 20, fontWeight: 600, lineHeight: '26px', color: 'var(--color-text-text-primary,#070808)' },
                    close: { width: 24, height: 26, padding: '3px 2px', color: 'var(--color-text-text-secondary,#84888C)' },
                    body: { minHeight: 0, flex: 1, padding: 0, scrollbarWidth: 'none' },
                }}
                data-node-id="1382:19293"
            >
                <Dialog.Body className="box-border !px-[32px] !pt-[8px] !pb-[16px] [&::-webkit-scrollbar]:hidden">
                    <div className="flex flex-col gap-[4px]">
                        <label className="text-[14px] font-normal leading-[18px] text-[var(--color-text-text-primary,#070808)]" htmlFor="agent-edit-overview">一句话概览</label>
                        <GateTextarea id="agent-edit-overview" aria-label="一句话概览" value={overview.oneLineOverview} onChange={(event) => { const value = event.currentTarget.value; setOverview((current) => ({ ...current, oneLineOverview: value })); }} disabled={patchAgent.isPending} resize="none" minRows={2} styles={textareaStyles(58)} style={textareaStyles(58).input} />
                    </div>

                    <div className="mt-[24px] grid grid-cols-2 gap-x-[16px] gap-y-[24px]">
                        {([
                            ['适合使用', 'suitableScenarios'],
                            ['不适合使用', 'unsuitableScenarios'],
                            ['需要提供', 'requiredInputs'],
                            ['预期得到', 'expectedOutputs'],
                        ] as const).map(([label, key]) => <div className="flex flex-col gap-[4px]" key={key}>
                            <label className="text-[14px] font-normal leading-[18px] text-[var(--color-text-text-primary,#070808)]" htmlFor={`agent-edit-${key}`}>{label}</label>
                            <GateTextarea id={`agent-edit-${key}`} aria-label={label} value={overview[key].join('\n')} onChange={(event) => updateOverviewList(key, event.currentTarget.value)} disabled={patchAgent.isPending} resize="none" minRows={4} placeholder="每行一项" styles={textareaStyles(108, true)} style={textareaStyles(108, true).input} />
                        </div>)}
                    </div>
                </Dialog.Body>
                <Dialog.Footer className="!box-border !flex !h-[88px] !w-full !shrink-0 !items-start !justify-end !gap-[12px] !bg-[var(--color-layer-1,var(--app-surface))] !px-[32px] !pb-[32px] !pt-[16px]">
                    <Dialog.Close disabled={patchAgent.isPending}>
                        <GateButton type="secondary" size="md" w={68} h={40} px={20} radius={99} disabled={patchAgent.isPending}>取消</GateButton>
                    </Dialog.Close>
                    <GateButton type="primary" size="md" w={68} h={40} px={20} radius={99} loading={patchAgent.isPending} disabled={patchAgent.isPending} onClick={handleSave}>
                        保存
                    </GateButton>
                </Dialog.Footer>
            </Dialog.Content>
        </Dialog>
    );
}

function SkillTabContent({ value, onChange, disabled }: {
    value: string[];
    onChange: (ids: string[]) => void;
    disabled?: boolean;
}) {
    const { data, isLoading, isError, refetch } = useUserSkillsQuery();
    const [search, setSearch] = useState('');
    const keyword = search.trim().toLowerCase();
    const filtered = (data?.list ?? []).filter((skill) => !keyword || `${skill.id} ${skill.displayName || skill.name} ${skill.description || ''}`.toLowerCase().includes(keyword));
    return <div className="agent-skill-picker">
        <div className="agent-skill-picker-toolbar">
            <p>选择一个工作区 skill 分配给该智能体。</p>
            <SearchInput size="sm" value={search} disabled={disabled} onChange={(event) => setSearch(event.currentTarget.value)} placeholder="搜索Skill编号或名称" className="agent-skill-picker-search" styles={{ input: { height: 32, minHeight: 32 } }} />
        </div>
        <div className="agent-skill-picker-list">
            {isLoading ? <SectionLoading /> : isError ? <div><EmptyState label="Skill 加载失败" /><GateButton type="secondary" onClick={() => void refetch()}>重试</GateButton></div> : filtered.length === 0 ? <EmptyState label={keyword ? '暂无匹配 Skill' : '暂无可用 Skill'} /> : filtered.map((skill) => <label key={skill.id} className="agent-skill-picker-card">
                <GateCheckbox size={16} styles={{ root: { width: 16, flex: '0 0 16px' }, labelWrapper: { display: 'none' } }} checked={value.includes(skill.id)} disabled={disabled} onChange={(event) => onChange(event.currentTarget.checked ? [...new Set([...value, skill.id])] : value.filter((id) => id !== skill.id))} />
                <div><span>{skill.displayName || skill.name}</span><p>{skill.description || '暂无描述'}</p></div>
            </label>)}
        </div>
    </div>;
}

function BoundSkillsPanel({ value, bindings, onChange, disabled, readOnly, disabledIds, onToggle }: {
    value: string[];
    bindings: AgentSkillItemDTO[];
    disabledIds: string[];
    onToggle: (id: string, enabled: boolean) => void;
    onChange: (ids: string[]) => void;
    disabled?: boolean;
    readOnly?: boolean;
}) {
    const { data } = useUserSkillsQuery();
    const [pickerOpen, setPickerOpen] = useState(false);
    const [pickerDraft, setPickerDraft] = useState<string[]>([]);
    return <div className="agent-bound-skills">
        <div className="agent-bound-skills-header">
            <div>
                <h3>绑定Skills</h3>
                <p>工作区 skill 会跟随智能体。你可以临时关闭，而不必将其移除。</p>
            </div>
            {!readOnly && <button type="button" className="agent-bound-skills-add" aria-label="添加 Skill" disabled={disabled} onClick={() => { setPickerDraft([...value]); setPickerOpen(true); }}>
                <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 3v10M3 8h10" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" /></svg>
            </button>}
        </div>
        {value.length ? value.map((id) => {
            const skill = data?.list.find((item) => item.id === id);
            const binding = bindings.find((item) => item.skillId === id);
            const name = skill?.displayName || skill?.name || binding?.skillName || binding?.skillKey || id;
            return <div key={id} className="agent-bound-skills-card">
                <div className="agent-bound-skills-copy"><div>{name}</div><p>{skill?.description || '暂无描述'}</p></div>
                <GateSwitch w={28} size={16} aria-label={`启用 ${name}`} checked={!disabledIds.includes(id)} disabled={disabled || readOnly} onChange={(event) => onToggle(id, event.currentTarget.checked)} className="agent-bound-skills-switch" styles={{ track: { width: 28, minWidth: 28, height: 16 }, thumb: { width: 13, height: 13, insetInlineStart: disabledIds.includes(id) ? 1.5 : 13.5 } }} />
                {!readOnly && <button type="button" className="agent-bound-skills-remove" aria-label={`移除 ${name}`} disabled={disabled} onClick={() => onChange(value.filter((item) => item !== id))}>
                    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3 4h10M6 4V2.5h4V4M4.5 4l.5 9h6l.5-9M6.5 6.5v4M9.5 6.5v4" stroke="currentColor" strokeWidth="1.2" strokeLinecap="round" strokeLinejoin="round" /></svg>
                </button>}
            </div>;
        }) : <EmptyState label="暂无关联 Skill" />}
        <Dialog open={pickerOpen} onOpenChange={setPickerOpen}>
            <Dialog.Content title="添加 skill" type="md" withCloseButton styles={{ content: { flex: '0 1 588px', width: 588, maxWidth: 'min(588px, calc(100vw - 32px))', borderRadius: 12 }, header: { padding: '32px 32px 16px' }, title: { fontSize: 20, lineHeight: '26px', fontWeight: 600 }, body: { padding: 0 } }}>
                <Dialog.Body className="agent-skill-picker-body">{pickerOpen && <SkillTabContent value={pickerDraft} onChange={setPickerDraft} disabled={disabled} />}</Dialog.Body>
                <Dialog.Footer className="!flex !flex-row !justify-end !gap-3 !px-8 !pb-8 !pt-4">
                    <GateButton type="secondary" w={68} h={40} radius={99} onClick={() => setPickerOpen(false)}>取消</GateButton>
                    <GateButton type="primary" w={68} h={40} radius={99} disabled={disabled} onClick={() => { onChange(pickerDraft); pickerDraft.filter((id) => !value.includes(id)).forEach((id) => onToggle(id, true)); setPickerOpen(false); }}>添加</GateButton>
                </Dialog.Footer>
            </Dialog.Content>
        </Dialog>
    </div>;
}

function DetailPanel({
    agent,
    onDelete,
    onClose,
    onEdit,
    expanded,
    onExpand,
    onUseInTask,
    onFavorite,
    favoritePending,
    onDeleteDialogOpenChange,
    onAdd,
    adding,
    added,
}: {
    agent: AgentItem;
    onDelete: () => void;
    onClose: () => void;
    onEdit: (agent: AgentItem) => void;
    expanded: boolean;
    onExpand: () => void;
    onUseInTask: () => void;
    onFavorite: () => void;
    favoritePending?: boolean;
    onDeleteDialogOpenChange?: (open: boolean) => void;
    onAdd?: () => void;
    adding?: boolean;
    added?: boolean;
}) {
    const currentUser = useCurrentUserStore((state) => state.user);
    const canUpgradeAgent = Boolean(currentUser?.is_super_admin || currentUser?.roles?.includes('SYSTEM_ADMIN') || currentUser?.roles?.includes('ADMIN'));
    const [instruction, setInstruction] = useState(agent.instruction);
    const [lastAgentId, setLastAgentId] = useState(agent.id);
    const [saveConfirmOpen, setSaveConfirmOpen] = useState(false);
    const [deleteConfirmOpen, setDeleteConfirmOpen] = useState(false);
    const [activeTab, setActiveTab] = useState<AgentHubDetailTab>('overview');
    const patchAgent = usePatchAgentMutation();
    const deleteAgent = useDeleteAgentMutation();
    const detailQuery = useAgentDetailQuery(
        deleteAgent.isPending || deleteAgent.isSuccess ? undefined : agent.id,
    );
    const skillsQuery = useAgentSkillsQuery(
        deleteAgent.isPending || deleteAgent.isSuccess ? undefined : agent.id,
    );
    const skills = skillsQuery.data ?? EMPTY_AGENT_SKILLS;
    const putSkills = usePutAgentSkillsMutation(agent.id);
    const [skillDraft, setSkillDraft] = useState<string[]>([]);
    const [disabledSkillIds, setDisabledSkillIds] = useState<string[]>([]);
    const isReadOnly = Boolean(agent.readOnly);
    const detailAgent: AgentItem = {
        ...agent,
        ...detailQuery.data,
        changeLogs: detailQuery.data?.changeLogs ?? agent.changeLogs,
        usageRecords: detailQuery.data?.usageRecords ?? agent.usageRecords,
        overview: detailQuery.data?.overview ?? agent.overview,
    };

    if (agent.id !== lastAgentId) {
        setLastAgentId(agent.id);
        setInstruction(agent.instruction);
        setSkillDraft([]);
        setDisabledSkillIds([]);
        setActiveTab('overview');
    }

    useEffect(() => {
        setSkillDraft(skills.map((item) => item.skillId));
        setDisabledSkillIds(skills.filter((item) => item.enabled === false).map((item) => item.skillId));
    }, [skills]);


    const handleSaveInstruction = (afterSuccess?: () => void) => {
        if (isReadOnly) return;
        patchAgent.mutate(
            { id: agent.id, patch: { instruction } },
            {
                onSuccess: () => {
                    showNotification({ type: 'success', message: '指令已保存' });
                    afterSuccess?.();
                },
            },
        );
    };

    const handleSave = (afterSuccess?: () => void) => {
        if (activeTab === 'instruction') {
            handleSaveInstruction(afterSuccess);
            return;
        }
        if (!isReadOnly && skillsQuery.data && !skillsQuery.isError) {
            putSkills.mutate({ skillIds: skillDraft, disabledSkillIds: disabledSkillIds.filter((id) => skillDraft.includes(id)) }, {
                onSuccess: () => {
                    showNotification({ type: 'success', message: 'Skill 关联已更新' });
                    afterSuccess?.();
                },
            });
        }
    };

    const handleDelete = () => {
        if (detailAgent.canDelete !== true) return;
        deleteAgent.mutate(agent.id, {
            onSuccess: () => {
                showNotification({ type: 'success', message: isReadOnly && agent.scopeType === 'PRIVATE' ? '已取消引用' : 'AI 助手已删除' });
                onDeleteDialogOpenChange?.(false);
                onDelete();
            },
        });
    };

    const setDeleteDialogOpen = (open: boolean) => {
        setDeleteConfirmOpen(open);
        onDeleteDialogOpenChange?.(open);
    };

    return (
        <>
            <AgentHubDetail
                agent={detailAgent}
                tab={activeTab}
                onTabChange={(tab) => {
                    setActiveTab(tab);
                    if (tab === 'usage') void detailQuery.refetch();
                }}
                onClose={onClose}
                expanded={expanded}
                onExpand={onExpand}
                onUseInTask={onUseInTask}
                onFavorite={onFavorite}
                favoritePending={favoritePending}
                onCopy={() => { void copyText(window.location.href).then((ok) => showNotification({ type: ok ? 'success' : 'error', message: ok ? '链接已复制' : '复制失败' })); }}
                onEdit={isReadOnly ? undefined : () => onEdit(detailAgent)}
                onSave={isReadOnly || (activeTab === 'skill' && (!skillsQuery.data || skillsQuery.isError)) ? undefined : () => setSaveConfirmOpen(true)}
                saving={patchAgent.isPending || putSkills.isPending}
                menuItems={[
                    ...(canUpgradeAgent && detailAgent.scopeType === 'PRIVATE' && !isReadOnly ? [{
                        key: 'upgrade',
                        label: '升级为组织级',
                        icon: <IconArrowUp size={16} stroke={1.5} aria-hidden />,
                        disabled: patchAgent.isPending,
                        onClick: () => patchAgent.mutate({ id: agent.id, patch: { scopeType: 'PUBLIC' } }, {
                            onSuccess: () => { showNotification({ type: 'success', message: '已升级为组织级，并记录变更历史' }); onDelete(); },
                            onError: (error) => showNotification({ type: 'error', message: error instanceof Error ? error.message : '升级组织级失败' }),
                        }),
                    }] : []),
                    ...(detailAgent.canDelete === true ? [{
                        key: 'delete',
                        label: <span className="text-[var(--color-text-text-error,var(--app-danger))]">{isReadOnly && agent.scopeType === 'PRIVATE' ? '取消引用' : '删除 Agent'}</span>,
                        icon: <IconTrash size={16} stroke={1.5} className="text-[var(--color-text-text-error,var(--app-danger))]" aria-hidden />,
                        disabled: deleteAgent.isPending,
                        onClick: () => setDeleteDialogOpen(true),
                    }] : []),
                ]}
                headerTools={onAdd ? <GateButton type="secondary" size="xs" radius={99} className={HUB_DETAIL_TOOL_BUTTON_CLASS} disabled={added} loading={adding} onClick={onAdd}>{added ? '已添加' : '添加到我的 Agent'}</GateButton> : null}
                instructionPanel={<div className="flex flex-col gap-3">
                    <p className="m-0 text-[12px] text-[var(--color-text-text-secondary)]">定义这个智能体的身份和工作风格。会注入到每个任务的上下文。支持 Markdown。</p>
                    <GateTextarea
                        aria-label="Agent 指令"
                        value={instruction}
                        onChange={(event) => setInstruction(event.currentTarget.value)}
                        disabled={isReadOnly || patchAgent.isPending}
                        minRows={16}
                        resize="vertical"
                        placeholder="暂无指令"
                        className="w-full"
                        classNames={{ container: '!w-full', wrapper: '!w-full', input: '!min-h-[320px] !rounded-[8px] !bg-[var(--color-cmpt-input)] !p-3 !text-[13px]' }}
                    />
                </div>}
                skillPanel={skillsQuery.isError ? <div><EmptyState label="Skill 加载失败" /><GateButton type="secondary" size="xs" onClick={() => void skillsQuery.refetch()}>重试</GateButton></div> : !skillsQuery.data ? <SectionLoading /> : <BoundSkillsPanel disabledIds={disabledSkillIds} onToggle={(id, enabled) => setDisabledSkillIds((ids) => enabled ? ids.filter((item) => item !== id) : [...new Set([...ids, id])])} value={skillDraft} bindings={skills} onChange={setSkillDraft} disabled={putSkills.isPending} readOnly={isReadOnly} />}
            />
            <DangerConfirmDialog
                open={deleteConfirmOpen}
                onOpenChange={setDeleteDialogOpen}
                title={isReadOnly && agent.scopeType === 'PRIVATE' ? '取消引用 Agent' : '删除 Agent'}
                description={isReadOnly && agent.scopeType === 'PRIVATE' ? `确认取消引用${agent.name}？` : `确认删除${agent.name}？`}
                confirmText={isReadOnly && agent.scopeType === 'PRIVATE' ? '取消引用' : '删除'}
                cancelText="取消"
                loading={deleteAgent.isPending}
                onConfirm={handleDelete}
                dataNodeId="433:55101"
            />
            <Dialog open={saveConfirmOpen} onOpenChange={setSaveConfirmOpen}>
                <Dialog.Content
                    title="确认保存修改？"
                    type="sm"
                    withCloseButton
                    closeOnClickOutside={!patchAgent.isPending && !putSkills.isPending}
                    closeOnEscape={!patchAgent.isPending && !putSkills.isPending}
                >
                    <Dialog.Body className="text-[14px] leading-[1.5] text-[var(--color-text-text-secondary,var(--app-text-muted))]">
                        保存后将更新当前 Agent 的{activeTab === 'instruction' ? '指令内容' : 'Skill 关联'}。
                    </Dialog.Body>
                    <Dialog.Footer className="flex w-full shrink-0 items-start justify-end gap-3 bg-[var(--color-layer-1,var(--app-surface))] px-6 pb-6 pt-4">
                        <Dialog.Close disabled={patchAgent.isPending || putSkills.isPending}>
                            <GateButton type="secondary" size="md" w={68} disabled={patchAgent.isPending || putSkills.isPending}>取消</GateButton>
                        </Dialog.Close>
                        <GateButton
                            type="primary"
                            size="md"
                            w={68}
                            loading={patchAgent.isPending || putSkills.isPending}
                            onClick={() => handleSave(() => setSaveConfirmOpen(false))}
                        >
                            保存
                        </GateButton>
                    </Dialog.Footer>
                </Dialog.Content>
            </Dialog>
        </>
    );
}

export function AgentManagementPage() {
    const currentUser = useCurrentUserStore((s) => s.user);
    const canEditPlatformAgent = Boolean(
        currentUser?.is_super_admin
        || currentUser?.roles?.includes('SYSTEM_ADMIN')
        || currentUser?.roles?.includes('ADMIN'),
    );
    const myQuery = useAgentsQuery();
    const { data: myAgents = [] } = myQuery;
    const platformQuery = usePlatformAgentsQuery();
    const { data: platformAgents = [] } = platformQuery;
    const { data: addedPlatformSet = new Set<string>() } = usePlatformAddedQuery();
    const createAgent = useCreateAgentMutation();
    const addPlatformAgent = useAddPlatformAgentMutation();
    const setAgentFavorite = useSetAgentFavoriteMutation();
    const [searchParams, setSearchParams] = useSearchParams();
    const creating = searchParams.get('createAgent') === '1';
    const [listRevision, setListRevision] = useState(0);
    const [expanded, setExpanded] = useState(false);
    const [taskSelectionOpen, setTaskSelectionOpen] = useState(false);
    const navigate = useNavigate();
    const agentId = searchParams.get('agent');
    const panel: RightPanel = creating ? { kind: 'create' } : agentId
        ? { kind: searchParams.get('source') === 'platform' ? 'platform' : 'detail', agentId }
        : { kind: 'empty' };
    const setPanel = (next: RightPanel) => {
        setExpanded(false);
        setSearchParams((previous) => {
            const params = new URLSearchParams(previous);
            if (next.kind === 'detail' || next.kind === 'platform') {
                params.delete('createAgent');
                params.set('agent', next.agentId);
                params.set('source', next.kind);
            } else if (next.kind === 'create') {
                params.set('createAgent', '1');
                params.delete('agent');
                params.delete('source');
            } else {
                params.delete('createAgent');
                params.delete('agent');
                params.delete('source');
            }
            return params;
        }, { replace: true });
    };
    const [editingAgent, setEditingAgent] = useState<AgentItem | null>(null);
    const [deleteDialogOpen, setDeleteDialogOpen] = useState(false);
    const openPanel = (nextPanel: RightPanel) => setPanel(nextPanel);

    const closeDrawer = () => {
        setPanel({ kind: 'empty' });
        void myQuery.refetch();
        void platformQuery.refetch();
    };
    const closeEditDialog = () => setEditingAgent(null);
    const handleDrawerOpenChange = (open: boolean) => {
        if (open) return;
        if (!drawerOpen) return;
        if (panel.kind === 'create') return;
        if (editingAgent) return;
        if (taskSelectionOpen) return;
        if (deleteDialogOpen) return;
        closeDrawer();
    };
    const selectedAgent = panel.kind === 'detail' ? myAgents.find((a) => a.id === panel.agentId) ?? null : null;
    const selectedPlatformAgent = panel.kind === 'platform' ? platformAgents.find((a) => a.id === panel.agentId) ?? null : null;
    const drawerOpen = Boolean((panel.kind === 'detail' && selectedAgent) || (panel.kind === 'platform' && selectedPlatformAgent));
    const handlePageClick = (event: ReactMouseEvent<HTMLDivElement>) => {
        if (!drawerOpen || !isBlankAreaClick(event)) return;
        // DataTable 行与表头继续执行原来的切换/排序，不作为关闭热区（同反馈中心）。
        if ((event.target as Element).closest('[data-row-id], thead')) return;
        handleDrawerOpenChange(false);
    };
    const toggleFavorite = (agent: { id: string; isFavorited?: boolean }) => {
        setAgentFavorite.mutate({ id: agent.id, favorite: !agent.isFavorited }, {
            onSuccess: (result) => showNotification({ type: 'success', message: result.isFavorited ? '已收藏' : '已取消收藏' }),
            onError: () => showNotification({ type: 'error', message: '收藏操作失败，请重试' }),
        });
    };

    return (
        <div className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${styles.page} project-space-renewal-page`} onClick={handlePageClick}>
            <div className={styles.surface}>
            <PageHeader
                title="AgentHub"
                variant="management"
                showIcon={false}
                className={styles.header}
            />
            <div className={`flex ${styles.body}`}>
                <AgentHubList
                    key={listRevision}
                    myQuery={myQuery}
                    platformQuery={platformQuery}
                    onOpen={openPanel}
                    onCreate={() => setPanel({ kind: 'create' })}
                    onFavorite={toggleFavorite}
                    favoritePendingIds={setAgentFavorite.isPending && setAgentFavorite.variables ? new Set([setAgentFavorite.variables.id]) : new Set()}
                />
            </div>
            </div>
            <CreateAgentModal
                open={creating}
                publishing={createAgent.isPending}
                onOpenChange={(nextOpen) => { if (!nextOpen) setPanel({ kind: 'empty' }); }}
                onCreated={(payload) => createAgent.mutate(payload, {
                    onSuccess: () => {
                        showNotification({ type: 'success', message: 'Agent 创建成功' });
                        setListRevision((value) => value + 1);
                        closeDrawer();
                    },
                })}
            />
            {/* 尺寸、拖拽与关闭方式对齐需求详情：不遮罩背景，点击列表空白处关闭。 */}
            <RightDrawer open={drawerOpen} onOpenChange={handleDrawerOpenChange} dataNodeId="agent-detail-drawer" zIndex={100} removeScrollLock={Boolean(editingAgent || deleteDialogOpen || taskSelectionOpen)}
                width={expanded ? 'calc(100vw - 20px)' : REQUIREMENT_DETAIL_PREVIEW_DRAWER_WIDTH}
                resize={{ storageKey: 'agent-detail', minWidth: REQUIREMENT_DETAIL_PREVIEW_DRAWER_MIN_WIDTH, disabled: expanded }}
                animateResize
                withOverlay={false}
                closeOnClickOutside={false}>
                {({ close }) => (
                    <>
                        {panel.kind === 'detail' && selectedAgent ? (
                            <DetailPanel
                                agent={selectedAgent}
                                onDelete={closeDrawer}
                                onClose={close}
                                onEdit={setEditingAgent}
                                expanded={expanded}
                                onExpand={() => setExpanded((value) => !value)}
                                onUseInTask={() => setTaskSelectionOpen(true)}
                                onFavorite={() => toggleFavorite(selectedAgent)}
                                favoritePending={setAgentFavorite.isPending}
                                onDeleteDialogOpenChange={setDeleteDialogOpen}
                            />
                        ) : null}
                        {panel.kind === 'platform' && selectedPlatformAgent ? (
                            <DetailPanel
                                agent={{ ...selectedPlatformAgent, instruction: selectedPlatformAgent.instruction ?? '', owner: selectedPlatformAgent.owner || 'Gate Codrive', scopeType: 'PUBLIC', readOnly: !canEditPlatformAgent, createdAt: selectedPlatformAgent.createdAt ?? '', updatedAt: selectedPlatformAgent.updatedAt ?? '' }}
                                onDelete={closeDrawer}
                                onClose={close}
                                onEdit={setEditingAgent}
                                expanded={expanded}
                                onExpand={() => setExpanded((value) => !value)}
                                onUseInTask={() => setTaskSelectionOpen(true)}
                                onFavorite={() => toggleFavorite(selectedPlatformAgent)}
                                favoritePending={setAgentFavorite.isPending}
                                onDeleteDialogOpenChange={setDeleteDialogOpen}
                                added={addedPlatformSet.has(selectedPlatformAgent.id)}
                                adding={addPlatformAgent.isPending}
                                onAdd={() => addPlatformAgent.mutate({ id: selectedPlatformAgent.id }, { onSuccess: () => showNotification({ type: 'success', message: `已添加「${selectedPlatformAgent.name}」` }) })}
                            />
                        ) : null}
                    </>
                )}
            </RightDrawer>
            <UseInTaskDialog
                open={taskSelectionOpen}
                capabilityName={selectedAgent?.name || selectedPlatformAgent?.name || 'Agent'}
                description="选择任务后打开本地工具，并选中当前 Agent。"
                onOpenChange={setTaskSelectionOpen}
                onEnterTask={(task) => {
                    setTaskSelectionOpen(false);
                    navigate(buildRequirementWorkItemExecutionPath(task.requirement.id, task.id, {
                        searchParams: { spaceId: task.requirement.spaceId, agentId: selectedAgent?.id || selectedPlatformAgent?.id },
                    }));
                }}
            />
            <AgentEditDialog agent={editingAgent} open={Boolean(editingAgent)} onOpenChange={(open) => { if (!open) closeEditDialog(); }} />
        </div>
    );
}
