import { usePublishPageSnapshot } from '@/views/codrive-agent/context/pageSnapshot';
import { useCallback, useEffect, useMemo, useState } from "react";
import {
  DragDropProvider,
  DragOverlay,
  PointerSensor,
  useDraggable,
  useDroppable,
  type DragEndEvent,
  type DragStartEvent,
} from "@dnd-kit/react";
import { PointerActivationConstraints } from "@dnd-kit/dom";
import { Avatar, Button, Icon, Input, Tabs, Textarea, Tooltip, showNotification } from "@gate/gate-ui";
import { Plus, Video } from "lucide-react";
import frameStyles from "@/views/project-space/ProjectSpaceManagementRenewal.module.css";
import { Dialog } from "@/ui";
import { PageHeader } from "@/ui/PageHeader";
import { SearchInput } from "@/ui/SearchInput";
import { Tag } from "@/ui/Tag";
import { EmptyState } from "@/ui/EmptyState";
import { TopicSubmissionDialog } from "@/views/TopicSubmissionDialog";
import {
  FUNCTION_CATEGORY_TONE,
  VIBE_SHARE_FUNCTIONS,
  buildSessionGroups,
  formatShareDate,
  getVibeShareAttachmentDownloadURL,
  useReplaceVibeShareSessionOrderMutation,
  useUpdateVibeShareMeetingVideoMutation,
  useVibeShareSessionsQuery,
  useVibeShareTopicsQuery,
  type VibeShareCategory,
  type VibeShareFunction,
  type VibeShareSession,
  type VibeShareSessionGroup,
  type VibeShareTopic,
} from "@/api/vibeShareApi";
function AgendaReadyIcon() {
  return (
    <svg
      width="18"
      height="18"
      viewBox="0 0 18 18"
      fill="none"
      xmlns="http://www.w3.org/2000/svg"
      aria-hidden="true"
      className="shrink-0"
    >
      <g>
        <path
          d="M13.3162 7.19458L8.80811 11.7019C8.54452 11.9655 8.11663 11.9655 7.85303 11.7019L5.09985 8.94873L6.05493 7.99365L8.33057 10.2693L12.3611 6.2395L13.3162 7.19458Z"
          fill="currentColor"
        />
        <path
          d="M9 1.5C13.1421 1.5 16.5 4.85786 16.5 9C16.5 13.1421 13.1421 16.5 9 16.5C4.85786 16.5 1.5 13.1421 1.5 9C1.5 4.85786 4.85786 1.5 9 1.5ZM9 2.84985C5.60345 2.84985 2.84985 5.60345 2.84985 9C2.84985 12.3966 5.60345 15.1501 9 15.1501C12.3966 15.1501 15.1501 12.3966 15.1501 9C15.1501 5.60345 12.3966 2.84985 9 2.84985Z"
          fill="currentColor"
        />
      </g>
    </svg>
  );
}

const FILTER_TABS: Array<{ value: VibeShareFunction | "all"; label: string }> =
  [
    { value: "all", label: "全部" },
    ...VIBE_SHARE_FUNCTIONS.map((fn) => ({ value: fn, label: fn })),
  ];

const CATEGORY_FILTER_TABS: Array<{
  value: VibeShareCategory | "all";
  label: string;
}> = [
  { value: "all", label: "全部" },
  { value: "ai_product", label: "AI产品" },
  { value: "internal_efficiency", label: "内部提效" },
  { value: "codrive", label: "Codrive" },
];
const CATEGORY_TABS = [
  { value: "function", label: "职能" },
  { value: "category", label: "标签" },
] as const;

type CategoryTab = (typeof CATEGORY_TABS)[number]["value"];

type TopicFilterValue = VibeShareFunction | VibeShareCategory | "all";


const TOPIC_DND_SENSORS = [
  PointerSensor.configure({
    activationConstraints: [
      new PointerActivationConstraints.Distance({ value: 6 }),
    ],
  }),
];

interface TopicDragData {
  topicId: string;
  sessionId: string;
}

function getTopicDragData(data: unknown): TopicDragData | null {
  if (!data || typeof data !== "object") return null;
  const value = data as Record<string, unknown>;
  if (
    value.type !== "vibe-topic" ||
    typeof value.topicId !== "string" ||
    typeof value.sessionId !== "string" ||
    !value.sessionId
  ) {
    return null;
  }
  return { topicId: value.topicId, sessionId: value.sessionId };
}

function moveTopicBefore(
  topicIds: string[],
  sourceId: string,
  targetId: string,
): string[] | null {
  if (sourceId === targetId) return null;
  const sourceIndex = topicIds.indexOf(sourceId);
  const targetIndex = topicIds.indexOf(targetId);
  if (sourceIndex < 0 || targetIndex < 0) return null;

  const nextTopicIds = topicIds.filter((topicId) => topicId !== sourceId);
  nextTopicIds.splice(nextTopicIds.indexOf(targetId), 0, sourceId);
  return nextTopicIds;
}


