import { useExecutionEntry } from '@/lib/analytics/executionUsage';
import { trackUsage, usageId, useUsageExposure } from '@/lib/analytics/usage';
import { ConcentricRing as Loading } from '@/ui/ConcentricRing';
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useSearchParams } from 'react-router-dom';
import { Button as GateButton, showNotification, Tooltip } from '@gate/gate-ui';
import { Popover } from '@gate/popover';
import { useAgentsQuery, usePlatformAgentsQuery } from '@/api/agentApi';
import {
  getGatewayProxyState,
  getLaunchableGatewayTools,
  resolveLocalGatewayUrl,
  useFsListMutation,
  useGatewayConfigQuery,
  useGatewayStatusQuery,
  useLaunchGatewayTaskMutation,
  useWorkspaceMutation,
  useWorkspaceQuery,
  type FsEntry,
  type NormalizedGatewayTool,
} from '@/api/gatewayApi';
import {
  useCreateTaskMutation,
  useRunSkillMutation,
  useUpdateTaskStatusMutation,
} from '@/api/requirementApi';
import {
  useWorkItemSkillsInfiniteQuery,
  type WorkItemSkillSummary,
} from '@/api/workItemsApi';
import { GatewaySetupModal } from '@/components/GatewayProxyPanel';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';
import { SearchInput } from '@/ui';
import { EmptyState } from '@/ui/EmptyState';
import type { Requirement, WorkItem } from '@/types/requirementWorkflow';
import { showErrorToast } from '@/utils/errorToast';
import {
  DEVELOPMENT_DEFAULT_SKILL_KEYS,
  emptySelectedSkillState,
  flattenRecommendedSkillPages,
  isDevelopmentExecutionNode,
  reconcileSelectedSkills,
  selectedSkillStateForKeys,
  selectedSkillSummaries,
  toggleSelectedSkill,
} from '../execution-panel/skillRecommendationModel';
import { isRequirementTerminated, resolveWorkItemExecuteState, type WorkItemExecuteState } from '../requirementLifecycle';
import {
  findPreselectedSkill,
  TASK_PRESELECT_SKILL_ID_PARAM,
  TASK_PRESELECT_SKILL_KEY_PARAM,
} from '../skillTaskSelection';

import {
  LocalToolsBotIcon,
  LocalToolsBriefcaseIcon,
  LocalToolsDirectoryIcon,
  LocalToolsSkillsIcon,
  LocalToolsSpaceIcon,
} from './LocalToolsMenuIcons';
import {
  OptionCard,
  OptionTag,
  PanelBody,
  PANEL_ROW_HEIGHT,
  panelListMaxHeight,
  PanelCheckRow,
  PanelFooter,
  PanelRadioRow,
  PanelSection,
  PanelShell,
  PanelSubPage,
  ToolChip,
} from './LocalToolsPanelParts';
import { resolveLaunchCardId } from './useLocalToolTask';
import {
  hasMulticaToolTarget,
  MulticaToolController,
  type MulticaToolState,
} from './MulticaToolController';

/** 面板内的二级页；null 表示停在主页。 */
type PanelPage =
  | 'agent'
  | 'skill'
  | 'workdir'
  | 'multica-space'
  | 'multica-agent'
  | null;

/** Multica 在工具单选里是一个虚拟项，不来自 gateway 已安装列表。 */
const MULTICA_TOOL_KEY = 'multica';
/** Skill 名称标签的最大宽度，超出以 … 截断。 */
const SKILL_TAG_MAX_WIDTH = 120;

/**
 * 面板内的工具显示名覆盖（设计稿 5228:551421 写的是 Cursor）。
 * gatewayApi 的 displayName 还被代理配置面板消费，所以只在这里局部改，不动公共映射。
 */
const TOOL_LABEL_OVERRIDES: Record<string, string> = {
  'cursor-gui': 'Cursor',
};

/** Multica 已挪到并列的独立入口 MulticaHeaderButton；改为 true 可恢复面板内的旧入口。 */
const SHOW_MULTICA_PLATFORM = false;

export interface LocalToolExecutionInput {
  skillIds: string[];
  agentIds?: string[];
  prompt: string;
  launchPlatform?: string;
}

interface LocalToolsHeaderButtonProps {
  analyticsSurface?: string;
  executionTarget?: { id: string; create: (input: LocalToolExecutionInput) => Promise<{ id: string }> };
  requirementId: string;
  requirement?: Requirement;
  workItem?: WorkItem;
  /** 隐藏「选择 Skill」与「复制为 Prompt」（Bug 详情等简化场景） */
  hideSkillAndCopyPrompt?: boolean;
  /** 覆盖默认空 prompt，用于携带 Bug 等业务上下文 */
  launchPrompt?: string;
  /** 外部执行权限校验；非空时按钮置灰并在点击时提示 */
  disabledReason?: string;
}

function IconSlot({
  children,
  className = '',
  size = 16,
}: {
  children: ReactNode;
  className?: string;
  size?: number;
}) {
  return (
    <span
      aria-hidden
      className={`inline-flex shrink-0 items-center justify-center leading-none ${className}`}
      style={{ width: size, height: size }}
    >
      {children}
    </span>
  );
}

function resolveWorkItemNodeTitle(
  workItem: WorkItem,
  requirement?: Requirement,
): string {
  const fromWorkItem = workItem.nodeTitle?.trim();
  if (fromWorkItem) return fromWorkItem;

  const nodeId = workItem.requirementNodeId?.trim();
  const nodeCode = workItem.nodeCode?.trim();
  if (!requirement?.cards) return '';

  for (const [key, card] of Object.entries(requirement.cards)) {
    const cardNodeId = (card.requirementNodeId || card.nodeId || card.id || '').trim();
    const cardNodeCode = (card.nodeCode || card.cardId || key || '').trim();
    if ((nodeId && cardNodeId === nodeId) || (nodeCode && cardNodeCode === nodeCode)) {
      return card.title?.trim() || '';
    }
  }
  return '';
}

