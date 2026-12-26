import { shouldPollGatewayTaskProgress, waitForGatewayTaskLaunch } from './gatewayLaunchProgress';
import { authorizeLegacyGatewayRequest } from './gatewayLegacyAuth';
export { shouldPollGatewayTaskProgress } from './gatewayLaunchProgress';
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCurrentUserStore } from "@/store/useCurrentUserStore";
import { request } from "@/utils/request";
export const DEFAULT_GATEWAY_URL = "http://127.0.0.1:18082";
export const LOCAL_GATEWAY_STATUS_REFRESH_EVENT = "codriver:gateway-status-refresh";
// Installation reads the environment's configured command; binding is separate.
export async function fetchGatewayConfig(): Promise<GatewayConfigData> {
  const { data } = await request.get<GatewayConfigData>("/api/gateway/config");
  return data;
}
export interface GatewayBindingCommandData {
  bind_command: string;
  install_token?: string;
  backend_url?: string;
  expires_in: number;
}
export async function createGatewayBindingCommand(): Promise<GatewayBindingCommandData> {
  const { data } = await request.post<{
    install_command: string;
    install_token?: string;
    backend_url?: string;
  }>("/api/execution/local-gateway/install-token", {});
  return {
    bind_command: data.install_command,
    install_token: data.install_token,
    backend_url: data.backend_url,
    expires_in: 600,
  };
}

export interface LocalGatewayDeviceSummary {
  gateway_id: string;
  device_name: string;
  platform: string;
  arch: string;
  version?: string;
  online: boolean;
  revoked: boolean;
  bound_at: string;
  last_seen_at?: string | null;
  revoked_at?: string | null;
}

export interface LocalGatewayDeviceListResponse {
  items: LocalGatewayDeviceSummary[];
  total: number;
}

export async function fetchLocalGatewayDevices(): Promise<LocalGatewayDeviceListResponse> {
  const { data } = await request.get<LocalGatewayDeviceListResponse>(
    "/api/execution/local-gateway/devices",
  );
  return {
    items: data?.items ?? [],
    total: data?.total ?? data?.items?.length ?? 0,
  };
}

export async function revokeLocalGatewayDevice(
  deviceId: string,
): Promise<LocalGatewayDeviceSummary> {
  const { data } = await request.post<LocalGatewayDeviceSummary>(
    `/api/execution/local-gateway/devices/${encodeURIComponent(deviceId)}/revoke`,
    {},
    { skipErrorToast: true },
  );
  return data;
}
const GATEWAY_STATUS_REFETCH_INTERVAL_MS = 30_000;
const GATEWAY_USAGE_REFETCH_INTERVAL_MS = 5 * 60_000;

export interface GatewayConfigData {
  fatal_version?: string;
  update_command?: string;
  environment?: { id: string; name: string; backend_url: string; origins: string[] };
	latest_version?: string;
  gateway_url?: string;
  install_command?: string;
  uninstall_command?: string;
}

export interface GatewayPlatformStatus {
  name: string;
  status: string;
  mode?: string;
}

export interface NexusMCPStatusData {
    status: string;
    error?: string;
    host_configured: boolean;
    token_configured: boolean;
}

export interface GatewayStatusData {
    maintenance_protocol?: number;
    enabled: boolean;
    gateway_version?: string;
    latest_version?: string;
    warn_version?: string;
    fatal_version?: string;
    warn_message?: string;
    fatal_message?: string;
    platforms?: GatewayPlatformStatus[];
    nexus_cli?: NexusCLIStatusData;
    nexus_mcp?: NexusMCPStatusData;
}

export interface NexusCLIStatusData {
  status: 'installed' | 'not_installed' | 'error' | string;
  version?: string;
  error?: string;
}

export interface NexusCLILoginTokenData {
  email: string;
  loginToken: string;
  expiresAt: number;
  ttlSeconds: number;
}

export interface GatewayEnableData {
  enabled: boolean;
}

export interface GatewayUpgradeRequest {
  resource_type: "cli" | "skill" | "mcp";
  resource_id?: string;
}

export interface GatewayUpgradeData {
  resource_type: string;
  task_id?: string;
}

export interface GatewayLaunchRequest {
  platform: string;
  task_id: string;
  prompt: string;
  session_action?: "focus" | "continue";
  /** 新执行记录续用的历史 task 会话；task_id 仍是本次新执行记录 */
  session_task_id?: string;
  reqId?: string;
  cardId?: string;
  skillKey?: string;
  folder?: string;
}

