import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { request } from "@/utils/request";

export type VibeShareFunction =
  | "FE"
  | "QC"
  | "APP"
  | "PMO"
  | "APPQC"
  | "BE"
  | "WBE"
  | "WEB3"
  | "PD"
  | "AI"
  | "DATA"
  | "DS"
  | "AIQC";

export type VibeShareCategory =
  "ai_product" | "internal_efficiency" | "codrive";

export type VibeShareTopicStatus = "draft" | "submitted" | "archived";

export interface VibeShareSpeakerInfo {
  id: string;
  name: string;
  avatarUrl?: string;
  sortOrder: number;
}

export interface VibeShareTopic {
  id: string;
  spaceId: string;
  title: string;
  function: VibeShareFunction;
  category: VibeShareCategory;
  durationMinutes: number;
  speakerIds: string[];
  speakers?: VibeShareSpeakerInfo[];
  shareDate: string;
  materialUrl?: string;
  materialDescription?: string;
  attachmentIds?: string[];
  attachments?: VibeShareAttachment[];
  integratesCodrive: boolean;
  implemented: boolean;
  needsFollowUp: boolean;
  displayed: boolean;
  status: VibeShareTopicStatus;
  version: number;
}

export interface VibeShareTopicListResponse {
  items: VibeShareTopic[];
  total: number;
}
export interface VibeShareStatisticsMetrics {
  submitted: number;
  delivered: number;
  codrive: number;
}

export interface VibeShareStatisticsRates {
  delivered: number;
  codrive: number;
  conversion: number;
}

export type VibeShareFunnelStage = "submitted" | "delivered" | "codrive";

export interface VibeShareStatisticsDetail {
  topic: string;
  speakers: string[];
  shareDate: string;
  status: VibeShareTopicStatus;
}

export interface VibeShareStatisticsFunction {
  functionKey: VibeShareFunction;
  metrics: VibeShareStatisticsMetrics;
  rates: VibeShareStatisticsRates;
}
export interface VibeShareStatisticsResponse {
  metrics: VibeShareStatisticsMetrics;
  rates: VibeShareStatisticsRates;
  functions: VibeShareStatisticsFunction[] | null;
  funnel: VibeShareFunnelStage[];
  details: VibeShareStatisticsDetail[];
}
export interface VibeShareSession {
  id: string;
  spaceId: string;
  sessionNo: number;
  shareDate: string;
  status: "unshared" | "shared";
  archiveStatus: string;
  meetingVideoName?: string;
  meetingVideoUrl?: string;
  topicCount: number;
  speakerCount: number;
  totalMinutes: number;
}
export async function listVibeShareSessions(spaceId?: string): Promise<VibeShareSession[]> {
  if (!spaceId) {
    const { data } = await request.get<VibeShareSession[]>('/api/vibe-share/sessions');
    return data;
  }
  const { data } = await request.get<VibeShareSession[]>(
    '/api/vibe-share/sessions',
    { params: { spaceId } },
  );
  return data;
}

export async function updateVibeShareMeetingVideo(
  sessionId: string,
  name: string,
  url: string,
): Promise<void> {
  await request.put(
    `/api/vibe-share/sessions/${encodeURIComponent(sessionId)}/meeting-video`,
    { name, url },
  );
}

export async function replaceVibeShareSessionOrder(
  sessionId: string,
  topicIds: string[],
): Promise<void> {
  await request.put(
    `/api/vibe-share/sessions/${encodeURIComponent(sessionId)}/order`,
    { topicIds },
  );
}

export function useVibeShareSessionsQuery(
  spaceId?: string,
  options?: { enabled?: boolean },
) {
  const querySpaceId = spaceId || "*";
  return useQuery({
    queryKey: ["vibe-share-sessions", querySpaceId],
    enabled: options?.enabled ?? true,
    queryFn: () => listVibeShareSessions(spaceId),
  });
}

export function useUpdateVibeShareMeetingVideoMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      sessionId,
      name,
      url,
    }: {
      sessionId: string;
      name: string;
      url: string;
    }) => updateVibeShareMeetingVideo(sessionId, name, url),
    onSuccess: (_data, variables) => {
      queryClient.invalidateQueries({ queryKey: ["vibe-share-sessions"] });
      queryClient.invalidateQueries({
        queryKey: ["vibe-share-session", variables.sessionId],
      });
    },
  });
}

export function useReplaceVibeShareSessionOrderMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      sessionId,
      topicIds,
    }: {
      sessionId: string;
      topicIds: string[];
    }) => replaceVibeShareSessionOrder(sessionId, topicIds),
    onSuccess: (_data, variables) => {
      queryClient.invalidateQueries({ queryKey: ["vibe-share-topics"] });
      queryClient.invalidateQueries({
        queryKey: ["vibe-share-session", variables.sessionId],
      });
    },
  });
}

export interface VibeShareStatisticsQuery {
  spaceId?: string;
  functionKey?: VibeShareFunction;
}

export async function getVibeShareStatistics(
  query: VibeShareStatisticsQuery,
): Promise<VibeShareStatisticsResponse> {
  const { data } = await request.get<VibeShareStatisticsResponse>(
    "/api/vibe-share/statistics",
    { params: query },
  );
  return data;
}

export function useVibeShareStatisticsQuery(
  query: VibeShareStatisticsQuery,
  options?: { enabled?: boolean },
) {
  return useQuery({
    queryKey: ["vibe-share-statistics", query],
    enabled: options?.enabled ?? true,
    queryFn: () => getVibeShareStatistics(query),
  });
}

export interface VibeShareTopicQuery {
  spaceId?: string;
  keyword?: string;
  functionKey?: string;
  shareCategory?: string;
  includeHidden?: boolean;
}

export function useVibeShareTopicsQuery(
  query: VibeShareTopicQuery = {},
  options?: { enabled?: boolean },
) {
  return useQuery({
    queryKey: ["vibe-share-topics", query],
    enabled: options?.enabled ?? true,
    queryFn: async () => {
      const { data } = await request.get<VibeShareTopicListResponse>(
        "/api/vibe-share/topics",
        { params: query },
      );
      return data;
    },
  });
}

export interface VibeShareTopicWriteInput {
  spaceId: string;
  title: string;
  functionKey: VibeShareFunction;
  shareCategory: VibeShareCategory;
  durationMinutes: number;
  speakerIds: string[];
  materialDescription: string;
  attachmentIds?: string[];
  draftKey?: string;
  submit: boolean;
}
export interface VibeShareTopicUpdateInput extends Partial<
  Omit<VibeShareTopicWriteInput, "spaceId">
> {
  spaceId: string;
  version: number;
}

export interface VibeShareAttachment {
  id: string;
  fileName: string;
  contentType: string;
  sizeBytes: number;
  uploadStatus: string;
}

export async function createVibeShareTopic(
  input: VibeShareTopicWriteInput,
): Promise<VibeShareTopic> {
  const { data } = await request.post<VibeShareTopic>(
    "/api/vibe-share/topics",
    input,
  );
  return data;
}
export async function updateVibeShareTopic(
  topicId: string,
  input: VibeShareTopicUpdateInput,
): Promise<VibeShareTopic> {
  const { data } = await request.patch<VibeShareTopic>(
    `/api/vibe-share/topics/${encodeURIComponent(topicId)}`,
    input,
  );
  return data;
}

const VIBE_SHARE_ATTACHMENT_UPLOAD_TIMEOUT_MS = 120_000;

export async function uploadVibeShareTopicAttachment(
  topicId: string,
  file: File,
): Promise<VibeShareAttachment> {
  const body = new FormData();
  body.append("file", file);
  const { data } = await request.post<VibeShareAttachment>(
    `/api/vibe-share/topics/${encodeURIComponent(topicId)}/attachments`,
    body,
    {
      headers: { "Content-Type": "multipart/form-data" },
      timeout: VIBE_SHARE_ATTACHMENT_UPLOAD_TIMEOUT_MS,
    },
  );
  return data;
}

export async function uploadVibeShareAttachmentPreUpload(
  spaceId: string,
  draftKey: string,
  file: File,
): Promise<VibeShareAttachment> {
  const body = new FormData();
  body.append("spaceId", spaceId);
  body.append("draftKey", draftKey);
  body.append("file", file);
  const { data } = await request.post<VibeShareAttachment>(
    "/api/vibe-share/attachments:pre-upload",
    body,
    {
      headers: { "Content-Type": "multipart/form-data" },
      timeout: VIBE_SHARE_ATTACHMENT_UPLOAD_TIMEOUT_MS,
    },
  );
  return data;
}

export async function deleteVibeShareAttachment(
  attachmentId: string,
  options: { topicId?: string; spaceId?: string; draftKey?: string } = {},
): Promise<void> {
  const params = new URLSearchParams();
  if (options.topicId) params.set("topicId", options.topicId);
  if (options.spaceId) params.set("spaceId", options.spaceId);
  if (options.draftKey) params.set("draftKey", options.draftKey);
  const query = params.toString();
  await request.delete(
    "/api/vibe-share/attachments/" + encodeURIComponent(attachmentId) + (query ? "?" + query : ""),
  );
}

