export interface CursorLaunchTask {
  taskId: string;
  launchUrl: string;
}

export interface CursorPromptSkillSummary {
  name: string;
  skillKey: string;
}

export interface LocalToolPromptSkillSummary {
  name: string;
  skillKey: string;
}

export interface LocalToolPromptAgentSummary {
  name: string;
  instruction?: string;
}

export const CODRIVER_PROTOCOL = 'codriver';

export function buildLocalToolTaskPromptText(options: {
  taskId: string;
  userPrompt?: string;
  selectedSkills?: LocalToolPromptSkillSummary[];
  selectedAgent?: LocalToolPromptAgentSummary;
}): string {
  const { taskId, userPrompt, selectedSkills = [], selectedAgent } = options;
  const lines = [
    `任务：执行平台任务 \`${taskId}\`。`,
    '',
    '角色与目标：',
    '- 你是本地工具中的执行 Agent。',
    '- 请使用已安装的 `gate-codriver-cli` Skill，通过 `codriver-gateway` 本地代理 CLI 与 GateAI 平台交互。',
    '- 你的输出面向平台用户和后续接手的开发者，必须让任务状态、执行过程和生成产物可追踪。',
    '',
    '必须完成：',
    '1. 按 `gate-codriver-cli` Skill 说明拉取任务详情，并读取 `business_context`、`skill_key`、`expected_output`。',
    '2. 先使用 `business_context` 中的 Codrive 外部 ID 调用 Nexus MCP `context_snapshot` 获取上下文；需要正文时使用 `get_text(textHandle)`，需要关系时使用 `get_neighbors`。',
    '3. 如果 task 级对象因 webhook/index lag 暂不可用，调用 `search_health` 后按 `business_context.related_objects` 和 `business_context.relations` 中的上游对象重试；仍失败时说明 Nexus 同步未完成或外部映射缺失。',
    '4. 根据 Nexus MCP 上下文、任务详情和补充要求执行任务。',
    '5. 上传产物，并在提交任务结果时关联 `artifact_id`；产物已上传时用 `--result-text` 提交简短摘要，不要创建 `.task-result-*` 等临时文件。',
    '6. 失败时也必须提交任务结果，说明已执行步骤、失败点和建议后续操作。',
    '',
    '执行约束：',
    '- 禁止为了测试连通性调用 CLI 或 curl；所有调用必须服务真实任务。',
    '- 禁止使用非 Nexus MCP 的旧上下文源、全文搜索、trace 文档或 Codrive task payload 正文作为可引用事实。',
    '- 禁止默认执行列表第一项；须根据任务上下文、`skill_key` 和 `expected_output` 选型。',
    '- 代码类任务必须先阅读现有代码，再做最小必要改动并运行必要验证。',
    '- 调研类任务只输出报告，不改业务代码。',
  ];

  if (selectedAgent) {
    lines.push('', '本次使用 Agent：', `- ${selectedAgent.name.trim() || '未命名 Agent'}`);
    if (selectedAgent.instruction?.trim()) lines.push('Agent 指令：', selectedAgent.instruction.trim());
    if (selectedSkills.length > 0) {
      lines.push('Agent 额外 Skill：');
      selectedSkills.forEach((skill) => {
        const skillName = skill.name?.trim() || skill.skillKey?.trim() || '未命名 Skill';
        const suffix = skill.skillKey?.trim() ? `（${skill.skillKey.trim()}）` : '';
        lines.push(`- ${skillName}${suffix}`);
      });
    }
  } else if (selectedSkills.length > 0) {
    lines.push('', '本次需优先参考并执行 Skill：');
    selectedSkills.forEach((skill) => {
      const skillName = skill.name?.trim() || skill.skillKey?.trim() || '未命名 Skill';
      const suffix = skill.skillKey?.trim() ? `（${skill.skillKey.trim()}）` : '';
      lines.push(`- ${skillName}${suffix}`);
    });
  }

  if (userPrompt?.trim()) {
    lines.push('', '补充要求：', userPrompt.trim());
  }

  return lines.join('\n');
}

export function buildCursorTaskPromptText(
  taskId: string,
  userPrompt?: string,
  selectedSkill?: CursorPromptSkillSummary,
): string {
  return buildLocalToolTaskPromptText({
    taskId,
    userPrompt,
    selectedSkills: selectedSkill ? [selectedSkill] : [],
  });
}

export function buildCursorTaskLaunchUrl(
  taskId: string,
  userPrompt?: string,
  selectedSkill?: CursorPromptSkillSummary,
): string {
  return `https://cursor.com/link/prompt?text=${encodeURIComponent(buildCursorTaskPromptText(taskId, userPrompt, selectedSkill))}`;
}

export function createCursorLaunchTask(prefix: string): CursorLaunchTask {
  const taskId = `${prefix}-${Date.now()}`;
  return {
    taskId,
    launchUrl: buildCursorTaskLaunchUrl(taskId),
  };
}

/** GateAI Cursor 插件：将提示词传入工作区 Prompt（deeplink） */
export function buildCursorWorkspacePromptOpenUrl(text: string): string {
  return `cursor://gateai.cursor-workspace-prompt/open?text=${encodeURIComponent(text)}`;
}

export function buildCodriverOpenUrl(path?: string): string {
  const normalizedPath = path?.trim()
    ? (path.startsWith('/') ? path : `/${path}`)
    : '';
  const params = new URLSearchParams();
  if (normalizedPath) {
    params.set('path', normalizedPath);
  }
  const query = params.toString();
  return `${CODRIVER_PROTOCOL}://open${query ? `?${query}` : ''}`;
}

export function openDeeplinkInNewWindow(url: string) {
  const popup = window.open('', '_blank');

  if (popup) {
    popup.opener = null;
    popup.location.href = url;
    return;
  }

  window.location.href = url;
}

/** 通过隐藏 <a> 触发自定义协议（如 cursor://），不会打开空白浏览器窗口 */
export function openCustomProtocolUrl(url: string) {
  console.info('[codriver] openCustomProtocolUrl', { url });
  const a = document.createElement('a');
  a.href = url;
  a.style.display = 'none';
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
}

export function probeCustomProtocolUrl(url: string, timeoutMs = 1200): Promise<boolean> {
  console.info('[codriver] probeCustomProtocolUrl:start', { url, timeoutMs });
  return new Promise((resolve) => {
    let settled = false;
    let timer = 0;
    const finish = (detected: boolean) => {
      if (settled) return;
      settled = true;
      window.clearTimeout(timer);
      document.removeEventListener('visibilitychange', onVisibilityChange);
      window.removeEventListener('blur', onBlur);
      console.info('[codriver] probeCustomProtocolUrl:finish', {
        url,
        detected,
        visibilityState: document.visibilityState,
      });
      resolve(detected);
    };
    const onVisibilityChange = () => {
      console.info('[codriver] probeCustomProtocolUrl:visibilitychange', {
        url,
        visibilityState: document.visibilityState,
      });
      if (document.visibilityState === 'hidden') {
        finish(true);
      }
    };
    const onBlur = () => {
      console.info('[codriver] probeCustomProtocolUrl:blur', { url });
      finish(true);
    };

    document.addEventListener('visibilitychange', onVisibilityChange);
    window.addEventListener('blur', onBlur, { once: true });
    timer = window.setTimeout(() => finish(document.visibilityState === 'hidden'), timeoutMs);
    openCustomProtocolUrl(url);
  });
}