/**
 * 旧版本地代理只识别基础平台名（例如 codex），新版才区分 -cli/-gui。
 * 仅用于收到“不支持平台”错误后的兼容重试，正常请求仍保留精确模式。
 */
export function getLegacyGatewayPlatform(platform: string): string | null {
  const normalized = platform.trim().toLowerCase();
  if (normalized.endsWith("-gui") || normalized.endsWith("-cli")) {
    return normalized.slice(0, normalized.lastIndexOf("-"));
  }
  return null;
}

function shouldRetryLegacyGatewayPlatform(error: unknown): boolean {
  const message = error instanceof Error ? error.message : String(error ?? "");
  return /不支持的平台|unsupported platform|unknown platform|invalid platform|404/i.test(message);
}

export interface GatewayWorkspaceData {
  card_id: string;
  working_dir: string;
}

export interface FsEntry {
  name: string;
  type: "dir" | "file" | "symlink";
  path: string;
  target?: string;
  mtime?: string;
  mode?: string;
  children?: FsEntry[];
}

export interface FsListData {
  cwd: string;
  count: number;
  children: FsEntry[];
}

export interface GatewayLaunchData {
  task_id: string;
  message: string;
  action?: "launched" | "launching" | "focused" | "continued";
}

export interface GatewaySkillInstallStatus {
  skill_key: string;
  name: string;
  status: string;
  error?: string;
}

export interface GatewayTaskProgressData {
  task_id: string;
  status: string;
  stage: "initializing" | "executing" | "completed" | string;
  progress: number;
  platform: string;
  started_at?: string;
  error?: string;
  skill_installs?: GatewaySkillInstallStatus[];
}

export interface NormalizedGatewayTool {
  key: string;
  displayName: string;
  launchPlatform: string;
  mode: "cli" | "gui";
  installed: boolean;
  raw: GatewayPlatformStatus;
  order: number;
}

export type GatewayProxyState =
  | "checking"
  | "unconfigured"
  | "connected"
  | "interrupted";

interface ApiEnvelope<T> {
  code?: number;
  message?: string;
  data?: T;
}

const PLATFORM_ORDER = [
  "cursor-gui",
  "claude-gui",
  "codex-gui",
  "cursor-cli",
  "claude-cli",
  "codex-cli",
];

export function normalizeGatewayUrl(url?: string | null): string {
  const raw = (url || DEFAULT_GATEWAY_URL).trim();
  return raw.replace(/\/+$/, "");
}

export function resolveLocalGatewayUrl(configuredUrl?: string | null): string {
  if (typeof window === "undefined") {
    return normalizeGatewayUrl(configuredUrl || DEFAULT_GATEWAY_URL);
  }
  return normalizeGatewayUrl(window.aicpDesktop?.gatewayBaseUrl || configuredUrl || DEFAULT_GATEWAY_URL);
}

async function readGatewayEnvelope<T>(response: Response): Promise<T> {
  const payload = (await response.json().catch(() => ({}))) as
    | ApiEnvelope<T>
    | T;
  const maybeEnvelope = payload as ApiEnvelope<T>;
  if (!response.ok) {
    throw new Error(
      maybeEnvelope.message || `本地代理请求失败（${response.status}）`,
    );
  }
  if (
    maybeEnvelope &&
    typeof maybeEnvelope === "object" &&
    "code" in maybeEnvelope
  ) {
    if (maybeEnvelope.code === 200 || maybeEnvelope.code === 201) {
      return maybeEnvelope.data as T;
    }
    throw new Error(maybeEnvelope.message || "本地代理请求失败");
  }
  return payload as T;
}

/** 与平台 request 拦截器一致：有登录用户时附带 X-User-Id。 */
function buildLocalGatewayHeaders(
  extra?: HeadersInit,
): Record<string, string> {
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
  };
  if (extra) {
    if (extra instanceof Headers) {
      extra.forEach((value, key) => {
        headers[key] = value;
      });
    } else if (Array.isArray(extra)) {
      for (const [key, value] of extra) {
        headers[key] = value;
      }
    } else {
      Object.assign(headers, extra);
    }
  }
  // 调用方显式传入时不覆盖
  const hasUserId = Object.keys(headers).some(
    (key) => key.toLowerCase() === "x-user-id",
  );
  if (!hasUserId) {
    const userId = useCurrentUserStore.getState().user?.userId;
    if (userId) {
      headers["X-User-Id"] = userId;
    }
  }
  return headers;
}