export interface VibeShareAttachmentDownloadResponse {
  url: string;
}

export async function getVibeShareAttachmentDownloadURL(
  attachmentId: string,
): Promise<VibeShareAttachmentDownloadResponse> {
  const { data } = await request.get<VibeShareAttachmentDownloadResponse>(
    "/api/vibe-share/attachments/" + encodeURIComponent(attachmentId) + "/download",
  );
  return data;
}

export function useCreateVibeShareTopicMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: createVibeShareTopic,
    onSuccess: (_data, variables) => {
      void queryClient.invalidateQueries({ queryKey: ["vibe-share-topics"] });
      void queryClient.invalidateQueries({
        queryKey: ["vibe-share-sessions", variables.spaceId],
      });
    },
  });
}
export function useUpdateVibeShareTopicMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      topicId,
      input,
    }: {
      topicId: string;
      input: VibeShareTopicUpdateInput;
    }) => updateVibeShareTopic(topicId, input),
    onSuccess: (topic, variables) => {
      void queryClient.invalidateQueries({ queryKey: ["vibe-share-topics"] });
      void queryClient.invalidateQueries({
        queryKey: ["vibe-share-sessions", variables.input.spaceId || topic.spaceId],
      });
    },
  });
}

export const VIBE_SHARE_FUNCTIONS: VibeShareFunction[] = [
  "FE",
  "QC",
  "APP",
  "PMO",
  "APPQC",
  "BE",
  "WBE",
  "WEB3",
  "PD",
  "AI",
  "DATA",
  "DS",
  "AIQC",
];

export const VIBE_SHARE_CATEGORIES: {
  value: VibeShareCategory;
  label: string;
}[] = [
  { value: "ai_product", label: "AI产品" },
  { value: "internal_efficiency", label: "内部提效" },
  { value: "codrive", label: "Codrive" },
];

export const FUNCTION_CATEGORY_TONE: Record<
  VibeShareFunction,
  | "cyan"
  | "teal"
  | "green"
  | "purple"
  | "indigo"
  | "olive"
  | "amber"
  | "pink"
  | "slate"
> = {
  FE: "cyan",
  QC: "green",
  APP: "purple",
  PMO: "indigo",
  APPQC: "teal",
  BE: "amber",
  WBE: "slate",
  WEB3: "pink",
  PD: "olive",
  AI: "purple",
  DATA: "teal",
  DS: "indigo",
  AIQC: "green",
};

/**
 * 按 shareDate 分组议题，日期从新到旧排序。
 */
export function groupTopicsByDate(
  topics: VibeShareTopic[],
): Array<{ date: string; topics: VibeShareTopic[] }> {
  const groups: Record<string, VibeShareTopic[]> = {};
  for (const topic of topics) {
    const date = topic.shareDate || "";
    if (!groups[date]) {
      groups[date] = [];
    }
    groups[date].push(topic);
  }
  return Object.entries(groups)
    .sort((a, b) => (a[0] < b[0] ? 1 : -1))
    .map(([date, items]) => ({ date, topics: items }));
}

export interface VibeShareSessionGroup {
  date: string;
  sessionNo: number;
  topics: VibeShareTopic[];
  status: "unshared" | "shared";
}

/**
 * 按日期聚合成期次分组，日期从新到旧编号（最新的期号最小）。
 * 真实期号应由后端 session 接口提供，此处为前端临时分组。
 */
export function buildSessionGroups(
  topics: VibeShareTopic[],
  sessions: VibeShareSession[] = [],
): VibeShareSessionGroup[] {
  const dateGroups = groupTopicsByDate(topics);
  const sessionByDate = new Map(
    sessions.map((session) => [session.shareDate.slice(0, 10), session]),
  );
  return dateGroups.map((group, index) => {
    const session = sessionByDate.get(group.date.slice(0, 10));
    return {
      date: group.date,
      sessionNo: session?.sessionNo ?? dateGroups.length - index,
      topics: group.topics,
      status: session?.status ?? "unshared",
    };
  });
}

const WEEKDAY_LABELS = ["周日", "周一", "周二", "周三", "周四", "周五", "周六"];

export function formatShareDate(dateStr: string): {
  yearMonth: string;
  weekday: string;
  day: string;
} {
  if (!dateStr) return { yearMonth: "", weekday: "", day: "" };
  const d = new Date(dateStr);
  const yearMonth = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}`;
  return {
    yearMonth,
    weekday: WEEKDAY_LABELS[d.getDay()],
    day: String(d.getDate()).padStart(2, "0")
  };
}
