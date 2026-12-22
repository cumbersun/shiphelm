import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const { del, get, patch, post, put } = vi.hoisted(() => ({
  del: vi.fn(),
  get: vi.fn(),
  patch: vi.fn(),
  post: vi.fn(),
  put: vi.fn(),
}));
vi.mock("@/utils/request", () => ({
  request: { delete: del, get, patch, post, put },
}));

import {
  buildSessionGroups,
  createVibeShareTopic,
  deleteVibeShareAttachment,
  getVibeShareAttachmentDownloadURL,
  getVibeShareStatistics,
  listVibeShareSessions,
  replaceVibeShareSessionOrder,
  updateVibeShareMeetingVideo,
  updateVibeShareTopic,
  uploadVibeShareAttachmentPreUpload,
  uploadVibeShareTopicAttachment,
  useUpdateVibeShareTopicMutation,
} from "./vibeShareApi";

describe("Vibe share topic submission API", () => {
  beforeEach(() => {
    del.mockReset();
    patch.mockReset();
    post.mockReset();
    get.mockReset();
    put.mockReset();
  });

  it("loads statistics without an explicit workspace scope", async () => {
    const statistics = {
      metrics: { submitted: 24, delivered: 3, codrive: 17 },
      rates: { delivered: 0.125, codrive: 0.708, conversion: 5.667 },
      functions: null,
      funnel: ["submitted", "delivered", "codrive"],
      details: [
        {
          topic: "AI Agent 分享",
          speakers: ["user-1"],
          shareDate: "2026-09-22",
          status: "submitted",
        },
      ],
    };
    get.mockResolvedValueOnce({ data: statistics });

    await expect(
      getVibeShareStatistics({}),
    ).resolves.toEqual(statistics);

    expect(get).toHaveBeenCalledWith("/api/vibe-share/statistics", {
      params: {},
    });
  });
  it("creates a topic with its selected draft or submit state", async () => {
    const topic = { id: "topic-1", title: "AI Agent 分享" };
    post.mockResolvedValueOnce({ data: topic });

    await expect(
      createVibeShareTopic({
        spaceId: "*",
        title: "AI Agent 分享",
        functionKey: "AI",
        shareCategory: "ai_product",
        durationMinutes: 20,
        speakerIds: ["user-1"],
        materialDescription: "复盘实践",
        submit: true,
      }),
    ).resolves.toEqual(topic);

    expect(post).toHaveBeenCalledWith(
      "/api/vibe-share/topics",
      expect.objectContaining({
        spaceId: "*",
        title: "AI Agent 分享",
        submit: true,
      }),
    );
  });
  it("updates an existing topic with its optimistic-lock version", async () => {
    const topic = {
      id: "topic-1",
      title: "更新后的 AI Agent 分享",
      version: 2,
    };
    patch.mockResolvedValueOnce({ data: topic });

    await expect(
      updateVibeShareTopic("topic-1", {
        spaceId: "*",
        title: "更新后的 AI Agent 分享",
        version: 1,
      }),
    ).resolves.toEqual(topic);

    expect(patch).toHaveBeenCalledWith("/api/vibe-share/topics/topic-1", {
      spaceId: "*",
      title: "更新后的 AI Agent 分享",
      version: 1,
    });
  });
  it("invalidates sessions after updating a topic", async () => {
    patch.mockResolvedValueOnce({
      data: { id: "topic-1", spaceId: "space-1", version: 2 },
    });
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const wrapper = ({ children }: { children: ReactNode }) =>
      createElement(QueryClientProvider, { client: queryClient }, children);
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");
    const { result } = renderHook(() => useUpdateVibeShareTopicMutation(), { wrapper });

    await act(async () => {
      await result.current.mutateAsync({
        topicId: "topic-1",
        input: { spaceId: "*", version: 1, title: "更新后的议题" },
      });
    });

    expect(invalidate).toHaveBeenCalledWith({ queryKey: ["vibe-share-topics"] });
    expect(invalidate).toHaveBeenCalledWith({
      queryKey: ["vibe-share-sessions", "*"],
    });
  });

  it("uploads a selected attachment as multipart data after the topic exists", async () => {
    post.mockResolvedValueOnce({ data: { id: "attachment-1" } });
    const file = new File(["slides"], "share.pdf", { type: "application/pdf" });

    await uploadVibeShareTopicAttachment("topic-1", file);

    const [url, body, options] = post.mock.calls[0];
    expect(url).toBe("/api/vibe-share/topics/topic-1/attachments");
    expect(body).toBeInstanceOf(FormData);
    expect(body.get("file")).toBe(file);
    expect(options).toEqual({
      headers: { "Content-Type": "multipart/form-data" },
      timeout: 120_000,
    });
  });

  it("uploads an unbound attachment with its workspace and draft key", async () => {
    post.mockResolvedValueOnce({ data: { id: "attachment-1", fileName: "share.pdf" } });
    const file = new File(["slides"], "share.pdf", { type: "application/pdf" });

    await uploadVibeShareAttachmentPreUpload("*", "draft-1", file);

    const [url, body, options] = post.mock.calls[0];
    expect(url).toBe("/api/vibe-share/attachments:pre-upload");
    expect(body).toBeInstanceOf(FormData);
    expect(body.get("spaceId")).toBe("*");
    expect(body.get("draftKey")).toBe("draft-1");
    expect(body.get("file")).toBe(file);
    expect(options).toEqual({
      headers: { "Content-Type": "multipart/form-data" },
      timeout: 120_000,
    });
  });

  it("deletes an unbound attachment with ownership parameters", async () => {
    await deleteVibeShareAttachment("attachment-1", { spaceId: "*", draftKey: "draft-1" });

    expect(del).toHaveBeenCalledWith(
      "/api/vibe-share/attachments/attachment-1?spaceId=*&draftKey=draft-1",
    );
  });
  it("loads a topic attachment download URL", async () => {
    get.mockResolvedValueOnce({ data: { url: "https://download.example/file" } });

    await expect(getVibeShareAttachmentDownloadURL("attachment/1")).resolves.toEqual({
      url: "https://download.example/file",
    });

    expect(get).toHaveBeenCalledWith(
      "/api/vibe-share/attachments/attachment%2F1/download",
    );
  });
  it("lists sessions without an explicit workspace scope", async () => {
    const sessions = [
      {
        id: "session-1",
        spaceId: "*",
        sessionNo: 1,
        shareDate: "2026-09-23",
        status: "shared",
        archiveStatus: "active",
        meetingVideoUrl: "https://example.com/video",
      },
    ];
    get.mockResolvedValueOnce({ data: sessions });
    await expect(listVibeShareSessions()).resolves.toEqual(sessions);
    expect(get).toHaveBeenCalledWith("/api/vibe-share/sessions");
  });

  it("updates a session meeting video URL", async () => {
    await updateVibeShareMeetingVideo(
      "session-1",
      "会议回放",
      "https://example.com/video",
    );
    expect(put).toHaveBeenCalledWith(
      "/api/vibe-share/sessions/session-1/meeting-video",
      { name: "会议回放", url: "https://example.com/video" },
    );
  });

  it("replaces topic order within a session", async () => {
    await replaceVibeShareSessionOrder("session-1", ["topic-2", "topic-1"]);
    expect(put).toHaveBeenCalledWith(
      "/api/vibe-share/sessions/session-1/order",
      { topicIds: ["topic-2", "topic-1"] },
    );
  });
});

describe("Vibe share session grouping", () => {
  it("uses the backend session status and session number", () => {
    const topic = {
      id: "topic-1",
      spaceId: "*",
      title: "Topic",
      function: "FE",
      category: "ai_product",
      durationMinutes: 10,
      speakerIds: [],
      shareDate: "2099-01-02",
      status: "submitted",
    } as never;

    expect(buildSessionGroups([topic], [{
      id: "session-1",
      spaceId: "*",
      sessionNo: 7,
      shareDate: "2099-01-02",
      status: "shared",
      archiveStatus: "active",
      topicCount: 1,
      speakerCount: 0,
      totalMinutes: 10,
    }])).toEqual([expect.objectContaining({ sessionNo: 7, status: "shared" })]);
  });
});