function truncatePath(path: string, max = 22): string {
  const trimmed = path.trim();
  if (!trimmed) return '未设置';
  if (trimmed.length <= max) return trimmed;
  return `${trimmed.slice(0, max - 1)}…`;
}

function basename(path: string): string {
  const trimmed = path.replace(/\/+$/, '');
  const idx = trimmed.lastIndexOf('/');
  return idx >= 0 ? trimmed.slice(idx + 1) : trimmed;
}

function parentPath(path: string): string {
  const trimmed = path.replace(/\/$/, '');
  const idx = trimmed.lastIndexOf('/');
  return idx > 0 ? trimmed.slice(0, idx) : '/';
}

/**
 * 详情标题栏「本地工具」：Skill / 打开工具 / 配置代理 / 工作目录。
 * UI 对齐 V5 设计稿。
 */
export function LocalToolsHeaderButton({
  requirementId,
  requirement,
  workItem,
  analyticsSurface,
  hideSkillAndCopyPrompt = false,
  launchPrompt,
  disabledReason,
  executionTarget,
}: LocalToolsHeaderButtonProps) {
  const executionId = workItem?.id ?? executionTarget?.id;
  const [searchParams, setSearchParams] = useSearchParams();
  const preselectedSkillId = searchParams.get(TASK_PRESELECT_SKILL_ID_PARAM)?.trim() || '';
  const preselectedSkillKey = searchParams.get(TASK_PRESELECT_SKILL_KEY_PARAM)?.trim() || '';
  const preselectedAgentId = searchParams.get('agentId')?.trim() || '';
  const hasPreselectedSkill = Boolean(preselectedSkillId || preselectedSkillKey);
  const [menuOpen, setMenuOpen] = useState(false);
  const [panelPage, setPanelPage] = useState<PanelPage>(null);
  const [selectedToolKey, setSelectedToolKey] = useState<string | null>(null);
  const [setupOpen, setSetupOpen] = useState(false);
  const [skillSearch, setSkillSearch] = useState('');
  const [selectedAgentId, setSelectedAgentId] = useState<string | null>(null);
  const [selectedSkillState, setSelectedSkillState] = useState(() =>
    emptySelectedSkillState<WorkItemSkillSummary>(),
  );
  const [workingDir, setWorkingDir] = useState('');
  const [browsePath, setBrowsePath] = useState('~');
  const [entries, setEntries] = useState<FsEntry[]>([]);
  const [launchingPlatform, setLaunchingPlatform] = useState<string | null>(
    null,
  );
  const previousWorkItemIdRef = useRef<string | undefined>(undefined);
  const defaultSkillsAppliedWorkItemIdRef = useRef<string | undefined>(
    undefined,
  );
  const appliedPreselectedSkillRequestRef = useRef<string | undefined>(
    undefined,
  );
  const suppressNextMenuOpenRef = useRef(false);
  const subPageSnapshotRef = useRef<{
    skillState: ReturnType<typeof emptySelectedSkillState<WorkItemSkillSummary>>;
    agentId: string | null;
    skillSearch: string;
  } | null>(null);

  const currentUser = useCurrentUserStore((state) => state.user);
  const currentUserId = currentUser?.userId;
  const executeState: WorkItemExecuteState = !workItem
    ? { canExecute: false, reason: '工作项未加载' }
    : requirement && isRequirementTerminated(requirement)
      ? { canExecute: false, reason: '需求已终止，无法执行子任务' }
      : resolveWorkItemExecuteState(workItem, currentUserId);
  // 调用方显式传入 disabledReason（含空串=放行）时信任调用方判断，不再用 workItem 责任人生成内部拦截。
  const effectiveExecuteState: WorkItemExecuteState =
    disabledReason !== undefined
      ? { canExecute: !disabledReason, reason: disabledReason }
      : executeState;

  const cardId = useMemo(
    () => (workItem ? resolveLaunchCardId(workItem, requirement) : ''),
    [requirement, workItem],
  );
  const workItemNodeTitle = useMemo(
    () => (workItem ? resolveWorkItemNodeTitle(workItem, requirement) : ''),
    [requirement, workItem],
  );
  const gatewayConfigQuery = useGatewayConfigQuery();
  const gatewayUrl = resolveLocalGatewayUrl(
    gatewayConfigQuery.data?.gateway_url,
  );
  const gatewayStatusQuery = useGatewayStatusQuery(gatewayUrl);
  const workspaceQuery = useWorkspaceQuery(gatewayUrl, cardId || undefined);
  const workspaceMutation = useWorkspaceMutation(gatewayUrl);
  const fsListMutation = useFsListMutation(gatewayUrl);
  const launchGatewayTask = useLaunchGatewayTaskMutation(gatewayUrl);
  const runSkill = useRunSkillMutation(requirementId);
  const createTask = useCreateTaskMutation();
  const updateTaskStatus = useUpdateTaskStatusMutation();
  const agentsQuery = useAgentsQuery();
  const platformAgentsQuery = usePlatformAgentsQuery(Boolean(preselectedAgentId));
  const agentsLoading = agentsQuery.isLoading || (Boolean(preselectedAgentId) && platformAgentsQuery.isLoading);
  const availableAgents = useMemo(() => {
    const own = agentsQuery.data ?? [];
    const publicAgent = platformAgentsQuery.data?.find((agent) => agent.id === (preselectedAgentId || selectedAgentId));
    return publicAgent && !own.some((agent) => agent.id === publicAgent.id) ? [...own, publicAgent] : own;
  }, [agentsQuery.data, platformAgentsQuery.data, preselectedAgentId, selectedAgentId]);
  const skillsQuery = useWorkItemSkillsInfiniteQuery(
    workItem?.id,
    skillSearch || (hasPreselectedSkill ? preselectedSkillKey : ''),
    (menuOpen || hasPreselectedSkill) && !hideSkillAndCopyPrompt,
    Boolean(executionTarget),
  );

  const gatewayChecking =
    gatewayStatusQuery.isFetching &&
    !gatewayStatusQuery.data &&
    !gatewayStatusQuery.isError;
  const gatewayProxyState = getGatewayProxyState(gatewayStatusQuery.data, {
    checking: gatewayChecking,
    unavailable: gatewayStatusQuery.isError,
  });
  const gatewayConnected = gatewayProxyState === 'connected';
  const installedTools = useMemo(
    () => getLaunchableGatewayTools(gatewayStatusQuery.data),
    [gatewayStatusQuery.data],
  );
  /** 工具单选项：已安装工具平铺，Multica 作为虚拟项挂在末尾。 */
  const toolOptions = useMemo(() => {
    const options = installedTools.map((tool) => ({
      key: tool.key,
      label: TOOL_LABEL_OVERRIDES[tool.key] ?? tool.displayName,
      tool,
      // 暂时隐藏 Cursor GUI 的快捷键提示，恢复时放开下面这行
      // shortcut: tool.key === 'cursor-gui' ? '⌘⌥.' : undefined,
      shortcut: undefined as string | undefined,
    }));
    if (SHOW_MULTICA_PLATFORM && hasMulticaToolTarget(workItem)) {
      options.push({
        key: MULTICA_TOOL_KEY,
        label: 'Multica',
        tool: null as unknown as NormalizedGatewayTool,
        shortcut: undefined,
      });
    }
    return options;
  }, [installedTools, workItem]);
  const availableSkills = useMemo(
    () => flattenRecommendedSkillPages(skillsQuery.data?.pages),
    [skillsQuery.data?.pages],
  );
  const selectedSkills = useMemo(
    () => selectedSkillSummaries(selectedSkillState, availableSkills),
    [selectedSkillState, availableSkills],
  );
  const selectedSkillIds = selectedSkillState.ids;
  const selectedAgent = useMemo(
    () => availableAgents.find((agent) => agent.id === selectedAgentId),
    [availableAgents, selectedAgentId],
  );
  const hasBusyAction = Boolean(launchingPlatform);
  const isMulticaSelected = selectedToolKey === MULTICA_TOOL_KEY;
  /** 代理尚未连通：主按钮兼作「配置本地工具」入口，点击直接进配置弹窗。 */
  const needsGatewaySetup = !gatewayConnected && !gatewayChecking;
  const mainButtonTip = needsGatewaySetup
    ? '点击按钮完成首次代理配置后使用'
    : effectiveExecuteState.canExecute
      ? '本地工具'
      : effectiveExecuteState.reason || '当前任务不可执行';
  const selectedTool = useMemo(
    () =>
      isMulticaSelected
        ? null
        : (installedTools.find((tool) => tool.key === selectedToolKey) ?? null),
    [installedTools, isMulticaSelected, selectedToolKey],
  );
  const launchButtonLabel = useMemo(() => {
    const label = toolOptions.find((option) => option.key === selectedToolKey)?.label;
    return label ? `在${label}中打开` : '打开';
  }, [selectedToolKey, toolOptions]);

  useEffect(() => {
    if (workspaceQuery.data?.working_dir)
      setWorkingDir(workspaceQuery.data.working_dir);
  }, [workspaceQuery.data?.working_dir]);

  // 工具列表就绪后默认选中第一个；选中项已不在列表（工具被卸载）时回退到第一个。
  useEffect(() => {
    if (toolOptions.length === 0) return;
    setSelectedToolKey((current) =>
      current && toolOptions.some((option) => option.key === current)
        ? current
        : toolOptions[0].key,
    );
  }, [toolOptions]);

  useEffect(() => {
    setSelectedSkillState((current) =>
      reconcileSelectedSkills(current, availableSkills),
    );
  }, [availableSkills]);

  useEffect(() => {
    if (previousWorkItemIdRef.current !== executionId) {
      setSelectedSkillState(emptySelectedSkillState());
      setSelectedAgentId(null);
      defaultSkillsAppliedWorkItemIdRef.current = undefined;
      appliedPreselectedSkillRequestRef.current = undefined;
      previousWorkItemIdRef.current = executionId;
    }
    setSkillSearch('');
  }, [executionId]);

  useEffect(() => {
    if (!executionId || !preselectedAgentId || agentsLoading) return;
    const agent = availableAgents.find((item) => item.id === preselectedAgentId);
    // 查询失败时保留参数，后续查询成功后仍可恢复预选。
    if (!agent && (agentsQuery.isError || platformAgentsQuery.isError)) return;
    setMenuOpen(true);
    setPanelPage('agent');
    setSelectedSkillState(emptySelectedSkillState());
    setSelectedAgentId(agent?.id ?? null);
    defaultSkillsAppliedWorkItemIdRef.current = executionId;
    if (!agent) showNotification({ type: 'warning', message: '该 Agent 已不可用，请重新选择' });
    const nextSearchParams = new URLSearchParams(searchParams);
    nextSearchParams.delete('agentId');
    nextSearchParams.delete(TASK_PRESELECT_SKILL_ID_PARAM);
    nextSearchParams.delete(TASK_PRESELECT_SKILL_KEY_PARAM);
    setSearchParams(nextSearchParams, { replace: true });
  }, [executionId, preselectedAgentId, agentsLoading, availableAgents, agentsQuery.isError, platformAgentsQuery.isError, searchParams, setSearchParams]);

  useEffect(() => {
    const workItemId = executionId;
    const requestKey = `${workItemId || ''}:${preselectedSkillId}:${preselectedSkillKey}`;
    if (
      !workItemId ||
      !hasPreselectedSkill ||
      appliedPreselectedSkillRequestRef.current === requestKey
    ) {
      return;
    }
    const preselected = findPreselectedSkill(
      availableSkills,
      preselectedSkillId,
      preselectedSkillKey,
    );
    if (!preselected) return;

    setSelectedAgentId(null);
    setSelectedSkillState({ ids: [preselected.id], snapshots: { [preselected.id]: preselected } });
    setSkillSearch(preselected.skillKey?.trim() || preselected.name?.trim() || '');
    setMenuOpen(true);
    setPanelPage('skill');
    appliedPreselectedSkillRequestRef.current = requestKey;
    defaultSkillsAppliedWorkItemIdRef.current = workItemId;

    const nextSearchParams = new URLSearchParams(searchParams);
    nextSearchParams.delete(TASK_PRESELECT_SKILL_ID_PARAM);
    nextSearchParams.delete(TASK_PRESELECT_SKILL_KEY_PARAM);
    setSearchParams(nextSearchParams, { replace: true });
  }, [
    availableSkills,
    hasPreselectedSkill,
    preselectedSkillId,
    preselectedSkillKey,
    searchParams,
    setSearchParams,
    workItem?.id,
  ]);

  useEffect(() => {
    const workItemId = executionId;
    if (
      !workItemId ||
      hasPreselectedSkill ||
      Boolean(preselectedAgentId) ||
      selectedAgentId !== null ||
      !isDevelopmentExecutionNode({ nodeTitle: workItemNodeTitle }) ||
      defaultSkillsAppliedWorkItemIdRef.current === workItemId ||
      availableSkills.length === 0
    ) {
      return;
    }
    setSelectedSkillState(
      selectedSkillStateForKeys(
        availableSkills,
        DEVELOPMENT_DEFAULT_SKILL_KEYS,
      ),
    );
    defaultSkillsAppliedWorkItemIdRef.current = workItemId;
  }, [availableSkills, hasPreselectedSkill, preselectedAgentId, selectedAgentId, executionId, workItemNodeTitle]);

  const loadDir = (path: string) => {
    setBrowsePath(path);
    fsListMutation.mutate(
      { path, depth: 1 },
      {
        onSuccess: (data) => {
          setEntries(
            (data.children ?? []).filter((entry) => entry.type === 'dir'),
          );
          setBrowsePath(data.cwd);
        },
        onError: (error) => showErrorToast(error, '读取目录失败'),
      },
    );
  };

  /** 进二级页前记下上下文选择，「取消」按它回滚。 */
  const captureSubPageSnapshot = () => {
    subPageSnapshotRef.current = {
      skillState: selectedSkillState,
      agentId: selectedAgentId,
      skillSearch,
    };
  };

  const backToMainPage = () => {
    subPageSnapshotRef.current = null;
    setPanelPage(null);
  };

  const cancelSubPage = () => {
    const snapshot = subPageSnapshotRef.current;
    if (snapshot) {
      setSelectedSkillState(snapshot.skillState);
      setSelectedAgentId(snapshot.agentId);
      setSkillSearch(snapshot.skillSearch);
    }
    subPageSnapshotRef.current = null;
    setPanelPage(null);
  };

  const openWorkdirPanel = () => {
    if (!gatewayConnected) {
      setSetupOpen(true);
      return;
    }
    captureSubPageSnapshot();
    loadDir(workingDir || '~');
    setPanelPage('workdir');
  };

  const openSkillPanel = () => {
    captureSubPageSnapshot();
    setPanelPage('skill');
  };

  const openAgentPanel = () => {
    captureSubPageSnapshot();
    setPanelPage('agent');
  };

  /** 选工具只切换选中态，真正启动由底部按钮触发。 */
  const entryUsage = useExecutionEntry('local_tool', effectiveExecuteState.canExecute && gatewayConnected ? executionId : undefined, menuOpen, analyticsSurface);
  useUsageExposure('exec_entry_view', menuOpen && !panelPage && toolOptions.some(option => option.key === MULTICA_TOOL_KEY) ? executionId : undefined,
    { ...entryUsage, entry: 'multica', placement: 'menu' });
  const handleSelectTool = (key: string, multica: MulticaToolState) => {
    if (key !== MULTICA_TOOL_KEY) trackUsage('local_tool_select', { ...entryUsage, tool: key });
    else trackUsage('exec_entry_use', { ...entryUsage, entry: 'multica', placement: 'menu' });
    setSelectedToolKey(key);
    if (key !== MULTICA_TOOL_KEY) return;
    // Multica 未授权时先走凭证配置，与旧入口一致
    if (!multica.credentialReady) {
      multica.openCredential();
      return;
    }
    multica.refreshWorkspaces();
    if (multica.workspace) multica.refreshAgents();
  };

  const handleSelectAgent = (agentId: string | null) => {
    setSelectedAgentId((current) => (current === agentId ? null : agentId));
  };

  const handleClearSkills = () => {
    setSelectedSkillState(emptySelectedSkillState());
  };

  const handleToggleSkill = (skill: WorkItemSkillSummary) => {
    setSelectedSkillState((current) => toggleSelectedSkill(current, skill));
  };

  const handlePickWorkingDir = (path: string) => {
    setWorkingDir(path);
    if (cardId && gatewayConnected) {
      workspaceMutation.mutate({ card_id: cardId, working_dir: path });
    }
    setPanelPage(null);
  };

  const createTaskForPlatform = async (
    launchPlatform?: string,
  ): Promise<string | null> => {
    if (executionTarget) {
      const result = await executionTarget.create({
        skillIds: selectedSkillIds,
        agentIds: selectedAgentId ? [selectedAgentId] : undefined,
        prompt: launchPrompt ?? '',
        launchPlatform,
      });
      if (!result.id) throw new Error('任务创建成功但未返回 taskId');
      return result.id;
    }
    const nodeId = workItem?.requirementNodeId?.trim();
    const launchCardId = cardId;

    if (requirementId && nodeId && launchCardId) {
      const result = await runSkill.mutateAsync({
        cardId: launchCardId,
        nodeId,
        skillIds: selectedSkillIds,
        agentId: selectedAgentId,
        prompt: launchPrompt ?? '',
        launchPlatform,
        workItemId: workItem?.id,
      });
      if (!result.id) throw new Error('任务创建成功但未返回 taskId');
      return result.id;
    }

    if (workItem?.id) {
      const result = await createTask.mutateAsync({
        workItemId: workItem.id,
        skillIds: selectedSkillIds,
        agentIds: selectedAgentId ? [selectedAgentId] : undefined,
        prompt: launchPrompt ?? '',
        launchPlatform,
      });
      if (!result.id) throw new Error('任务创建成功但未返回 taskId');
      return result.id;
    }

    showNotification({
      type: 'warning',
      message: '缺少任务或节点信息，暂时无法创建执行任务',
    });
    return null;
  };

  const handleLaunch = async (tool: NormalizedGatewayTool) => {
    if (!gatewayConnected) {
      setSetupOpen(true);
      return;
    }
    if (!effectiveExecuteState.canExecute) {
      showNotification({
        type: 'warning',
        message: effectiveExecuteState.reason || '当前任务不可执行',
      });
      return;
    }
    if (hasBusyAction) return;

    // path `:cardId` 必须是 nodeCode；拿不到时走 /api/tasks，避免 UUID 触发 card not found
    const launchCardId = cardId;
    let createdTaskId: string | null = null;
    const attempt = { ...entryUsage, tool: tool.key, attempt_id: usageId() };
    setLaunchingPlatform(tool.launchPlatform);

    try {
      createdTaskId = await createTaskForPlatform(tool.launchPlatform);
      if (!createdTaskId) {
        trackUsage('local_launch_result', { ...attempt, result: 'fail', stage: 'prepare' });
        return;
      }

      await launchGatewayTask.mutateAsync({
        task_id: createdTaskId,
        platform: tool.launchPlatform,
        prompt: launchPrompt ?? '',
        reqId: requirementId || undefined,
        cardId: launchCardId || undefined,
        skillKey: selectedSkills[0]?.skillKey ?? '',
        folder: workingDir || undefined,
      });
      trackUsage('local_launch_result', { ...attempt, result: 'success' });
    } catch (error) {
      trackUsage('local_launch_result', { ...attempt, result: 'fail', stage: createdTaskId ? 'gateway' : 'prepare' });
      if (createdTaskId) {
        await updateTaskStatus
          .mutateAsync({ taskId: createdTaskId, status: 'failed' })
          .catch(() => undefined);
      }
      showErrorToast(error, '打开本地工具失败');
      return;
    } finally {
      setLaunchingPlatform(null);
    }
    showNotification({
      type: 'success',
      message: `已通过 ${tool.displayName} 打开`,
    });
    setMenuOpen(false);
  };

  /** 二级页统一的滚动列表区。 */
  const subPageList = (
    children: ReactNode,
    rowHeight: number = PANEL_ROW_HEIGHT.option,
  ) => (
    <div
      className="min-h-[80px] w-full overflow-y-auto px-[8px] py-[8px]"
      style={{ maxHeight: panelListMaxHeight(rowHeight) }}
    >
      {children}
    </div>
  );

  const agentPage = (
    <>
      <PanelSubPage
        title="选择 Agent"
        icon={<LocalToolsBotIcon />}
        onBack={backToMainPage}
      >
        {subPageList(
          <>
            <PanelRadioRow
              title="无"
              subtitle="不使用 AI 助手指令和绑定 Skill"
              checked={selectedAgentId === null}
              onSelect={() => handleSelectAgent(null)}
            />
            {agentsLoading ? (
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
          </>,
        )}
      </PanelSubPage>
      <PanelFooter
        confirmLabel="确认"
        onCancel={cancelSubPage}
        onConfirm={backToMainPage}
      />
    </>
  );

  const skillPage = (
    <>
      <PanelSubPage
        title="选择 Skill"
        icon={<LocalToolsSkillsIcon />}
        onBack={backToMainPage}
      >
        <div className="w-full px-[8px] pt-[8px]">
          <SearchInput
            size="sm"
            placeholder="搜索Skill名称或描述"
            value={skillSearch}
            onChange={(event) => setSkillSearch(event.currentTarget.value)}
            className="w-full"
          />
        </div>
        {subPageList(
          <>
            <PanelCheckRow
              title="无"
              subtitle="AI工具自主选择可用的Skill"
              checked={selectedSkillIds.length === 0}
              ariaLabel="不选择 Skill"
              onToggle={handleClearSkills}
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

            {skillsQuery.hasNextPage ? (
              <button
                type="button"
                disabled={skillsQuery.isFetchingNextPage}
                className="mt-1 w-full rounded-[6px] py-2 text-center text-[12px] font-medium text-[var(--color-text-text-secondary,#84888c)] hover:bg-[var(--color-cmpt-button-soft,#f5f6f7)] disabled:opacity-50"
                onClick={() => void skillsQuery.fetchNextPage()}
              >
                {skillsQuery.isFetchingNextPage ? '加载中…' : '显示更多'}
              </button>
            ) : null}
          </>,
        )}
      </PanelSubPage>
      <PanelFooter
        confirmLabel="确认"
        onCancel={cancelSubPage}
        onConfirm={backToMainPage}
      />
    </>
  );

  const atTopDir = browsePath === '/' || browsePath === '~';
  const workdirPage = (
    <>
      <PanelSubPage
        title={browsePath || '选择目录'}
        icon={<LocalToolsDirectoryIcon className="size-[16px]" />}
        backLabel={atTopDir ? '返回' : '返回上一层'}
        // 箭头逐级上跳；已在最顶层时等同于「取消」，退回主面板
        onBack={() => {
          if (atTopDir) {
            cancelSubPage();
            return;
          }
          loadDir(parentPath(browsePath));
        }}
      >
        {/* 暂时隐藏路径导航行：与标题栏的路径、返回箭头、目录图标重复，
            返回上层改由 Footer 的「取消」退出面板。恢复时放开下面整段。
        <div className="flex w-full items-center gap-1 px-[16px] pt-[12px]">
          <button
            type="button"
            className="inline-flex size-7 items-center justify-center rounded-full text-[var(--color-text-text-secondary,#84888c)] hover:bg-[var(--color-cmpt-button-soft,#f5f6f7)] disabled:opacity-40"
            disabled={browsePath === '/' || browsePath === '~'}
            onClick={() => loadDir(parentPath(browsePath))}
            aria-label="返回上层"
          >
            <svg width="12" height="12" viewBox="0 0 12 12" fill="none" aria-hidden>
              <path
                d="M7.5 2.5L4 6L7.5 9.5"
                stroke="currentColor"
                strokeWidth="1.2"
                strokeLinecap="round"
                strokeLinejoin="round"
              />
            </svg>
          </button>
          <button
            type="button"
            className="inline-flex size-7 items-center justify-center rounded-full text-[var(--color-text-text-secondary,#84888c)] hover:bg-[var(--color-cmpt-button-soft,#f5f6f7)]"
            onClick={() => loadDir('~')}
            aria-label="回到首页目录"
          >
            <LocalToolsDirectoryIcon className="size-4" />
          </button>
          <span
            className="min-w-0 flex-1 truncate text-[12px] text-[var(--color-text-text-secondary,#84888c)]"
            title={browsePath}
          >
            {browsePath}
          </span>
          {workingDir ? (
            <button
              type="button"
              className="shrink-0 text-[12px] text-[var(--color-text-text-tertiary,#a0a3a7)] hover:text-[var(--app-danger)]"
              onClick={() => handlePickWorkingDir('')}
            >
              清除
            </button>
          ) : null}
        </div>
        */}
        {subPageList(
          fsListMutation.isPending ? (
            <div className="flex items-center justify-center gap-2 py-10 text-[12px] text-[var(--color-text-text-tertiary,#a0a3a7)]">
              <Loading size={16} />
              加载中
            </div>
          ) : entries.length === 0 ? (
            <EmptyState
              label={fsListMutation.isError ? '加载失败' : '空目录'}
              className="px-3 py-8"
            />
          ) : (
            entries.map((entry) => (
              <button
                key={entry.path}
                type="button"
                className="flex w-full items-center gap-[8px] rounded-[6px] border-0 bg-transparent p-[8px] text-left hover:bg-[var(--color-cmpt-button-soft,#f5f6f7)]"
                onClick={() => loadDir(entry.path)}
              >
                <span
                  aria-hidden
                  className="inline-flex size-[20px] shrink-0 items-center justify-center text-[var(--color-text-text-brand,#0068ff)]"
                >
                  <LocalToolsDirectoryIcon />
                </span>
                <span className="min-w-px flex-1 truncate text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)]">
                  {entry.name}
                </span>
              </button>
            ))
          ),
          PANEL_ROW_HEIGHT.directory,
        )}
      </PanelSubPage>
      <PanelFooter
        confirmLabel="确认"
        onCancel={cancelSubPage}
        onConfirm={() => handlePickWorkingDir(browsePath)}
      />
    </>
  );

  // 只选 1 个时直接显示 Skill 名称（过长以 … 截断），多选仍显示数量
  const singleSkillName =
    selectedSkillIds.length === 1
      ? selectedSkills[0]?.displayName || selectedSkills[0]?.name || ''
      : '';
  const skillsTag = singleSkillName
    ? <OptionTag text={singleSkillName} tone="success" maxWidth={SKILL_TAG_MAX_WIDTH} />
    : selectedSkillIds.length
      ? <OptionTag text={`${selectedSkillIds.length}个`} tone="success" />
      : <OptionTag text="自动" tone="success" />;

  const agentTag = selectedAgent
    ? <OptionTag text={selectedAgent.name} tone="success" />
    : <OptionTag text="未选" tone="muted" />;

  const workdirTag = workingDir
    ? <OptionTag text={truncatePath(basename(workingDir) || workingDir, 16)} tone="success" />
    : <OptionTag text="未选" tone="muted" />;

  const multicaSpacePage = (multica: MulticaToolState) => (
    <>
      <PanelSubPage title="选择空间" onBack={backToMainPage}>
        {subPageList(
          multica.workspacesLoading ? (
            <div className="flex items-center justify-center gap-2 px-3 py-8 text-[12px] text-[var(--color-text-text-tertiary,#a0a3a7)]">
              <Loading size={16} />
              加载中
            </div>
          ) : multica.workspaces.length === 0 ? (
            <div className="px-3 py-6 text-center text-[12px] text-[var(--color-text-text-tertiary,#a0a3a7)]">
              暂无空间
            </div>
          ) : (
            multica.workspaces.map((resource) => (
              <PanelRadioRow
                key={resource.id}
                title={multica.resourceName(resource)}
                checked={multica.workspace?.id === resource.id}
                onSelect={() => multica.selectWorkspace(resource)}
              />
            ))
          ),
        )}
      </PanelSubPage>
      <PanelFooter
        confirmLabel="确认"
        confirmDisabled={!multica.workspace}
        onCancel={backToMainPage}
        onConfirm={backToMainPage}
      />
    </>
  );

  const multicaAgentPage = (multica: MulticaToolState) => (
    <>
      <PanelSubPage title="选择 Agent" onBack={backToMainPage}>
        {subPageList(
          !multica.workspace ? (
            <div className="px-3 py-6 text-center text-[12px] text-[var(--color-text-text-tertiary,#a0a3a7)]">
              请先选空间
            </div>
          ) : multica.agentsLoading ? (
            <div className="flex items-center justify-center gap-2 px-3 py-8 text-[12px] text-[var(--color-text-text-tertiary,#a0a3a7)]">
              <Loading size={16} />
              加载中
            </div>
          ) : multica.agents.length === 0 ? (
            <div className="px-3 py-6 text-center text-[12px] text-[var(--color-text-text-tertiary,#a0a3a7)]">
              暂无 Agent
            </div>
          ) : (
            multica.agents.map((resource) => (
              <PanelRadioRow
                key={resource.id}
                title={multica.resourceName(resource)}
                checked={multica.agent?.id === resource.id}
                onSelect={() => multica.selectAgent(resource)}
              />
            ))
          ),
        )}
      </PanelSubPage>
      <PanelFooter
        confirmLabel="确认"
        confirmDisabled={!multica.agent}
        onCancel={backToMainPage}
        onConfirm={backToMainPage}
      />
    </>
  );

  const multicaSections = (multica: MulticaToolState) => (
    <>
      <PanelSection label="空间">
        <OptionCard
          icon={<LocalToolsSpaceIcon />}
          title={multica.workspace ? '已选空间' : '选择空间'}
          subtitle={multica.workspace ? '可点击更换' : '选完后加载Agent'}
          tag={
            multica.workspace ? (
              <OptionTag text={multica.workspace.name} tone="success" />
            ) : (
              <OptionTag text="未选" tone="muted" />
            )
          }
          onClick={() => {
            multica.refreshWorkspaces();
            setPanelPage('multica-space');
          }}
        />
      </PanelSection>
      <PanelSection label="Agent">
        <OptionCard
          icon={<LocalToolsBotIcon />}
          title={multica.agent ? '已选Agent' : '选择Agent'}
          subtitle={multica.workspace ? '基于当前空间' : '请先选空间'}
          disabled={!multica.workspace}
          tag={
            multica.agent ? (
              <OptionTag text={multica.agent.name} tone="success" />
            ) : (
              <OptionTag text="未选" tone={multica.workspace ? 'muted' : 'disabled'} />
            )
          }
          onClick={() => {
            multica.refreshAgents();
            setPanelPage('multica-agent');
          }}
        />
      </PanelSection>
    </>
  );

  const buildMainPage = (multica: MulticaToolState) => (
    <>
      <PanelBody>
        <PanelSection label="工具">
          {toolOptions.length === 0 ? (
            <button
              type="button"
              className="flex h-[32px] items-center rounded-[6px] bg-[var(--color-cmpt-input,#f5f6f7)] px-[12px] text-[14px] text-[var(--color-text-text-secondary,#84888c)]"
              onClick={() => setSetupOpen(true)}
            >
              未发现已安装的本地工具
            </button>
          ) : (
            <div role="radiogroup" aria-label="工具" className="flex shrink-0 flex-wrap items-start gap-[8px]">
              {toolOptions.map((option) => (
                <ToolChip
                  key={option.key}
                  label={option.label}
                  shortcut={option.shortcut}
                  checked={selectedToolKey === option.key}
                  disabled={hasBusyAction}
                  onSelect={() => handleSelectTool(option.key, multica)}
                />
              ))}
            </div>
          )}
        </PanelSection>

        {isMulticaSelected ? (
          multicaSections(multica)
        ) : (
          <>
            {!hideSkillAndCopyPrompt ? (
              <PanelSection label="上下文">
                <div className="flex w-full shrink-0 items-start gap-[8px]">
                  <OptionCard
                    fill
                    icon={<LocalToolsSkillsIcon />}
                    title="Skills"
                    subtitle="点击配置Skill"
                    tag={skillsTag}
                    onClick={openSkillPanel}
                  />
                  <OptionCard
                    fill
                    icon={<LocalToolsBotIcon />}
                    title="Agent"
                    subtitle="点击配置Agent"
                    tag={agentTag}
                    onClick={openAgentPanel}
                  />
                </div>
              </PanelSection>
            ) : null}

            <PanelSection label="工程">
              <OptionCard
                icon={<LocalToolsDirectoryIcon />}
                title="目录"
                subtitle="未选择时仍可执行打开"
                tag={workdirTag}
                onClick={openWorkdirPanel}
              />
            </PanelSection>
          </>
        )}
      </PanelBody>

      {isMulticaSelected ? (
        multica.bound ? (
          <PanelFooter
            confirmLabel="打开 Multica Issue"
            confirmDisabled={!multica.boundIssueUrl}
            onCancel={() => setMenuOpen(false)}
            onConfirm={() => {
              if (!multica.boundIssueUrl) return;
              setMenuOpen(false);
              trackUsage('multica_bound_open', { ...entryUsage, placement: 'menu' });
              window.open(multica.boundIssueUrl, '_blank', 'noopener,noreferrer');
            }}
          />
        ) : (
          <PanelFooter
            confirmLabel="在Multica中打开"
            confirmDisabled={!multica.workspace || !multica.agent}
            busy={multica.creating}
            onCancel={() => setMenuOpen(false)}
            onConfirm={multica.createIssue}
          />
        )
      ) : (
        <PanelFooter
          confirmLabel={launchButtonLabel}
          confirmDisabled={!selectedTool}
          busy={hasBusyAction}
          busyLabel="启动中…"
          onCancel={() => setMenuOpen(false)}
          onConfirm={() => {
            if (selectedTool) void handleLaunch(selectedTool);
          }}
        />
      )}
    </>
  );

  const mainButtonEl = (
    // gate-ui Button：只按设计稿钉几何（h/px/fz/radius/图标间距），
    // 配色与 hover/active 全部交给 type="primary" 的组件规则，不再自定义。
    // 不能用 disabled —— 置灰后仍要接住点击给出不可执行原因。
    <GateButton
      htmlType="button"
      type="primary"
      size="sm"
      h={30}
      px={12}
      fz={13}
      radius={99}
      // 设计稿 6383:8201 的图标与文字间距是 6，组件默认值更宽
      styles={{ section: { marginInlineEnd: 6 } }}
      leftSection={
        // 不写死颜色：图标是 currentColor，跟随按钮文字色（含 hover 态）
        <IconSlot>
          <LocalToolsBriefcaseIcon />
        </IconSlot>
      }
      className={`local-tools-header-trigger shrink-0 ${
        effectiveExecuteState.canExecute ? 'cursor-pointer' : 'cursor-not-allowed opacity-50'
      }`}
      aria-label={needsGatewaySetup ? '配置本地工具' : '本地工具'}
      aria-expanded={menuOpen}
      aria-disabled={!effectiveExecuteState.canExecute}
      onClick={(event) => {
        // 权限优先于代理配置：没有执行权限时连配置弹窗也不该弹
        if (!effectiveExecuteState.canExecute) {
          trackUsage('local_tool_blocked', { ...entryUsage, reason: 'disabled' });
          // 阻止事件冒泡到 Popover 的 trigger onClick，避免打开菜单
          event.preventDefault();
          event.stopPropagation();
          suppressNextMenuOpenRef.current = true;
          showNotification({
            type: 'warning',
            message: effectiveExecuteState.reason || '当前任务不可执行',
          });
          return;
        }
        if (needsGatewaySetup) {
          trackUsage('local_tool_blocked', { ...entryUsage, reason: 'gateway_setup' });
          // 未配置代理时不展开面板，直接进配置弹窗
          event.preventDefault();
          event.stopPropagation();
          suppressNextMenuOpenRef.current = true;
          setSetupOpen(true);
        }
      }}
    >
      {needsGatewaySetup ? '配置本地工具' : '本地工具'}
    </GateButton>
  );

  const buildContent = (multica: MulticaToolState) => (
    <PanelShell>
      {panelPage === 'skill'
        ? skillPage
        : panelPage === 'agent'
          ? agentPage
          : panelPage === 'workdir'
            ? workdirPage
            : panelPage === 'multica-space'
              ? multicaSpacePage(multica)
              : panelPage === 'multica-agent'
                ? multicaAgentPage(multica)
                : buildMainPage(multica)}
    </PanelShell>
  );

  return (
    <MulticaToolController
      enabled={SHOW_MULTICA_PLATFORM}
      workItem={workItem}
      currentUserId={currentUserId}
      menuOpen={menuOpen}
      active={isMulticaSelected}
      onActivate={() => setSelectedToolKey(MULTICA_TOOL_KEY)}
      onCloseMenu={() => setMenuOpen(false)}
    >
      {({ state: multica, dialogs }) => (
        <>
          <Popover
            mode="click"
            position="bottom-end"
            // 30px 按钮比居中对齐的 28px 复制按钮低 1px，补偿面板间距。
            offset={3}
            withinPortal
            // 需求预览抽屉 overlay/content ≈ 1002/1003；原先 zIndex=40 会被挡在后面
            zIndex={1400}
            opened={menuOpen}
            onOpenChange={(open) => {
              // 硬门禁：无权限时无论 ref 是否已被消费都不展开面板
              if (open && !effectiveExecuteState.canExecute) return;
              if (open && suppressNextMenuOpenRef.current) {
                suppressNextMenuOpenRef.current = false;
                return;
              }
              setMenuOpen(open);
              if (!open) {
                setPanelPage(null);
                subPageSnapshotRef.current = null;
                setSkillSearch('');
              }
            }}
            content={buildContent(multica)}
          >
            <div className="inline-flex">
              {/* Tooltip 在面板/弹窗打开期间整体不渲染：盖上来之后按钮收不到
                  mouseleave，仅靠 disabled 收不回已显示的浮层，必须卸载组件。
                  zIndex 1500 是为了压过执行页抽屉(1002/1003)和本面板(1400)。 */}
              {menuOpen || setupOpen ? (
                mainButtonEl
              ) : (
                <Tooltip label={mainButtonTip} zIndex={1500}>
                  {mainButtonEl}
                </Tooltip>
              )}
            </div>
          </Popover>
          {dialogs}
          <GatewaySetupModal
            open={setupOpen}
            config={gatewayConfigQuery.data}
            onClose={() => setSetupOpen(false)}
          />
        </>
      )}
    </MulticaToolController>
  );
}
