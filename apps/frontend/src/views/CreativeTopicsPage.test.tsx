import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { createContext, useContext, type ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type * as VibeShareApi from "@/api/vibeShareApi";

const {
  useVibeShareTopicsQuery,
  useVibeShareSessionsQuery,
  useReplaceVibeShareSessionOrderMutation,
  useUpdateVibeShareMeetingVideoMutation,
} = vi.hoisted(() => ({
  useVibeShareTopicsQuery: vi.fn(),
  useVibeShareSessionsQuery: vi.fn(),
  useReplaceVibeShareSessionOrderMutation: vi.fn(),
  useUpdateVibeShareMeetingVideoMutation: vi.fn(),
}));

vi.mock("@/api/vibeShareApi", async (importOriginal) => ({
  ...(await importOriginal<typeof VibeShareApi>()),
  useVibeShareTopicsQuery,
  useVibeShareSessionsQuery,
  useReplaceVibeShareSessionOrderMutation,
  useUpdateVibeShareMeetingVideoMutation,
}));
const dndMocks = vi.hoisted(() => ({
  onDragStart: undefined as ((event: unknown) => void) | undefined,
  onDragEnd:
    undefined as ((event: unknown) => void | Promise<void>) | undefined,
}));

vi.mock("@dnd-kit/react", () => ({
  DragDropProvider: ({
    children,
    onDragStart,
    onDragEnd,
  }: {
    children: ReactNode;
    onDragStart?: (event: unknown) => void;
    onDragEnd?: (event: unknown) => void | Promise<void>;
  }) => {
    dndMocks.onDragStart = onDragStart;
    dndMocks.onDragEnd = onDragEnd;
    return children;
  },
  DragOverlay: () => null,
  PointerSensor: { configure: () => ({}) },
  useDraggable: () => ({ ref: () => undefined, isDragging: false }),
  useDroppable: () => ({ ref: () => undefined, isDropTarget: false }),
}));

vi.mock("@dnd-kit/dom", () => ({
  PointerActivationConstraints: { Distance: class {} },
}));

const gateMocks = await import("@gate/gate-ui");
const MockAvatarGroup = ({ children }: { children: ReactNode }) => (
  <div>{children}</div>
);
const MockAvatar = ({
  name,
  src,
}: {
  name?: string;
  src?: string | null;
}) => <img alt={name} src={src ?? undefined} />;
const AvatarWithGroup = Object.assign(MockAvatar, { Group: MockAvatarGroup });
const TabContext = createContext<(value: string) => void>(() => undefined);
const MockTabs = Object.assign(
  ({
    children,
    onChange,
  }: {
    children: ReactNode;
    onChange: (value: string) => void;
  }) => <TabContext.Provider value={onChange}>{children}</TabContext.Provider>,
  {
    List: ({ children }: { children: ReactNode }) => (
      <div role="tablist">{children}</div>
    ),
    Tab: ({ children, value }: { children: ReactNode; value: string }) => {
      const onChange = useContext(TabContext);
      return (
        <button type="button" role="tab" onClick={() => onChange(value)}>
          {children}
        </button>
      );
    },
  },
);
const MockIcon = ({ icon }: { icon?: ReactNode }) => <>{icon}</>;
vi.doMock("@gate/gate-ui", () => ({
  ...gateMocks,
  Avatar: AvatarWithGroup,
  Icon: MockIcon,
  Tabs: MockTabs,
  Textarea: ({ value, onChange, ...props }: { value?: string; onChange?: (event: React.ChangeEvent<HTMLTextAreaElement>) => void }) => (
    <textarea value={value} onChange={onChange} {...props} />
  ),
}));

// Import after doMock so the page receives the test-only Tabs implementation.
const { CreativeTopicsPage } = await import("./CreativeTopicsPage");

vi.mock("@/ui/RightDrawer", () => ({ RightDrawer: () => null }));
vi.mock("@/views/TopicSubmissionDialog", () => ({
  TopicSubmissionDialog: () => null,
}));

describe("CreativeTopicsPage", () => {
  beforeEach(() => {
    dndMocks.onDragStart = undefined;
    dndMocks.onDragEnd = undefined;
    useReplaceVibeShareSessionOrderMutation.mockReturnValue({
      isPending: false,
      mutateAsync: vi.fn().mockResolvedValue(undefined),
    });
    useUpdateVibeShareMeetingVideoMutation.mockReturnValue({
      isPending: false,
      mutateAsync: vi.fn(),
    });
    useVibeShareSessionsQuery.mockReturnValue({
      data: [],
      isLoading: false,
      isError: false,
    });
    useVibeShareTopicsQuery.mockReturnValue({
      data: {
        items: [
          {
            id: "topic-1",
            spaceId: "space-1",
            title: "Heal Loop 自动诊断修复",
            function: "FE",
            category: "internal_efficiency",
            durationMinutes: 20,
            speakerIds: ["user-1"],
            speakers: [{ id: "user-1", name: "Abee-FE-RDJ", sortOrder: 1 }],
            shareDate: "2026-08-26",
            materialDescription: "复盘实践",
            integratesCodrive: false,
            implemented: false,
            needsFollowUp: false,
            displayed: true,
            status: "submitted",
            version: 1,
          },
        ],
        total: 1,
      },
      isError: false,
      isLoading: false,
    });
  });

  it("renders all topic speakers with their avatars", () => {
    useVibeShareTopicsQuery.mockReturnValue({
      data: {
        items: [
          {
            id: "topic-speakers",
            spaceId: "space-1",
            title: "多人分享议题",
            function: "FE",
            category: "internal_efficiency",
            durationMinutes: 20,
            speakerIds: ["user-1", "user-2"],
            speakers: [
              {
                id: "user-1",
                name: "Abee-FE-RDJ",
                avatarUrl: "https://avatar.example/abee.png",
                sortOrder: 1,
              },
              {
                id: "user-2",
                name: "Snow-BE-WEB3",
                avatarUrl: "https://avatar.example/snow.png",
                sortOrder: 2,
              },
            ],
            shareDate: "2026-08-26",
            integratesCodrive: false,
            implemented: false,
            needsFollowUp: false,
            displayed: true,
            status: "submitted",
            version: 1,
          },
        ],
        total: 1,
      },
      isError: false,
      isLoading: false,
    });

    render(
      <MemoryRouter initialEntries={["/creative/topics?spaceId=space-1"]}>
        <CreativeTopicsPage title="议题列表" />
      </MemoryRouter>,
    );

    const row = document.querySelector<HTMLElement>(
      '[data-topic-id="topic-speakers"]',
    );
    if (!row) throw new Error("topic row was not rendered");

    expect(
      within(row)
        .getAllByRole("img")
        .map((avatar) => avatar.getAttribute("src")),
    ).toEqual([
      "https://avatar.example/abee.png",
      "https://avatar.example/snow.png",
    ]);
    const speakerName = within(row).getByText("Abee-FE-RDJ");
    expect(speakerName).toBeTruthy();
    expect(speakerName.classList.contains("min-w-0")).toBe(true);
    expect(speakerName.classList.contains("flex-1")).toBe(true);
    expect(speakerName.classList.contains("shrink-0")).toBe(false);
  });
  it("opens the selected session detail dialog from its title", () => {
    render(
      <MemoryRouter initialEntries={["/creative/topics?spaceId=space-1"]}>
        <CreativeTopicsPage title="议题列表" />
      </MemoryRouter>,
    );

    fireEvent.click(
      screen.getByRole("button", { name: "查看 VibeCoding 第 1 期详情" }),
    );

    expect(screen.getByTestId("gate-modal-title").textContent).toBe(
      "VibeCoding第1期",
    );
    expect(screen.getByText("分享日期")).toBeTruthy();
    expect(screen.getByText("2026-08-26 周三")).toBeTruthy();
    expect(screen.getByText("1个")).toBeTruthy();
    expect(
      screen.getAllByText("Heal Loop 自动诊断修复").length,
    ).toBeGreaterThanOrEqual(2);
    fireEvent.click(screen.getByRole("tab", { name: "Lark群文案" }));
    expect(screen.getByText(/📣 VibeCoding 第 1 期/)).toBeTruthy();
    expect(screen.getByText(/📎 分享材料：复盘实践/)).toBeTruthy();
    expect(screen.getByText(/【内部提效】/)).toBeTruthy();
  });
  it("counts and displays historical speakers without local user IDs", () => {
    useVibeShareTopicsQuery.mockReturnValue({
      data: {
        items: [{
          id: "topic-legacy-speakers",
          spaceId: "space-1",
          title: "历史多人分享",
          function: "FE",
          category: "internal_efficiency",
          durationMinutes: 20,
          speakerIds: [],
          speakers: [
            { id: "", name: "Legacy One", sortOrder: 1 },
            { id: "", name: "Legacy Two", sortOrder: 2 },
          ],
          shareDate: "2026-08-26",
          integratesCodrive: false,
          implemented: false,
          needsFollowUp: false,
          displayed: true,
          status: "submitted",
          version: 1,
        }],
        total: 1,
      },
      isError: false,
      isLoading: false,
    });
    render(
      <MemoryRouter initialEntries={["/creative/topics?spaceId=space-1"]}>
        <CreativeTopicsPage title="议题列表" />
      </MemoryRouter>,
    );

    fireEvent.click(screen.getByRole("button", { name: "查看 VibeCoding 第 1 期详情" }));
    expect(screen.getByText("2位")).toBeTruthy();
    fireEvent.click(screen.getByRole("tab", { name: "Lark群文案" }));
    expect(screen.getByText(/分享人：Legacy One、Legacy Two/)).toBeTruthy();
  });
  it("synchronizes primary filters with the selected filter mode", () => {
    useVibeShareTopicsQuery.mockClear();
    render(
      <MemoryRouter initialEntries={["/creative/topics?spaceId=space-1"]}>
        <CreativeTopicsPage title="议题列表" />
      </MemoryRouter>,
    );

    fireEvent.click(screen.getByRole("tab", { name: "FE" }));
    fireEvent.click(screen.getByRole("button", { name: "标签" }));

    expect(screen.getByRole("tab", { name: "全部" })).toBeTruthy();
    expect(screen.getByRole("tab", { name: "AI产品" })).toBeTruthy();
    expect(screen.getByRole("tab", { name: "内部提效" })).toBeTruthy();
    expect(screen.getByRole("tab", { name: "Codrive" })).toBeTruthy();
    expect(screen.queryByRole("tab", { name: "FE" })).toBeNull();
    expect(useVibeShareTopicsQuery).toHaveBeenLastCalledWith(
      {
        functionKey: undefined,
        shareCategory: undefined,
        keyword: undefined,
      },
      { enabled: true },
    );

    fireEvent.click(screen.getByRole("tab", { name: "AI产品" }));
    expect(useVibeShareTopicsQuery).toHaveBeenLastCalledWith(
      {
        functionKey: undefined,
        shareCategory: "ai_product",
        keyword: undefined,
      },
      { enabled: true },
    );

    fireEvent.click(screen.getByRole("button", { name: "职能" }));
    expect(screen.getByRole("tab", { name: "FE" })).toBeTruthy();
    expect(screen.queryByRole("tab", { name: "AI产品" })).toBeNull();
  });
  it("debounces topic search requests for 300ms", () => {
    vi.useFakeTimers();
    const view = render(
      <MemoryRouter initialEntries={["/creative/topics?spaceId=space-1"]}>
        <CreativeTopicsPage title="议题列表" />
      </MemoryRouter>,
    );

    try {
      useVibeShareTopicsQuery.mockClear();
      fireEvent.change(screen.getByPlaceholderText("搜索题目、分享人"), {
        target: { value: "agent" },
      });

      expect(useVibeShareTopicsQuery).toHaveBeenLastCalledWith(
        {
          functionKey: undefined,
          shareCategory: undefined,
          keyword: undefined,
        },
        { enabled: true },
      );

      act(() => {
        vi.advanceTimersByTime(299);
      });
      expect(useVibeShareTopicsQuery).toHaveBeenLastCalledWith(
        {
          functionKey: undefined,
          shareCategory: undefined,
          keyword: undefined,
        },
        { enabled: true },
      );

      act(() => {
        vi.advanceTimersByTime(1);
      });
      expect(useVibeShareTopicsQuery).toHaveBeenLastCalledWith(
        {
          functionKey: undefined,
          shareCategory: undefined,
          keyword: "agent",
        },
        { enabled: true },
      );
    } finally {
      view.unmount();
      vi.useRealTimers();
    }
  });
  it("shows title actions only for available materials and attachments", () => {
    const renderPage = () =>
      render(
        <MemoryRouter initialEntries={["/creative/topics?spaceId=space-1"]}>
          <CreativeTopicsPage title="议题列表" />
        </MemoryRouter>,
      );

    const emptyActionView = renderPage();
    expect(screen.queryByRole("button", { name: "下载附件" })).toBeNull();
    expect(screen.queryByRole("button", { name: "打开材料链接" })).toBeNull();
    emptyActionView.unmount();

    const topic = {
      id: "topic-action",
      spaceId: "space-1",
      title: "带附件或材料的议题",
      function: "FE" as const,
      category: "internal_efficiency" as const,
      durationMinutes: 20,
      speakerIds: ["user-1"],
      shareDate: "2026-08-26",
      integratesCodrive: false,
      implemented: false,
      needsFollowUp: false,
      displayed: true,
      status: "submitted" as const,
      version: 1,
    };

    useVibeShareTopicsQuery.mockReturnValue({
      data: {
        items: [{ ...topic, materialDescription: "https://example.com/material" }],
        total: 1,
      },
      isError: false,
      isLoading: false,
    });
    const materialView = renderPage();
    expect(screen.getByRole("button", { name: "打开材料链接" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "下载附件" })).toBeNull();
    const open = vi.spyOn(window, "open").mockImplementation(() => null);
    fireEvent.click(screen.getByRole("button", { name: "打开材料链接" }));
    expect(open).toHaveBeenCalledWith(
      "https://example.com/material",
      "_blank",
      "noopener,noreferrer",
    );
    open.mockRestore();
    materialView.unmount();

    useVibeShareTopicsQuery.mockReturnValue({
      data: {
        items: [{ ...topic, attachmentIds: ["attachment-1"] }],
        total: 1,
      },
      isError: false,
      isLoading: false,
    });
    const attachmentView = renderPage();
    expect(screen.getByRole("button", { name: "下载附件" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "打开材料链接" })).toBeNull();
    attachmentView.unmount();
  });
  it("persists topic order within the dragged session", async () => {
    const firstTopic = {
      id: "topic-1",
      spaceId: "space-1",
      title: "第一个议题",
      function: "FE" as const,
      category: "internal_efficiency" as const,
      durationMinutes: 20,
      speakerIds: ["user-1"],
      shareDate: "2026-08-26",
      integratesCodrive: false,
      implemented: false,
      needsFollowUp: false,
      displayed: true,
      status: "submitted" as const,
      version: 1,
    };
    const secondTopic = {
      ...firstTopic,
      id: "topic-2",
      title: "第二个议题",
    };
    const mutateAsync = vi.fn().mockResolvedValue(undefined);
    useReplaceVibeShareSessionOrderMutation.mockReturnValue({
      isPending: false,
      mutateAsync,
    });
    useVibeShareSessionsQuery.mockReturnValue({
      data: [
        {
          id: "session-1",
          spaceId: "space-1",
          sessionNo: 1,
          shareDate: "2026-08-26",
          status: "upcoming",
          archiveStatus: "active",
        },
      ],
      isLoading: false,
      isError: false,
    });
    useVibeShareTopicsQuery.mockReturnValue({
      data: { items: [firstTopic, secondTopic], total: 2 },
      isError: false,
      isLoading: false,
    });

    render(
      <MemoryRouter initialEntries={["/creative/topics?spaceId=space-1"]}>
        <CreativeTopicsPage title="议题列表" />
      </MemoryRouter>,
    );

    await act(async () => {
      dndMocks.onDragStart?.({
        operation: {
          source: {
            data: {
              type: "vibe-topic",
              topicId: "topic-2",
              sessionId: "session-1",
            },
          },
        },
      });
      await dndMocks.onDragEnd?.({
        canceled: false,
        operation: {
          source: {
            data: {
              type: "vibe-topic",
              topicId: "topic-2",
              sessionId: "session-1",
            },
          },
          target: {
            data: {
              type: "vibe-topic",
              topicId: "topic-1",
              sessionId: "session-1",
            },
          },
        },
      });
    });

    expect(mutateAsync).toHaveBeenCalledWith({
      sessionId: "session-1",
      topicIds: ["topic-2", "topic-1"],
    });
    expect(
      Array.from(document.querySelectorAll<HTMLElement>("[data-topic-id]")).map(
        (row) => row.dataset.topicId,
      ),
    ).toEqual(["topic-2", "topic-1"]);
  });
});