export async function fetchLocalGateway<T>(
  gatewayUrl: string,
  path: string,
  init: RequestInit = {},
  timeoutMs = 5000,
): Promise<T> {
  const controller = new AbortController();
  const cancel = () => controller.abort(init.signal?.reason);
  if (init.signal?.aborted) cancel();
  else init.signal?.addEventListener('abort', cancel, { once: true });
  const timer = window.setTimeout(() => controller.abort(), timeoutMs);

  try {
    controller.signal.throwIfAborted();
    const authorization = await authorizeLegacyGatewayRequest(normalizeGatewayUrl(gatewayUrl), path, buildLocalGatewayHeaders(init.headers), controller.signal, init.method);
    controller.signal.throwIfAborted();
    const response = await fetch(`${normalizeGatewayUrl(gatewayUrl)}${path}`, {
      ...init,
      ...authorization,
      signal: controller.signal,
    });
    const result = await readGatewayEnvelope<T>(response);
    controller.signal.throwIfAborted();
    return result;
  } catch (error) {
    if (init.signal?.aborted) throw init.signal.reason ?? error;
    if (error instanceof DOMException && error.name === "AbortError") {
      throw new Error("本地代理连接超时");
    }
    throw error instanceof Error ? error : new Error("本地代理连接失败");
  } finally {
    window.clearTimeout(timer);
    init.signal?.removeEventListener('abort', cancel);
  }
}

export async function createNexusCliLoginToken(): Promise<NexusCLILoginTokenData> {
  const { data } = await request.post<NexusCLILoginTokenData>('/api/nexus/cli-login-token', null, {
    skipErrorToast: true,
  });
  return data;
}

function normalizePlatformMode(name: string, mode?: string): "cli" | "gui" {
  const normalized = `${name} ${mode ?? ""}`.toLowerCase();
  if (normalized.includes("gui")) return "gui";
  if (normalized.includes("cli")) return "cli";
  if (normalized.includes("cursor")) return "gui";
  return "cli";
}

function normalizePlatformBase(
  name: string,
): "cursor" | "claude" | "codex" | "unknown" {
  const normalized = name.toLowerCase();
  if (normalized.includes("cursor")) return "cursor";
  if (normalized.includes("claude")) return "claude";
  if (normalized.includes("codex")) return "codex";
  return "unknown";
}

function normalizePlatformTool(
  platform: GatewayPlatformStatus,
): NormalizedGatewayTool | null {
  const base = normalizePlatformBase(platform.name);
  if (base === "unknown") return null;

  const mode = normalizePlatformMode(platform.name, platform.mode);
  const key = `${base}-${mode}`;
  const displayNameMap: Record<string, string> = {
    "cursor-gui": "Cursor GUI",
    "cursor-cli": "Cursor",
    "claude-gui": "Claude GUI",
    "codex-gui": "Codex GUI",
    "claude-cli": "Claude",
    "codex-cli": "Codex",
  };
  const launchPlatformMap: Record<string, string> = {
    "cursor-gui": "cursor",
    "claude-gui": "claude-gui",
    "codex-gui": "codex-gui",
    "claude-cli": "claude-cli",
    "codex-cli": "codex-cli",
  };

  return {
    key,
    displayName: displayNameMap[key] ?? platform.name,
    launchPlatform: launchPlatformMap[key] ?? platform.name,
    mode,
    installed: platform.status === "installed",
    raw: platform,
    order:
      PLATFORM_ORDER.indexOf(key) >= 0
        ? PLATFORM_ORDER.indexOf(key)
        : PLATFORM_ORDER.length,
  };
}

export function getNormalizedGatewayTools(
  status?: GatewayStatusData | null,
): NormalizedGatewayTool[] {
  const seen = new Set<string>();
  return (status?.platforms ?? [])
    .map(normalizePlatformTool)
    .filter((tool): tool is NormalizedGatewayTool => Boolean(tool))
    .filter((tool) => {
      if (seen.has(tool.key)) return false;
      seen.add(tool.key);
      return true;
    })
    .sort((a, b) => a.order - b.order);
}

export function getInstalledGatewayTools(
  status?: GatewayStatusData | null,
): NormalizedGatewayTool[] {
  return getNormalizedGatewayTools(status).filter((tool) => tool.installed);
}

