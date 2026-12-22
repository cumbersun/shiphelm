import { showNotification } from '@gate/gate-ui';
import {
    getGatewayProxyState,
    getLaunchableGatewayTools,
    resolveLocalGatewayUrl,
    useGatewayConfigQuery,
    useGatewayStatusQuery,
} from '@/api/gatewayApi';
import {
    fetchTaskRenderedPrompt,
    useCreateTaskMutation,
    useRunSkillMutation,
    useUpdateTaskStatusMutation,
} from '@/api/requirementApi';
import type { Requirement, WorkItem } from '@/types/requirementWorkflow';
import {
    buildLocalToolTaskPromptText,
    type LocalToolPromptAgentSummary,
    type LocalToolPromptSkillSummary,
} from '../cursorDeeplink';

/**
 * 「本地工具」建任务与 Prompt 渲染的共用逻辑。
 *
 * 面板（选工具后启动）和右侧工具栏的「复制 Prompt」都要走同一条链路：
 * 建任务 → 取后端渲染的 prompt → 失败时把任务置为 failed。
 * 两处的 Skill / Agent 选择互相独立，所以选择状态留在各自组件里，这里只收口调用。
 */

/** 建任务 path `:cardId` 只认 nodeCode，禁止把 requirementNodeId(UUID) 塞进去。 */
export function resolveLaunchCardId(
  workItem: WorkItem,
  requirement?: Requirement,
): string {
  const fromWorkItem = workItem.nodeCode?.trim();
  if (fromWorkItem) return fromWorkItem;

  const nodeId = workItem.requirementNodeId?.trim();
  if (!nodeId || !requirement?.cards) return '';

  for (const [key, card] of Object.entries(requirement.cards)) {
    const cardNodeId = (card.requirementNodeId || card.nodeId || '').trim();
    if (cardNodeId === nodeId) {
      return (card.nodeCode || key || '').trim();
    }
  }
  return '';
}

interface UseLocalToolTaskOptions {
    requirementId: string;
    requirement?: Requirement;
    workItem?: WorkItem;
    /** 建任务时携带的业务 prompt（Bug 详情等场景） */
    launchPrompt?: string;
    /** 建任务 path `:cardId` 只认 nodeCode */
    cardId: string;
}

export interface CreateLocalToolTaskInput {
    skillIds: string[];
    agentId: string | null;
    launchPlatform?: string;
}

export function useLocalToolTask({
    requirementId,
    workItem,
    launchPrompt,
    cardId,
}: UseLocalToolTaskOptions) {
    const gatewayConfigQuery = useGatewayConfigQuery();
    const gatewayUrl = resolveLocalGatewayUrl(gatewayConfigQuery.data?.gateway_url);
    const gatewayStatusQuery = useGatewayStatusQuery(gatewayUrl);
    const runSkill = useRunSkillMutation(requirementId);
    const createTask = useCreateTaskMutation();
    const updateTaskStatus = useUpdateTaskStatusMutation();

    const installedTools = getLaunchableGatewayTools(gatewayStatusQuery.data);

    // 与「本地工具」按钮同一判定：代理未连通时入口要先引导去配置
    const gatewayChecking =
        gatewayStatusQuery.isFetching &&
        !gatewayStatusQuery.data &&
        !gatewayStatusQuery.isError;
    const gatewayConnected =
        getGatewayProxyState(gatewayStatusQuery.data, {
            checking: gatewayChecking,
            unavailable: gatewayStatusQuery.isError,
        }) === 'connected';
    const needsGatewaySetup = !gatewayConnected && !gatewayChecking;

    /** 建任务；缺少节点信息时提示并返回 null。 */
    const createTaskForPlatform = async ({
        skillIds,
        agentId,
        launchPlatform,
    }: CreateLocalToolTaskInput): Promise<string | null> => {
        const nodeId = workItem?.requirementNodeId?.trim();

        if (requirementId && nodeId && cardId) {
            const result = await runSkill.mutateAsync({
                cardId,
                nodeId,
                skillIds,
                agentId,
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
                skillIds,
                agentIds: agentId ? [agentId] : undefined,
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

    /** 优先用后端渲染的 prompt，取不到再退回本地拼装。 */
    const buildRenderedPrompt = async (
        taskId: string,
        selectedSkills: LocalToolPromptSkillSummary[],
        selectedAgent?: LocalToolPromptAgentSummary,
        launchPlatform?: string,
    ): Promise<string> => {
        const prompt = await fetchTaskRenderedPrompt(taskId, {
            platform: launchPlatform || installedTools[0]?.launchPlatform,
            gatewayVersion: gatewayStatusQuery.data?.gateway_version,
        }).catch(() => '');

        if (prompt) return prompt;

        return buildLocalToolTaskPromptText({ taskId, selectedSkills, selectedAgent });
    };

    const markTaskFailed = async (taskId: string) => {
        await updateTaskStatus
            .mutateAsync({ taskId, status: 'failed' })
            .catch(() => undefined);
    };

    return {
        gatewayConfigQuery,
        gatewayUrl,
        gatewayStatusQuery,
        installedTools,
        gatewayConnected,
        needsGatewaySetup,
        createTaskForPlatform,
        buildRenderedPrompt,
        markTaskFailed,
    };
}
