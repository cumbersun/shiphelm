import { useExecutionEntry } from '@/lib/analytics/executionUsage';
import { trackUsage, usageId } from '@/lib/analytics/usage';
import { ConcentricRing as Loading } from '@/ui/ConcentricRing';
import { useMemo, useRef, useState } from 'react';
import { showNotification, Tooltip } from '@gate/gate-ui';
import { Popover } from '@gate/popover';
import { useAgentsQuery } from '@/api/agentApi';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import {
    useWorkItemSkillsInfiniteQuery,
    type WorkItemSkillSummary,
} from '@/api/workItemsApi';
import { SearchInput } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import type { Requirement, WorkItem } from '@/types/requirementWorkflow';
import { copyText } from '@/utils/clipboard';
import { showErrorToast } from '@/utils/errorToast';
import {
    isRequirementTerminated,
    resolveWorkItemExecuteState,
    type WorkItemExecuteState,
} from '../requirementLifecycle';
import { isReviewWorkItem } from '../requirementReviewFlow';
import {
    emptySelectedSkillState,
    flattenRecommendedSkillPages,
    selectedSkillSummaries,
    toggleSelectedSkill,
} from '../execution-panel/skillRecommendationModel';
import {
    LocalToolsBotIcon,
    LocalToolsCopyIcon,
    LocalToolsSkillsIcon,
} from './LocalToolsMenuIcons';
import {
    OptionCard,
    OptionTag,
    PANEL_ROW_HEIGHT,
    panelListMaxHeight,
    PanelCheckRow,
    PanelFooter,
    PanelRadioRow,
    PanelShell,
    PanelSubPage,
} from './LocalToolsPanelParts';
import { HEADER_TOOLBAR_ICON_BUTTON_CLASS } from './headerToolbarStyles';
import { resolveLaunchCardId, useLocalToolTask } from './useLocalToolTask';
/** Skill 名称标签的最大宽度，超出以 … 截断。 */
const SKILL_TAG_MAX_WIDTH = 120;
import { GatewaySetupModal } from '@/components/GatewayProxyPanel';

/**
 * 右侧工具栏的「复制 Prompt」（Figma 5882:30344 入口 / 5263:552012 面板）。
 *
 * 自带 Skills 与 Agent 选择，与「本地工具」面板互不影响；建任务与 prompt 渲染
 * 复用 useLocalToolTask，不重复实现。
 */

interface CopyPromptButtonProps {
    requirementId: string;
    requirement?: Requirement;
    workItem?: WorkItem;
    launchPrompt?: string;
    /** 非空时按钮置灰并在点击时提示 */
    disabledReason?: string;
}