/** Legacy /api/launch has no Cursor CLI launcher; execution uses its own provider picker. */
export function getLaunchableGatewayTools(status?: GatewayStatusData | null): NormalizedGatewayTool[] {
  return getInstalledGatewayTools(status).filter(tool => tool.key !== "cursor-cli");
}

export function getGatewayProxyState(
  status?: GatewayStatusData | null,
  options?: { checking?: boolean; unavailable?: boolean },
): GatewayProxyState {
  if (options?.checking) return "checking";
  if (!status || options?.unavailable) return "unconfigured";
  return status.enabled ? "connected" : "interrupted";
}

function normalizeVersionPart(part: string): number {
  const value = Number.parseInt(part.replace(/\D.*/, ""), 10);
  return Number.isFinite(value) ? value : 0;
}

export function compareGatewayVersions(
  currentVersion?: string | null,
  latestVersion?: string | null,
): number {
  const current = currentVersion?.trim().replace(/^v/i, "");
  const latest = latestVersion?.trim().replace(/^v/i, "");
  if (!current || !latest) return 0;

  const currentParts = current.split(/[.-]/).map(normalizeVersionPart);
  const latestParts = latest.split(/[.-]/).map(normalizeVersionPart);
  const length = Math.max(currentParts.length, latestParts.length);

  for (let index = 0; index < length; index += 1) {
    const currentPart = currentParts[index] ?? 0;
    const latestPart = latestParts[index] ?? 0;
    if (currentPart < latestPart) return -1;
    if (currentPart > latestPart) return 1;
  }

  return 0;
}

export function getGatewayUpgradeNotice(
  status?: GatewayStatusData | null,
): string | null {
  if (!status) return null;
  if (isGatewayVersionFatal(status)) {
    return status.fatal_message?.trim() || "当前 Gateway 版本已不受支持，请更新后使用";
  }
  if (
    compareGatewayVersions(status.gateway_version, status.latest_version) >= 0
  )
    return null;
  return status.warn_message?.trim() || "当前代理版本较低，建议升级";
}

export function isGatewayVersionFatal(status?: GatewayStatusData | null): boolean {
  if (!status?.gateway_version || !status?.fatal_version) return false;
  return compareGatewayVersions(status.gateway_version, status.fatal_version) <= 0;
}

export function useGatewayConfigQuery() {
  return useQuery({
    queryKey: ["gateway", "config"],
    queryFn: fetchGatewayConfig,
    staleTime: 60_000,
  });
}

export interface GatewayUsageWindow {
  used_percent: number;
  remaining_percent: number;
  window_minutes?: number;
  resets_at?: string;
  label: string;
}

export interface GatewayProviderUsage {
  available: boolean;
  plan_type?: string;
  primary?: GatewayUsageWindow;
  secondary?: GatewayUsageWindow;
  source?: string;
  message?: string;
  fetched_at?: string;
}

export interface GatewayUsageData {
  claude: GatewayProviderUsage;
  codex: GatewayProviderUsage;
  cursor: GatewayProviderUsage;
}

export function useGatewayStatusQuery(
  gatewayUrl?: string | null,
  enabled = true,
) {
  const normalizedUrl = gatewayUrl ? normalizeGatewayUrl(gatewayUrl) : "";
  return useQuery({
    queryKey: ["gateway", "status", normalizedUrl],
    queryFn: () =>
      fetchLocalGateway<GatewayStatusData>(
        normalizedUrl,
        "/api/gateway/status",
      ),
    enabled: enabled && Boolean(normalizedUrl),
    refetchInterval: GATEWAY_STATUS_REFETCH_INTERVAL_MS,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

export function useSetGatewayEnabledMutation(gatewayUrl?: string | null) {
  const queryClient = useQueryClient();
  const normalizedUrl = gatewayUrl ? normalizeGatewayUrl(gatewayUrl) : "";
  return useMutation({
    mutationFn: async (enabled: boolean) => {
      if (!normalizedUrl) throw new Error("缺少本地代理地址");
      return fetchLocalGateway<GatewayEnableData>(
        normalizedUrl,
        "/api/gateway/enable",
        {
          method: "PUT",
          body: JSON.stringify({ enabled }),
        },
        8000,
      );
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["gateway", "status"] });
    },
  });
}

export function useUpgradeGatewayMutation(gatewayUrl?: string | null) {
  const queryClient = useQueryClient();
  const normalizedUrl = gatewayUrl ? normalizeGatewayUrl(gatewayUrl) : "";
  return useMutation({
    mutationFn: async (payload: GatewayUpgradeRequest) => {
      if (!normalizedUrl) throw new Error("缺少本地代理地址");
      if (payload.resource_type !== 'cli') throw new Error('请在对应工具的设置中更新该组件');
      const status = await fetchLocalGateway<GatewayStatusData>(normalizedUrl, '/api/gateway/status');
      if (status.maintenance_protocol !== 1) throw new Error('当前版本请使用本机连接中的兼容安装入口更新');
      const state = await fetchLocalGateway<{ nonce: string }>(normalizedUrl, '/api/gateway/maintenance');
      const job = await fetchLocalGateway<{ task_id: string }>(normalizedUrl, '/api/gateway/maintenance', {
        method: 'POST', headers: { Authorization: `Bearer ${state.nonce}` }, body: JSON.stringify({ action: 'update' }),
      }, 15000);
      return { resource_type: 'cli', task_id: job.task_id };

    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["gateway", "status"] });
    },
  });
}