function TopicIcon({ className }: { className?: string }) {
  return (
    <svg
      className={className}
      viewBox="0 0 14 14"
      fill="none"
      aria-hidden="true"
    >
      <path d="M8.75 11.9583V10.2083H10.5V11.9583H8.75Z" fill="currentColor" />
      <path d="M8.75 7.87493V6.12493H10.5V7.87493H8.75Z" fill="currentColor" />
      <path d="M8.75 3.7916V2.0416H10.5V3.7916H8.75Z" fill="currentColor" />
      <path d="M3.5 11.9583V10.2083H5.25V11.9583H3.5Z" fill="currentColor" />
      <path d="M3.5 7.87493V6.12493H5.25V7.87493H3.5Z" fill="currentColor" />
      <path d="M3.5 3.7916V2.0416H5.25V3.7916H3.5Z" fill="currentColor" />
    </svg>
  );
}

function LocalEditIcon({ className }: { className?: string }) {
  return (
    <svg
      className={className}
      width="16"
      height="16"
      viewBox="0 0 16 16"
      fill="none"
      xmlns="http://www.w3.org/2000/svg"
      aria-hidden="true"
    >
      <path
        d="M14.0004 13.33L8.66711 13.3306V12.1308L14.0004 12.1295V13.33ZM9.36958 1.79563C9.60387 1.56146 9.98295 1.56146 10.2172 1.79563L13.5519 5.12958C13.7862 5.36385 13.7867 5.7442 13.5525 5.97852L6.40539 13.1249C6.29289 13.2373 6.13992 13.3007 5.98091 13.3007H2.64628C2.48738 13.3006 2.33484 13.2373 2.22245 13.1249C2.11002 13.0124 2.04671 12.8595 2.04667 12.7004L2.04732 9.3665C2.04732 9.20738 2.11058 9.05455 2.2231 8.94203L9.36958 1.79563ZM3.24654 9.6152V12.1002H5.73286L12.2791 5.55405L9.79341 3.0684L3.24654 9.6152Z"
        fill="currentColor"
      />
    </svg>
  );
}

function TopicDownloadIcon() {
  return (
    <svg width="12" height="12" viewBox="0 0 12 12" fill="none" aria-hidden="true">
      <path d="M1.9502 9.5498H10.0498V6.5H10.9502V10C10.9502 10.2485 10.7485 10.4502 10.5 10.4502H1.5C1.38065 10.4502 1.26603 10.4028 1.18164 10.3184C1.09725 10.234 1.0498 10.1193 1.0498 10V6.5H1.9502V9.5498Z" fill="currentColor" />
      <path d="M6.44678 6.90625L7.67871 5.67432L8.31494 6.31055L6.31494 8.31104C6.13929 8.48668 5.85398 8.48651 5.67822 8.31104L3.68555 6.31836L4.32227 5.68164L5.54639 6.90576V1H6.44678V6.90625Z" fill="currentColor" />
    </svg>
  );
}

function TopicOpenIcon() {
  return (
    <svg width="12" height="12" viewBox="0 0 12 12" fill="none" aria-hidden="true">
      <path d="M8.82843 2.72134C8.94777 2.72134 9.06237 2.76885 9.14676 2.85324C9.23115 2.93763 9.27865 3.05223 9.27865 3.17157V7.41421H8.3782V4.25847L3.31313 9.32354L2.67646 8.68687L7.74153 3.6218H4.58579V2.72134H8.82843Z" fill="currentColor" />
    </svg>
  );
}