export function CopyPromptButton({
    requirementId,
    requirement,
    workItem,
    launchPrompt,
    disabledReason,
}: CopyPromptButtonProps) {
    const [open, setOpen] = useState(false);
    const [page, setPage] = useState<'skill' | 'agent' | null>(null);
    const [skillSearch, setSkillSearch] = useState('');
    const [selectedSkillState, setSelectedSkillState] = useState(() =>
        emptySelectedSkillState<WorkItemSkillSummary>(),
    );
    const [selectedAgentId, setSelectedAgentId] = useState<string | null>(null);
    const [copying, setCopying] = useState(false);
    const [setupOpen, setSetupOpen] = useState(false);
    // Popover 一次点击会触发两次 onOpenChange，提示写在那里会弹两次；
    // 提示改由按钮 onClick 发出（DOM 点击只有一次），这里只负责吃掉随后的展开。
    const suppressNextOpenRef = useRef(false);

    // 用户权限与左侧「本地工具」同源：同一套 resolveWorkItemExecuteState，
    // 调用方显式传入 disabledReason（含空串=放行）时信任调用方判断。
    const currentUser = useCurrentUserStore((state) => state.user);
    const executeState: WorkItemExecuteState = !workItem
        ? { canExecute: false, reason: '工作项未加载' }
        : requirement && isRequirementTerminated(requirement)
            ? { canExecute: false, reason: '需求已终止，无法执行子任务' }
            : isReviewWorkItem(workItem)
                ? { canExecute: false, reason: 'AI 审查任务不可复制 Prompt' }
                : resolveWorkItemExecuteState(workItem, currentUser?.userId);
    const effectiveExecuteState: WorkItemExecuteState =
        disabledReason !== undefined
            ? { canExecute: !disabledReason, reason: disabledReason }
            : executeState;

    const cardId = useMemo(
        () => (workItem ? resolveLaunchCardId(workItem, requirement) : ''),
        [requirement, workItem],
    );
    const {
        createTaskForPlatform,
        buildRenderedPrompt,
        markTaskFailed,
        gatewayConnected,
        needsGatewaySetup,
        gatewayConfigQuery,
    } = useLocalToolTask({
        requirementId,
        requirement,
        workItem,
        launchPrompt,
        cardId,
    });

    const skillsQuery = useWorkItemSkillsInfiniteQuery(workItem?.id, skillSearch, open);
    const agentsQuery = useAgentsQuery();
    const availableSkills = useMemo(
        () => flattenRecommendedSkillPages(skillsQuery.data?.pages),
        [skillsQuery.data?.pages],
    );
    const availableAgents = agentsQuery.data ?? [];
    const selectedSkills = useMemo(
        () => selectedSkillSummaries(selectedSkillState, availableSkills),
        [availableSkills, selectedSkillState],
    );
    const selectedSkillIds = selectedSkillState.ids;
    // 只选 1 个时直接显示 Skill 名称（过长以 … 截断），多选仍显示数量
    const singleSkillName =
        selectedSkillIds.length === 1
            ? selectedSkills[0]?.displayName || selectedSkills[0]?.name || ''
            : '';
    const selectedAgent = availableAgents.find((agent) => agent.id === selectedAgentId);

    const handleToggleSkill = (skill: WorkItemSkillSummary) => {
        setSelectedSkillState((current) => toggleSelectedSkill(current, skill));
    };
    const handleSelectAgent = (agentId: string | null) => {
        setSelectedAgentId((current) => (current === agentId ? null : agentId));
    };

    const entryUsage = useExecutionEntry('copy_prompt', effectiveExecuteState.canExecute && gatewayConnected ? workItem?.id ?? requirementId : undefined, open);
    const handleCopy = async () => {
        if (!effectiveExecuteState.canExecute) {
            showNotification({
                type: 'warning',
                message: effectiveExecuteState.reason || '当前任务不可执行',
            });
            return;
        }
        if (copying) return;

        let createdTaskId: string | null = null;
        const attempt = { ...entryUsage, attempt_id: usageId() };
        setCopying(true);
        try {
            createdTaskId = await createTaskForPlatform({
                skillIds: selectedSkillIds,
                agentId: selectedAgentId,
            });
            if (!createdTaskId) {
                trackUsage('prompt_copy_result', { ...attempt, result: 'fail', stage: 'prepare' });
                return;
            }

            const prompt = await buildRenderedPrompt(
                createdTaskId,
                selectedSkills.map((skill) => ({
                    name: skill.displayName || skill.name,
                    skillKey: skill.skillKey || '',
                })),
                selectedAgent ? { name: selectedAgent.name, instruction: selectedAgent.instruction } : undefined,
            );
            const copied = await copyText(prompt);
            if (!copied) throw new Error('复制 Prompt 失败');

            trackUsage('prompt_copy_result', { ...attempt, result: 'success' });
        } catch (error) {
            trackUsage('prompt_copy_result', { ...attempt, result: 'fail' });
            if (createdTaskId) await markTaskFailed(createdTaskId);
            showErrorToast(error, '复制 Prompt 失败');
            return;
        } finally {
            setCopying(false);
        }
        showNotification({
            type: 'success',
            message: '已复制 Prompt，请粘贴到对应执行面板',
        });
        setOpen(false);
    };

    const skillPage = (
        <>
            <PanelSubPage title="选择 Skill" icon={<LocalToolsSkillsIcon />} onBack={() => setPage(null)}>
                <div className="w-full px-[8px] pt-[8px]">
                    <SearchInput
                        size="sm"
                        placeholder="搜索Skill名称或描述"
                        value={skillSearch}
                        onChange={(event) => setSkillSearch(event.currentTarget.value)}
                        className="w-full"
                    />
                </div>
                <div
                    className="min-h-[80px] w-full overflow-y-auto px-[8px] py-[8px]"
                    style={{ maxHeight: panelListMaxHeight(PANEL_ROW_HEIGHT.option) }}
                >
                    <PanelCheckRow
                        title="无"
                        subtitle="AI工具自主选择可用的Skill"
                        checked={selectedSkillIds.length === 0}
                        ariaLabel="不选择 Skill"
                        onToggle={() => setSelectedSkillState(emptySelectedSkillState())}
                    />
                    {skillsQuery.isLoading && availableSkills.length === 0 ? (
                        <div className="flex items-center justify-center gap-2 px-3 py-8 text-[12px] text-[var(--color-text-text-tertiary,#a0a3a7)]">
                            <Loading size={16} />
                            加载中
                        </div>
                    ) : availableSkills.length === 0 ? (
                        <div className="px-3 py-6 text-center text-[12px] text-[var(--color-text-text-tertiary,#a0a3a7)]">
                            {skillSearch.trim() ? '未找到匹配的 Skill' : '暂无可用 Skill'}
                        </div>
                    ) : (
                        availableSkills.map((skill) => (
                            <PanelCheckRow
                                key={skill.id}
                                title={skill.displayName || skill.name}
                                subtitle={skill.description || undefined}
                                checked={selectedSkillIds.includes(skill.id)}
                                ariaLabel={`选择 ${skill.displayName || skill.name}`}
                                onToggle={() => handleToggleSkill(skill)}
                            />
                        ))
                    )}
                </div>
            </PanelSubPage>
            <PanelFooter confirmLabel="确认" onCancel={() => setPage(null)} onConfirm={() => setPage(null)} />
        </>
    );

    const agentPage = (
        <>
            <PanelSubPage title="选择 Agent" icon={<LocalToolsBotIcon />} onBack={() => setPage(null)}>
                <div
                    className="min-h-[80px] w-full overflow-y-auto px-[8px] py-[8px]"
                    style={{ maxHeight: panelListMaxHeight(PANEL_ROW_HEIGHT.option) }}
                >
                    <PanelRadioRow
                        title="无"
                        subtitle="不使用 AI 助手指令和绑定 Skill"
                        checked={selectedAgentId === null}
                        onSelect={() => handleSelectAgent(null)}
                    />
                    {agentsQuery.isLoading ? (
                        <div className="flex items-center justify-center gap-2 px-3 py-8 text-[12px] text-[var(--color-text-text-tertiary,#a0a3a7)]">
                            <Loading size={16} />
                            加载中
                        </div>
                    ) : availableAgents.length === 0 ? (
                        <EmptyState label="暂无可用 AI 助手" className="px-3 py-6" />
                    ) : (
                        availableAgents.map((agent) => (
                            <PanelRadioRow
                                key={agent.id}
                                title={agent.name}
                                subtitle={agent.description || undefined}
                                checked={selectedAgentId === agent.id}
                                onSelect={() => handleSelectAgent(agent.id)}
                            />
                        ))
                    )}
                </div>
            </PanelSubPage>
            <PanelFooter confirmLabel="确认" onCancel={() => setPage(null)} onConfirm={() => setPage(null)} />
        </>
    );

    // 主页按 Figma 5947:388707：标题 + Skills/Agent 两张卡片，Footer 只有一个主按钮
    const mainPage = (
        <>
            <div className="flex w-full shrink-0 flex-col items-start px-[16px] pt-[12px]">
                <div className="flex w-full shrink-0 flex-col items-start justify-center gap-[8px] rounded-[6px]">
                    <span className="text-[13px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,#84888c)]">
                        复制Prompt
                    </span>
                    <OptionCard
                        icon={<LocalToolsSkillsIcon />}
                        title="Skills"
                        subtitle="点击配置Skill"
                        tag={
                            singleSkillName ? (
                                <OptionTag
                                    text={singleSkillName}
                                    tone="success"
                                    maxWidth={SKILL_TAG_MAX_WIDTH}
                                />
                            ) : selectedSkillIds.length ? (
                                <OptionTag text={`${selectedSkillIds.length}个`} tone="success" />
                            ) : (
                                <OptionTag text="自动" tone="success" />
                            )
                        }
                        onClick={() => setPage('skill')}
                    />
                    <OptionCard
                        icon={<LocalToolsBotIcon />}
                        title="Agent"
                        subtitle="点击配置Agent"
                        tag={
                            selectedAgent ? (
                                <OptionTag text={selectedAgent.name} tone="success" />
                            ) : (
                                <OptionTag text="未选" tone="muted" />
                            )
                        }
                        onClick={() => setPage('agent')}
                    />
                </div>
            </div>
            <PanelFooter
                confirmLabel="复制为Prompt"
                busy={copying}
                showCancel={false}
                onCancel={() => setOpen(false)}
                onConfirm={() => void handleCopy()}
            />
        </>
    );

    const copyButtonEl = (
        <button
            type="button"
            aria-label="复制Prompt"
            aria-expanded={open}
            aria-disabled={!effectiveExecuteState.canExecute}
            className={`${HEADER_TOOLBAR_ICON_BUTTON_CLASS}${
                effectiveExecuteState.canExecute ? '' : ' cursor-not-allowed opacity-50'
            }`}
            onClick={(event) => {
                if (effectiveExecuteState.canExecute) return;
                // 无权限时既不展开面板也不引导配置，只给出原因
                event.preventDefault();
                event.stopPropagation();
                suppressNextOpenRef.current = true;
                showNotification({
                    type: 'warning',
                    message: effectiveExecuteState.reason || '当前任务不可执行',
                });
            }}
        >
            <span className="flex size-5 shrink-0 items-center justify-center">
                <LocalToolsCopyIcon />
            </span>
        </button>
    );

    return (
        <>
        <Popover
            mode="click"
            position="bottom-end"
            offset={4}
            withinPortal
            zIndex={1400}
            opened={open}
            onOpenChange={(next) => {
                // 硬门禁：无权限时既不展开面板也不弹配置弹窗，
                // 提示由按钮 onClick 负责，这里只拦截（否则会重复提示）
                if (next && !effectiveExecuteState.canExecute) return;
                if (next && suppressNextOpenRef.current) {
                    suppressNextOpenRef.current = false;
                    return;
                }
                // 代理未连通时不展开面板，先引导完成首次配置
                if (next && needsGatewaySetup) {
                    setSetupOpen(true);
                    return;
                }
                setOpen(next);
                if (!next) {
                    setPage(null);
                    setSkillSearch('');
                }
            }}
            content={
                <div className="w-[320px]">
                    <PanelShell width={320}>
                        {page === 'skill' ? skillPage : page === 'agent' ? agentPage : mainPage}
                    </PanelShell>
                </div>
            }
        >
            <span className="inline-flex">
                {/* Tooltip 在面板/弹窗打开期间整体不渲染：盖上来之后按钮收不到
                    mouseleave，仅靠 disabled 收不回已显示的浮层，必须卸载组件。 */}
                {open || setupOpen ? (
                    copyButtonEl
                ) : (
                    <Tooltip
                        label={
                            !effectiveExecuteState.canExecute
                                ? effectiveExecuteState.reason || '当前任务不可执行'
                                : needsGatewaySetup
                                    ? '点击按钮完成首次代理配置后使用'
                                    : '复制Prompt'
                        }
                        zIndex={1500}
                    >
                        {copyButtonEl}
                    </Tooltip>
                )}
            </span>
        </Popover>
        {/* 必须放在 Popover 之外：留在 trigger 内，弹窗里的点击会冒泡回 trigger，
            触发 onOpenChange 又把弹窗重新打开，导致关不掉 */}
        <GatewaySetupModal
            open={setupOpen}
            config={gatewayConfigQuery.data}
            onClose={() => setSetupOpen(false)}
        />
        </>
    );
}