export function useGatewayUsageQuery(
  gatewayUrl?: string | null,
  enabled = true,
) {
  const normalizedUrl = gatewayUrl ? normalizeGatewayUrl(gatewayUrl) : "";
  return useQuery({
    queryKey: ["gateway", "usage", normalizedUrl],
    queryFn: () =>
      fetchLocalGateway<GatewayUsageData>(normalizedUrl, "/api/usage", {}, 20_000),
    enabled: enabled && Boolean(normalizedUrl),
    refetchInterval: GATEWAY_USAGE_REFETCH_INTERVAL_MS,
    retry: false,
    staleTime: 60_000,
  });
}

export async function openClaudeLoginTerminal(gatewayUrl: string) {
  return fetchLocalGateway<{ ok: boolean }>(
    normalizeGatewayUrl(gatewayUrl),
    "/api/usage/claude/login",
    { method: "POST" },
    15_000,
  );
}

export function useLaunchGatewayTaskMutation(gatewayUrl?: string | null) {
  const normalizedUrl = gatewayUrl ? normalizeGatewayUrl(gatewayUrl) : "";
  return useMutation({
    mutationFn: async (payload: GatewayLaunchRequest) => {
      if (!normalizedUrl) throw new Error("缺少本地代理地址");
      const request = (platform: string) => fetchLocalGateway<GatewayLaunchData>(
        normalizedUrl,
        "/api/launch",
        {
          method: "POST",
          body: JSON.stringify({ ...payload, platform }),
        },
        180_000,
      );

      let launch: GatewayLaunchData;
      try {
        launch = await request(payload.platform);
      } catch (error) {
        const legacyPlatform = getLegacyGatewayPlatform(payload.platform);
        if (!legacyPlatform || !shouldRetryLegacyGatewayPlatform(error)) throw error;
        launch = await request(legacyPlatform);
      }
      await waitForGatewayTaskLaunch(() =>
        fetchLocalGateway<GatewayTaskProgressData>(
          normalizedUrl,
          `/api/launch?task_id=${encodeURIComponent(launch.task_id)}`,
          {},
          3000,
        ),
      );
      return launch;
    },
  });
}

export function useWorkspaceQuery(gatewayUrl?: string | null, cardId?: string) {
  const normalizedUrl = gatewayUrl ? normalizeGatewayUrl(gatewayUrl) : "";
  return useQuery({
    queryKey: ["gateway", "workspace", normalizedUrl, cardId],
    queryFn: () =>
      fetchLocalGateway<GatewayWorkspaceData>(
        normalizedUrl,
        `/api/workspace?card_id=${encodeURIComponent(cardId ?? "")}`,
      ),
    enabled: Boolean(normalizedUrl && cardId),
    staleTime: Infinity,
  });
}

export function useWorkspaceMutation(gatewayUrl?: string | null) {
  const queryClient = useQueryClient();
  const normalizedUrl = gatewayUrl ? normalizeGatewayUrl(gatewayUrl) : "";
  return useMutation({
    mutationFn: async (payload: { card_id: string; working_dir: string }) => {
      if (!normalizedUrl) throw new Error("缺少本地代理地址");
      return fetchLocalGateway<GatewayWorkspaceData>(
        normalizedUrl,
        "/api/workspace",
        { method: "POST", body: JSON.stringify(payload) },
      );
    },
    onSuccess: (_, variables) => {
      void queryClient.invalidateQueries({
        queryKey: ["gateway", "workspace", normalizedUrl, variables.card_id],
      });
    },
  });
}