function triggerTopicAttachmentDownload(url: string) {
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = "";
  anchor.rel = "noopener noreferrer";
  anchor.style.display = "none";
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
}
function getTopicMaterialUrl(topic: VibeShareTopic) {
  const directUrl = topic.materialUrl?.trim();
  if (directUrl) return directUrl;

  const description = topic.materialDescription?.trim();
  if (!description) return;

  const match = description.match(/https?:\/\/[^\s<>"']+/i);
  return match?.[0].replace(/[),.;!?，。；！？）】]+$/u, "");
}

function TopicRow({
  topic,
  onEdit,
  sessionId,
  reorderEnabled = false,
}: {
  topic: VibeShareTopic;
  onEdit?: (topic: VibeShareTopic) => void;
  sessionId?: string;
  reorderEnabled?: boolean;
}) {
  const speakerItems = topic.speakers?.length
    ? topic.speakers
    : topic.speakerIds.map((id, index) => ({
        id,
        name: id,
        avatarUrl: undefined,
        sortOrder: index,
      }));
  const speaker = speakerItems[0];
  const speakerName = speaker?.name || topic.speakerIds[0] || "";
  const speakerAvatarWidth = speakerItems.length
    ? 20 + (speakerItems.length - 1) * 12
    : 20;
  const attachmentIds = topic.attachmentIds?.filter(Boolean) ?? [];
  const hasAttachments = attachmentIds.length > 0;
  const materialUrl = getTopicMaterialUrl(topic);
  const canDrag = Boolean(sessionId && reorderEnabled);
  const { ref: draggableRef, isDragging } = useDraggable({
    id: topic.id,
    data: {
      type: "vibe-topic",
      topicId: topic.id,
      sessionId: sessionId ?? "",
    },
    type: "vibe-topic",
    disabled: !canDrag,
  });
  const { ref: droppableRef, isDropTarget } = useDroppable({
    id: `vibe-topic-drop-${topic.id}`,
    data: {
      type: "vibe-topic",
      topicId: topic.id,
      sessionId: sessionId ?? "",
    },
    type: "vibe-topic",
    accept: "vibe-topic",
    disabled: !canDrag,
  });
  const setDndRef = useCallback(
    (element: HTMLDivElement | null) => {
      draggableRef(element);
      droppableRef(element);
    },
    [draggableRef, droppableRef],
  );
  const handleOpenMaterial = () => {
    if (!materialUrl) return;
    window.open(materialUrl, "_blank", "noopener,noreferrer");
  };
  const handleDownloadAttachment = async () => {
    if (!hasAttachments) return;
    try {
      for (let index = 0; index < attachmentIds.length; index += 1) {
        const { url } = await getVibeShareAttachmentDownloadURL(attachmentIds[index]);
        const downloadUrl = url.trim();
        if (!downloadUrl) throw new Error("未获取到附件下载地址");
        triggerTopicAttachmentDownload(downloadUrl);
        if (index < attachmentIds.length - 1) {
          await new Promise((resolve) => window.setTimeout(resolve, 300));
        }
      }
    } catch (error) {
      showNotification({
        type: "error",
        message: error instanceof Error ? error.message : "附件下载失败，请稍后重试",
      });
    }
  };

  return (
    <div
      ref={setDndRef}
      data-topic-id={topic.id}
      className={`flex h-[44px] items-center gap-4 rounded-[8px] px-2 hover:bg-[var(--color-bg-secondary,var(--app-surface-alt))] ${
        canDrag
          ? isDragging
            ? "cursor-grabbing opacity-50"
            : "cursor-grab active:cursor-grabbing"
          : ""
      } ${isDropTarget ? "bg-[var(--color-bg-secondary,var(--app-surface-alt))]" : ""}`}
    >
      {/* 标题 */}
      <div className="flex min-w-0 flex-1 items-center gap-2">
        <TopicIcon className="size-[14px] shrink-0 text-[var(--color-text-text-tertiary,var(--app-text-muted))]" />
        <div className="flex min-w-0 flex-1 items-center gap-1">
          <Tooltip label={topic.title}>
            <span className="truncate text-[13px] leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
              {topic.title}
            </span>
          </Tooltip>
          {hasAttachments || materialUrl ? (
            <div className="flex shrink-0 items-center gap-1 text-[var(--color-text-text-tertiary,var(--app-text-muted))]">
              {hasAttachments ? (
                <button
                  type="button"
                  aria-label="下载附件"
                  title="下载附件"
                  className="inline-flex size-3 shrink-0 cursor-pointer items-center justify-center border-0 bg-transparent p-0 text-inherit focus-visible:rounded focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-brand-primary,var(--app-accent))] focus-visible:ring-offset-1"
                  onClick={() => void handleDownloadAttachment()}
                >
                  <TopicDownloadIcon />
                </button>
              ) : null}
              {materialUrl ? (
                <button
                  type="button"
                  aria-label="打开材料链接"
                  title="打开材料链接"
                  className="inline-flex size-3 shrink-0 cursor-pointer items-center justify-center border-0 bg-transparent p-0 text-inherit focus-visible:rounded focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-brand-primary,var(--app-accent))] focus-visible:ring-offset-1"
                  onClick={handleOpenMaterial}
                >
                  <TopicOpenIcon />
                </button>
              ) : null}
            </div>
          ) : null}
        </div>
      </div>

      {/* 分享人 */}
      <div className="flex min-w-40 flex-1 items-center gap-1 px-2">
        <div
          className="shrink-0 flex items-center"
          style={{ width: speakerAvatarWidth, height: 20 }}
        >
          {speakerItems.length > 0 ? (
            <Avatar.Group spacing={12}>
              {speakerItems.map((speakerItem) => (
                <Avatar
                  key={speakerItem.id || `legacy-${speakerItem.sortOrder}`}
                  size={20}
                  color="initials"
                  name={speakerItem.name}
                  src={speakerItem.avatarUrl || undefined}
                  className="shrink-0"
                />
              ))}
            </Avatar.Group>
          ) : (
            <Avatar
              size={20}
              color="initials"
              name={speakerName}
              className="shrink-0"
            />
          )}
        </div>
        <span className="min-w-0 max-w-[140px] truncate text-left text-[13px] leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
          {speakerName || "—"}
        </span>
      </div>

      {/* 标签 */}
      <div className="flex w-40 items-center flex-1 gap-2 px-2">
        <Tag variant="category" tone={FUNCTION_CATEGORY_TONE[topic.function]}>
          {topic.function}
        </Tag>
        <Tag variant="category" tone="green">
          {topic.durationMinutes}分钟
        </Tag>
      </div>

      {onEdit ? (
        <div className="flex flex-1 items-center justify-end">
          <Button
            type="secondary"
            size="xs"
            w={28}
            h={28}
            classNames={{
              root: '!min-w-[28px]',
              inner: 'size-[28px]',
            }}
            radius={999}
            aria-label="编辑"
            rightIcon={<Icon icon={<LocalEditIcon className="size-4" />} />}
            onClick={() => onEdit(topic)}
          />
        </div>
      ) : null}
    </div>
  );
}

interface SessionCardProps {
  date: string;
  sessionNo: number;
  topics: VibeShareTopic[];
  status: "unshared" | "shared";
  session?: VibeShareSession;
  reorderEnabled?: boolean;
  onEditTopic?: (topic: VibeShareTopic) => void;
  onAddVideo?: () => void;
  onOpenDetails?: () => void;
}

const CATEGORY_LABELS: Record<VibeShareTopic["category"], string> = {
  ai_product: "AI产品",
  internal_efficiency: "内部提效",
  codrive: "Codrive",
};
const LARK_CATEGORY_LABELS: Record<VibeShareTopic["category"], string> = {
  ai_product: "AI产品",
  internal_efficiency: "内部提效",
  codrive: "Codrive",
};

function formatLarkDate(date: string) {
  const parsed = new Date(`${date}T00:00:00`);
  if (Number.isNaN(parsed.getTime())) return date;
  return `${parsed.getFullYear()}年${parsed.getMonth() + 1}月${parsed.getDate()}日${["星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"][parsed.getDay()]}`;
}

function buildLarkCopy(group: VibeShareSessionGroup) {
  const sections: string[] = [];
  let topicNo = 0;
  Object.entries(LARK_CATEGORY_LABELS).forEach(([category, label]) => {
    const topics = group.topics.filter((topic) => topic.category === category);
    if (!topics.length) return;
    const lines = [`【${label}】`];
    topics.forEach((topic) => {
      topicNo += 1;
      const speakerNames = topic.speakers?.map((speaker) => speaker.name.trim()).filter(Boolean) ?? [];
      const speakerName = speakerNames.length > 0
        ? speakerNames.join("、")
        : topic.speakerIds[0] || "—";
      lines.push(
        "",
        `${String(topicNo).padStart(2, "0")}｜《${topic.title}》`,
        `👤 分享人：${speakerName}｜${topic.function}`,
        `⏱ 分享时长：${topic.durationMinutes} 分钟`,
      );
      if (topic.materialDescription?.trim()) {
        lines.push(`📎 分享材料：${topic.materialDescription.trim()}`);
      }
    });
    sections.push(lines.join("\n"));
  });
  return [
    `📣 VibeCoding 第 ${group.sessionNo} 期｜本期分享预告`,
    `🗓 ${formatLarkDate(group.date)}`,
    `本期共 ${group.topics.length} 个议题，分别是：`,
    "",
    sections.join("\n\n"),
    "",
    "欢迎大家关注本期分享，一起交流 AI 实践与前沿趋势 ✨",
  ].join("\n");
}

function SessionDetailDialog({
  group,
  open,
  onOpenChange,
}: {
  group: VibeShareSessionGroup;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const [activeTab, setActiveTab] = useState<"agenda" | "lark">("agenda");
  const [larkCopy, setLarkCopy] = useState(() => buildLarkCopy(group));
  useEffect(() => {
    if (open) setLarkCopy(buildLarkCopy(group));
  }, [group, open]);
  const { weekday } = formatShareDate(group.date);
  const categoryGroups = group.topics.reduce<
    Record<VibeShareTopic["category"], VibeShareTopic[]>
  >(
    (groups, topic) => {
      groups[topic.category].push(topic);
      return groups;
    },
    {
      ai_product: [],
      internal_efficiency: [],
      codrive: [],
    },
  );
  const speakerIds = group.topics.reduce<Record<string, true>>((ids, topic) => {
    (topic.speakers?.map((speaker) => speaker.id || `legacy:${speaker.name.trim().toLowerCase()}`) ?? topic.speakerIds).forEach(
      (id) => {
        if (id) ids[id] = true;
      },
    );
    return ids;
  }, {});
  const speakerCount = Object.keys(speakerIds).length;
  const duration = group.topics.reduce(
    (sum, topic) => sum + topic.durationMinutes,
    0,
  );

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <Dialog.Content
        withCloseButton
        title={`VibeCoding第${group.sessionNo}期`}
        styles={{
          content: {
            width: 840,
            maxWidth: "calc(100vw - 32px)",
            flex: "0 1 840px",
            borderRadius: 12,
          },
          header: { padding: "32px 32px 16px" },
          body: { padding: 0 },
        }}
      >
        <Dialog.Body className="flex flex-col gap-4 px-8 pb-8 pt-2">
          <div className="flex items-center justify-between rounded-[8px] border border-solid border-[var(--color-line-border-subtle,var(--app-border))] p-4">
            <div className="flex flex-col gap-1">
              <span className="text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                分享日期
              </span>
              <strong className="text-[16px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
                {group.date} {weekday}
              </strong>
            </div>
            <div className="flex flex-col gap-1">
              <span className="text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                议题
              </span>
              <strong className="text-[16px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
                {group.topics.length}个
              </strong>
            </div>
            <div className="flex flex-col gap-1">
              <span className="text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                分享人
              </span>
              <strong className="text-[16px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
                {speakerCount}位
              </strong>
            </div>
            <div className="flex flex-col items-end gap-1">
              <span className="text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                预计时长
              </span>
              <strong className="text-[16px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
                {duration}分钟
              </strong>
            </div>
          </div>
          <Tabs
            type="primary"
            size="sm"
            value={activeTab}
            removeTabsPx
            removeAnimation
            onChange={(value) => setActiveTab(value as "agenda" | "lark")}
          >
            <Tabs.List>
              <Tabs.Tab value="agenda">分享议程</Tabs.Tab>
              <Tabs.Tab value="lark">Lark群文案</Tabs.Tab>
            </Tabs.List>
          </Tabs>
          {activeTab === "agenda" ? (
            <div className="flex flex-col gap-4">
              {Object.entries(categoryGroups)
                .filter(([, topics]) => topics.length > 0)
                .map(([category, topics]) => (
                  <section key={category} className="flex flex-col">
                    <div className="flex h-7 items-center rounded-[4px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] px-2 text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                      {CATEGORY_LABELS[category as VibeShareTopic["category"]]}
                    </div>
                    {topics.map((topic) => (
                      <TopicRow key={topic.id} topic={topic} />
                    ))}
                  </section>
                ))}
            </div>
          ) : (
            <Textarea
              aria-label="Lark群文案"
              value={larkCopy}
              onChange={(event) => setLarkCopy(event.currentTarget.value)}
              autosize
              minRows={12}
              maxRows={18}
              className="w-full"
            />
          )}
          <div className="flex items-start gap-2 rounded-[8px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] p-3">
            <AgendaReadyIcon />
            <div className="flex flex-col gap-2">
              <strong className="text-[13px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
                本期议程已就绪
              </strong>
              <span className="text-[12px] leading-[1.5] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                议题顺序与分享安排保持同步
              </span>
            </div>
          </div>
        </Dialog.Body>
      </Dialog.Content>
    </Dialog>
  );
}

function MeetingVideoDialog({
  session,
  open,
  onOpenChange,
}: {
  session: VibeShareSession | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const [name, setName] = useState("");
  const [url, setUrl] = useState("");
  const mutation = useUpdateVibeShareMeetingVideoMutation();
  const isEditing = Boolean(session?.meetingVideoUrl);
  useEffect(() => {
    if (open) {
      setName(session?.meetingVideoName ?? "本期会议视频");
      setUrl(session?.meetingVideoUrl ?? "");
    }
  }, [open, session]);
  const handleSave = async () => {
    if (!session || !name.trim() || !url.trim()) return;
    try {
      await mutation.mutateAsync({
        sessionId: session.id,
        name: name.trim(),
        url: url.trim(),
      });
      showNotification({ type: "success", message: "会议视频已保存" });
      onOpenChange(false);
    } catch (error) {
      showNotification({
        type: "error",
        message:
          error instanceof Error
            ? error.message
            : "会议视频保存失败，请稍后重试",
      });
    }
  };
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <Dialog.Content
        type="sm"
        withCloseButton
        title={isEditing ? "编辑会议视频" : "添加会议视频"}
      >
        <Dialog.Body className="flex flex-col gap-6">
          <label className="flex flex-col gap-1 text-[14px] leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
            名称
            <Input
              value={name}
              placeholder="请输入"
              onChange={(event) => setName(event.currentTarget.value)}
              disabled={mutation.isPending}
              classNames={{ input: "!h-10 !rounded-[6px]" }}
            />
          </label>
          <label className="flex flex-col gap-1 text-[14px] leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
            链接
            <Input
              value={url}
              placeholder="https://..."
              onChange={(event) => setUrl(event.currentTarget.value)}
              disabled={mutation.isPending}
              classNames={{ input: "!h-10 !rounded-[6px]" }}
            />
          </label>
        </Dialog.Body>
        <Dialog.Footer className="flex h-[88px] items-start justify-end gap-3 px-8 pb-8 pt-4">
          <Button
            type="secondary"
            h={40}
            px={20}
            radius={999}
            onClick={() => onOpenChange(false)}
            disabled={mutation.isPending}
          >
            取消
          </Button>
          <Button
            type="primary"
            h={40}
            disabled={!name.trim() || !url.trim() || mutation.isPending}
            radius={999}
            loading={mutation.isPending}
            onClick={handleSave}
          >
            保存
          </Button>
        </Dialog.Footer>
      </Dialog.Content>
    </Dialog>
  );
}

function SessionCard({
  date,
  sessionNo,
  topics,
  status,
  session,
  reorderEnabled,
  onEditTopic,
  onAddVideo,
  onOpenDetails,
  isFirst,
}: SessionCardProps & { isFirst: boolean }) {
  const { yearMonth, weekday, day } = formatShareDate(date);

  return (
    <div className="flex w-full gap-4">
      {/* 左侧日期时间线 */}
      <div className="flex shrink-0 gap-[10px]">
        <div className={`flex flex-col items-end gap-1 text-right ${isFirst ? "pt-3" : "pt-[36px]"}`}>
          <div className="text-[24px] font-bold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
            {day || "—"}
          </div>
          <div className="text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
            {yearMonth}
          </div>
          <div className="text-[12px] leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
            {weekday}
          </div>
        </div>
        <div className={`flex flex-col items-center self-stretch ${isFirst ? "" : "pt-0"}`}>
          <div className={`w-px bg-[var(--color-line-divider-short-divider,#c4c7ca)] ${isFirst ? "opacity-0 h-[26px]" : "h-[50px]"}`} />
          <div className="flex flex-1 flex-col items-center">
            <div className="size-[6px] shrink-0 rounded-full bg-[var(--color-text-text-primary,var(--app-text))]" />
            <div className="flex-1 w-px bg-[var(--color-line-divider-short-divider,#c4c7ca)]" />
          </div>
        </div>
      </div>

      {/* 右侧卡片 */}
      <div className={`flex min-w-0 flex-1 flex-col gap-4 rounded-[12px] border border-[var(--color-line-border-subtle,var(--app-border))] border-solid px-2 py-4 ${isFirst ? "" : "mt-6"}`}>
        {/* 期次标题行 */}
        <div className="flex items-center justify-between px-2">
          <button
            type="button"
            className="cursor-pointer border-0 bg-transparent p-0 text-left text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]"
            aria-label={`查看 VibeCoding 第 ${sessionNo} 期详情`}
            onClick={onOpenDetails}
          >
            VibeCoding 第 {sessionNo} 期
          </button>
          <div className="flex items-center gap-2">
              {session?.meetingVideoUrl ? <div className="flex items-center font-medium gap-2 text-[14px] leading-[1.3] bg-[var(--color-cmpt-button-soft)] text-[var(--gui-button-secondary-c)] py-[2px] px-2 rounded-[999px]">
                {session?.meetingVideoUrl ? (
                  <a
                    href={session.meetingVideoUrl}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="cursor-pointer no-underline !text-[var(--color-text-text-primary,var(--app-text))]"
                  >
                    本期会议视频
                  </a>
                ) : (
                  <span>本期会议视频</span>
                )}
                <span className="cursor-pointer flex justify-center items-center" onClick={onAddVideo}><LocalEditIcon className="size-[14px]" /></span>
              </div>
             : (
              <Button
                type="secondary"
                size="xs"
                h={24}
                radius={999}
                leftSection={<Video size={16} />}
                onClick={onAddVideo}
              >
                添加视频
              </Button>)}
            <Tag
              variant="status"
              tone={status === "shared" ? "muted" : "warning"}
            >
              {status === "shared" ? "已分享" : "未分享"}
            </Tag>
          </div>
        </div>

        {/* 议题列表 */}
        <div className="flex flex-col">
          {topics.map((topic) => (
            <TopicRow
              key={topic.id}
              topic={topic}
              onEdit={onEditTopic}
              sessionId={session?.id}
              reorderEnabled={reorderEnabled}
            />
          ))}
        </div>
      </div>
    </div>
  );
}
export function CreativeTopicsPage({ title }: { title: string }) {
  const spaceId = "*";

  const [activeTab, setActiveTab] = useState<TopicFilterValue>("all");
  const [categoryTab, setCategoryTab] = useState<CategoryTab>("function");
  const [searchValue, setSearchValue] = useState("");
  const [debouncedSearchValue, setDebouncedSearchValue] = useState("");
  const [editingTopic, setEditingTopic] = useState<VibeShareTopic | null>(null);
  const [topicSubmissionOpen, setTopicSubmissionOpen] = useState(false);
  const [detailGroup, setDetailGroup] = useState<VibeShareSessionGroup | null>(
    null,
  );
  const [videoSession, setVideoSession] = useState<VibeShareSession | null>(
    null,
  );
  const [videoDialogOpen, setVideoDialogOpen] = useState(false);
  const [activeTopicId, setActiveTopicId] = useState<string | null>(null);
  const [topicOrderBySession, setTopicOrderBySession] = useState<
    Record<string, string[]>
  >({});
  const [reorderingSessionId, setReorderingSessionId] = useState<string | null>(
    null,
  );
  const reorderMutation = useReplaceVibeShareSessionOrderMutation();

  useEffect(() => {
    const timeoutId = window.setTimeout(() => {
      setDebouncedSearchValue(searchValue);
    }, 300);
    return () => window.clearTimeout(timeoutId);
  }, [searchValue]);
  const functionKey =
    categoryTab === "function" && activeTab !== "all"
      ? (activeTab as VibeShareFunction)
      : undefined;
  const shareCategory =
    categoryTab === "category" && activeTab !== "all"
      ? (activeTab as VibeShareCategory)
      : undefined;
    usePublishPageSnapshot({ filters: { functionKey, shareCategory, keyword: debouncedSearchValue, topicId: editingTopic?.id },
        read: { unavailable: '当前为 VibeShare 分享议题。协作房间工具 topic.list 和 topic.get 使用不同的数据源' } });
  const { data, isLoading, isError } = useVibeShareTopicsQuery(
    {
      functionKey,
      shareCategory,
      keyword: debouncedSearchValue || undefined,
    },
    { enabled: true },
  );
  const { data: sessions = [] } = useVibeShareSessionsQuery(undefined, {
    enabled: true,
  });
  const topics = data?.items ?? [];
  const total = data?.total ?? 0;
  const sessionGroups = useMemo(
    () => (topics.length ? buildSessionGroups(topics, sessions) : []),
    [topics, sessions],
  );
  const isEmpty = !isLoading && topics.length === 0;
  const sessionByDate = useMemo(
    () =>
      Object.fromEntries(
        sessions.map((session) => [session.shareDate.slice(0, 10), session]),
      ),
    [sessions],
  );
  const orderedSessionGroups = useMemo(
    () =>
      sessionGroups.map((group) => {
        const session = sessionByDate[group.date.slice(0, 10)];
        const savedOrder = session
          ? topicOrderBySession[session.id]
          : undefined;
        if (!savedOrder) return group;

        const topicById = new Map<string, VibeShareTopic>(
          group.topics.map((topic) => [topic.id, topic]),
        );
        const orderedTopics = savedOrder.flatMap((topicId) => {
          const topic = topicById.get(topicId);
          if (!topic) return [];
          topicById.delete(topicId);
          return [topic];
        });
        return {
          ...group,
          topics: [...orderedTopics, ...topicById.values()],
        };
      }),
    [sessionGroups, sessionByDate, topicOrderBySession],
  );
  const canReorderTopics =
    activeTab === "all" && searchValue.trim() === "" && !isLoading && !isError;
  const activeTopic = topics.find((topic) => topic.id === activeTopicId);

  const handleCreate = () => {
    setEditingTopic(null);
    setTopicSubmissionOpen(true);
  };
  const handleEditTopic = (topic: VibeShareTopic) => {
    setEditingTopic(topic);
    setTopicSubmissionOpen(true);
  };
  const handleAddVideo = (date: string) => {
    const normalizedDate = date.slice(0, 10);
    const session = Object.values(sessionByDate).find(
      (item) => item.shareDate.slice(0, 10) === normalizedDate,
    );
    if (!session) {
      showNotification({
        type: "error",
        message: "未找到当前期次，无法编辑会议视频",
      });
      return;
    }
    setVideoSession(session);
    setVideoDialogOpen(true);
  };
  const handleOpenDetails = (group: VibeShareSessionGroup) => {
    setDetailGroup(group);
  };
  const handleTopicDragStart = useCallback((event: DragStartEvent) => {
    if (!canReorderTopics) return;
    const source = getTopicDragData(event.operation.source?.data);
    setActiveTopicId(source?.topicId ?? null);
  }, [canReorderTopics]);
  const handleTopicDragEnd = useCallback(
    async (event: DragEndEvent) => {
      if (!canReorderTopics) {
        setActiveTopicId(null);
        return;
      }
      const source = getTopicDragData(event.operation.source?.data);
      const target = getTopicDragData(event.operation.target?.data);
      setActiveTopicId(null);
      if (
        event.canceled ||
        !source ||
        !target ||
        source.sessionId !== target.sessionId
      ) {
        return;
      }

      const group = orderedSessionGroups.find((item) => {
        const session = sessionByDate[item.date.slice(0, 10)];
        return session?.id === source.sessionId;
      });
      if (!group) return;

      const nextTopicIds = moveTopicBefore(
        group.topics.map((topic) => topic.id),
        source.topicId,
        target.topicId,
      );
      if (!nextTopicIds) return;

      const previousOrder = topicOrderBySession[source.sessionId];
      setTopicOrderBySession((current) => ({
        ...current,
        [source.sessionId]: nextTopicIds,
      }));
      setReorderingSessionId(source.sessionId);
      try {
        await reorderMutation.mutateAsync({
          sessionId: source.sessionId,
          topicIds: nextTopicIds,
        });
      } catch {
        setTopicOrderBySession((current) => {
          const next = { ...current };
          if (previousOrder) {
            next[source.sessionId] = previousOrder;
          } else {
            delete next[source.sessionId];
          }
          return next;
        });
        showNotification({
          type: "error",
          message: "议题顺序保存失败，请稍后重试",
        });
      } finally {
        setReorderingSessionId(null);
      }
    },
    [
      canReorderTopics,
      orderedSessionGroups,
      sessionByDate,
      topicOrderBySession,
      reorderMutation,
    ],
  );
  return (
    <div
      className={`relative flex min-h-0 min-w-0 flex-1 flex-col ${frameStyles.page} project-space-renewal-page`}
    >
      <div className={frameStyles.surface}>
        <PageHeader
          title={title}
          showIcon={false}
          variant="management"
          className={frameStyles.header}
        />

        <div className={`flex flex-col gap-3 ${frameStyles.body}`}>
          {/* 工具栏：Tabs + 搜索 + 按钮 */}
          <div className="flex items-center gap-6">
            {/* 职能 Tabs */}
            <div className="flex min-w-0 flex-1 items-center">
              <Tabs
                type="primary"
                size="sm"
                value={activeTab}
                removeTabsPx
                removeAnimation
                aria-label={
                  categoryTab === "function" ? "按职能筛选议题" : "按标签筛选议题"
                }
                onChange={(next) => {
                  if (next) setActiveTab(next as TopicFilterValue);
                }}
              >
                <Tabs.List>
                  {(categoryTab === "function"
                    ? FILTER_TABS
                    : CATEGORY_FILTER_TABS
                  ).map((tab) => (
                    <Tabs.Tab key={tab.value} value={tab.value}>
                      {tab.label}
                    </Tabs.Tab>
                  ))}
                </Tabs.List>
              </Tabs>
            </div>

            {/* 职能/标签 切换 + 搜索 + 提报按钮 */}
            <div className="flex shrink-0 items-center gap-2">
              {/* 职能/标签 胶囊切换 */}
              <div className="inline-flex items-center rounded-[6px] bg-[var(--color-cmpt-input,var(--app-surface-alt))] p-0.5">
                {CATEGORY_TABS.map((tab) => (
                  <button
                    key={tab.value}
                    type="button"
                    className={`h-[26px] rounded-[4px] border-0 px-4 text-[14px] font-medium leading-[1.3] transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-brand-primary,var(--app-accent))] focus-visible:ring-offset-2 ${
                      categoryTab === tab.value
                        ? "bg-[var(--color-layer-active,var(--app-surface))] text-[var(--color-text-text-primary,var(--app-text))] shadow-[0_1px_2px_rgba(16,24,40,0.08)]"
                        : "bg-transparent text-[var(--color-text-text-secondary,var(--app-text-secondary))] hover:text-[var(--color-text-text-primary,var(--app-text))]"
                    }`}
                    aria-pressed={categoryTab === tab.value}
                    onClick={() => {
                      setCategoryTab(tab.value);
                      setActiveTab("all");
                    }}
                  >
                    {tab.label}
                  </button>
                ))}
              </div>

              {/* 搜索框 */}
              <SearchInput
                size="sm"
                placeholder="搜索题目、分享人"
                value={searchValue}
                onChange={(e) => setSearchValue(e.currentTarget.value)}
                className="w-[200px]"
              />

              {/* 议题提报按钮 */}
              <Button
                type="primary"
                size="sm"
                h={32}
                radius={999}
                leftSection={<Plus size={16} />}
                onClick={handleCreate}
              >
                议题提报
              </Button>
            </div>
          </div>

          {/* 内容区：按期次分组 */}
          <div className="flex flex-1 flex-col overflow-auto pb-4">
            {isLoading ? (
              <div className="flex flex-1 items-center justify-center">
                <EmptyState label="加载中..." />
              </div>
            ) : isError ? (
              <div className="flex flex-1 items-center justify-center">
                <EmptyState label="议题列表加载失败，请稍后重试" />
              </div>
            ) : isEmpty ? (
              <div className="flex flex-1 items-center justify-center">
                <EmptyState label="暂无议题" />
              </div>
            ) : (
              <>
                <DragDropProvider
                  sensors={TOPIC_DND_SENSORS}
                  onDragStart={handleTopicDragStart}
                  onDragEnd={handleTopicDragEnd}
                >
                  {orderedSessionGroups.map((group, index) => (
                  <SessionCard
                    key={group.date}
                    date={group.date}
                    sessionNo={group.sessionNo}
                    topics={group.topics}
                    status={group.status}
                    onEditTopic={handleEditTopic}
                    onAddVideo={() => handleAddVideo(group.date)}
                    session={sessionByDate[group.date.slice(0, 10)]}
                    reorderEnabled={
                      canReorderTopics &&
                      reorderingSessionId !==
                        sessionByDate[group.date.slice(0, 10)]?.id
                    }
                    isFirst={index === 0}
                    onOpenDetails={() => handleOpenDetails(group)}
                  />
                ))}
                <DragOverlay>
                  {activeTopic ? (
                    <div className="flex h-[44px] items-center gap-2 rounded-[8px] bg-[var(--color-layer-active,var(--app-surface))] px-3 shadow-[0_8px_24px_rgba(16,24,40,0.16)]">
                      <TopicIcon className="size-[14px] shrink-0 text-[var(--color-text-text-tertiary,var(--app-text-muted))]" />
                      <span className="truncate text-[13px] text-[var(--color-text-text-primary,var(--app-text))]">
                        {activeTopic.title}
                      </span>
                    </div>
                  ) : null}
                </DragOverlay>
                </DragDropProvider>
                <div className="text-right text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                  共 {total} 条议题
                </div>
              </>
            )}
          </div>
        </div>
      </div>
      <TopicSubmissionDialog
        open={topicSubmissionOpen}
        spaceId={spaceId}
        topic={editingTopic}
        onOpenChange={setTopicSubmissionOpen}
      />
      <SessionDetailDialog
        group={
          detailGroup ?? {
            date: "",
            sessionNo: 0,
            topics: [],
            status: "unshared",
          }
        }
        open={Boolean(detailGroup)}
        onOpenChange={(open) => {
          if (!open) setDetailGroup(null);
        }}
      />
      <MeetingVideoDialog
        session={videoSession}
        open={videoDialogOpen}
        onOpenChange={(open) => {
          setVideoDialogOpen(open);
          if (!open) setVideoSession(null);
        }}
      />
    </div>
  );
}