export function useFsListMutation(gatewayUrl?: string | null) {
  const normalizedUrl = gatewayUrl ? normalizeGatewayUrl(gatewayUrl) : "";
  return useMutation({
    mutationFn: async (payload: { path: string; depth?: number }) => {
      if (!normalizedUrl) throw new Error("缺少本地代理地址");
      return fetchLocalGateway<FsListData>(
        normalizedUrl,
        "/api/fs/ls",
        { method: "POST", body: JSON.stringify({ depth: 1, ...payload }) },
        5000,
      );
    },
  });
}

export function useFsAvailableQuery(
  gatewayUrl?: string | null,
  enabled = true,
) {
  const normalizedUrl = gatewayUrl ? normalizeGatewayUrl(gatewayUrl) : "";
  return useQuery({
    queryKey: ["gateway", "fs-available", normalizedUrl],
    queryFn: () =>
      fetchLocalGateway<FsListData>(
        normalizedUrl,
        "/api/fs/ls",
        { method: "POST", body: JSON.stringify({ path: "~", depth: 1 }) },
        5000,
      ),
    enabled: Boolean(normalizedUrl) && enabled,
    staleTime: 5 * 60 * 1000,
    retry: false,
    throwOnError: false,
  });
}

export function useGatewayTaskProgressQuery(
  gatewayUrl?: string | null,
  taskId?: string | null,
  enabled = true,
) {
  const normalizedUrl = gatewayUrl ? normalizeGatewayUrl(gatewayUrl) : "";
  return useQuery({
    queryKey: ["gateway", "task-progress", normalizedUrl, taskId],
    queryFn: () =>
      fetchLocalGateway<GatewayTaskProgressData>(
        normalizedUrl,
        `/api/launch?task_id=${encodeURIComponent(taskId ?? "")}`,
        {},
        3000,
      ),
    enabled: enabled && Boolean(normalizedUrl && taskId),
    refetchInterval: (query) => {
      if (query.state.status === "error") return false;
      return shouldPollGatewayTaskProgress(
        query.state.data as GatewayTaskProgressData | undefined,
      )
        ? 1000
        : false;
    },
    retry: false,
  });
}

// ─── Chat / SSE ───────────────────────────────────────────────────────────────

export interface GatewayChatMessage {
  role: "user" | "assistant";
  content: string;
}

export interface GatewayChatToolParam {
  name: string;
  description: string;
}

export interface GatewayChatTool {
  name: string;
  description: string;
  parameters?: GatewayChatToolParam[];
}

export type GatewayChatSSEEvent =
  | { type: "delta"; text: string }
  | { type: "done"; text: string }
  | { type: "error"; error: string };

export async function* streamGatewayChat(
  gatewayUrl: string,
  messages: GatewayChatMessage[],
  systemContext?: string,
  signal?: AbortSignal,
  tools?: GatewayChatTool[],
): AsyncGenerator<GatewayChatSSEEvent> {
  const url = `${normalizeGatewayUrl(gatewayUrl)}/api/chat`;
  const body: Record<string, unknown> = {
    messages,
    system_context: systemContext ?? "",
  };
  if (tools && tools.length > 0) body.tools = tools;
  const response = await fetch(url, {
    method: "POST",
    ...await authorizeLegacyGatewayRequest(normalizeGatewayUrl(gatewayUrl), "/api/chat", buildLocalGatewayHeaders(), signal, "POST"),
    body: JSON.stringify(body),
    signal,
  });

  if (!response.ok || !response.body) {
    yield { type: "error", error: `请求失败（${response.status}）` };
    return;
  }

  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let buf = "";

  while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    buf += decoder.decode(value, { stream: true });
    const lines = buf.split("\n");
    buf = lines.pop() ?? "";
    for (const line of lines) {
      const trimmed = line.trim();
      if (!trimmed.startsWith("data:")) continue;
      const json = trimmed.slice(5).trim();
      if (!json) continue;
      try {
        yield JSON.parse(json) as GatewayChatSSEEvent;
      } catch {
        // 忽略无法解析的行
      }
    }
  }
}
