import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { ChangeEventHandler, ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type * as VibeShareApi from "@/api/vibeShareApi";

const { createTopic, deleteAttachment, updateTopic, uploadAttachment, uploadPreUploadAttachment, useAllUsersQuery } = vi.hoisted(() => ({
  createTopic: vi.fn(),
  deleteAttachment: vi.fn(),
  updateTopic: vi.fn(),
  uploadAttachment: vi.fn(),
  uploadPreUploadAttachment: vi.fn(),
  useAllUsersQuery: vi.fn(),
}));

vi.mock("@/api/vibeShareApi", async (importOriginal) => ({
  ...(await importOriginal<typeof VibeShareApi>()),
  useCreateVibeShareTopicMutation: () => ({ isPending: false, mutateAsync: createTopic }),
  useUpdateVibeShareTopicMutation: () => ({ isPending: false, mutateAsync: updateTopic }),
  deleteVibeShareAttachment: deleteAttachment,
  uploadVibeShareAttachmentPreUpload: uploadPreUploadAttachment,
  uploadVibeShareTopicAttachment: uploadAttachment,
}));

vi.mock("@/api/requirementApi", () => ({
  useAllUsersQuery,
}));

vi.mock("@/ui/FileUpload", () => ({
  FileUpload: ({ value, onChange, accept, validateFile }: { value: Array<{ id: string; file: File }>; onChange: (value: Array<{ id: string; file: File }>) => void; accept?: string; validateFile?: (file: File) => string | null }) => (
    <div data-testid="file-upload" data-accept={accept ?? ""} data-invalid-file-message={validateFile?.(new File(["content"], "notes.txt", { type: "text/plain" })) ?? ""} data-markdown-file-message={validateFile?.(new File(["# notes"], "notes.md", { type: "text/markdown" })) ?? ""}>
      {value.map((item) => <span key={item.id}>{item.file.name}</span>)}
      <button
        type="button"
        onClick={() => onChange([{ id: "file-1", file: new File(["content"], "share.pdf", { type: "application/pdf" }) }])}
      >
        选择附件
      </button>
    </div>
  ),
}));

vi.mock("@/ui/UserSelect", () => ({
  UserSelect: ({ options }: { options: Array<{ value: string; label: string }> }) => (
    <div data-testid="speaker-options">{options.map((option) => <span key={option.value}>{option.label}</span>)}</div>
  ),
}));

vi.mock("@/ui", () => {
  const MockDialog = Object.assign(
    ({ open, children }: { open: boolean; children?: ReactNode }) =>
      open ? <div role="dialog">{children}</div> : null,
    {
      Content: ({ children }: { children?: ReactNode }) => <div>{children}</div>,
      Header: ({ children }: { children?: ReactNode }) => <div>{children}</div>,
      Body: ({ children }: { children?: ReactNode }) => <div>{children}</div>,
      Footer: ({ children }: { children?: ReactNode }) => <div>{children}</div>,
    },
  );

  return {
    Dialog: MockDialog,
    RightDrawer: ({
      open,
      children,
    }: {
      open: boolean;
      children?: ReactNode | ((args: { close: () => void }) => ReactNode);
    }) => (
      <div>
        {open && typeof children === "function" ? children({ close: () => undefined }) : null}
      </div>
    ),
    Tag: ({ children }: { children?: ReactNode }) => <span>{children}</span>,
  };
});

vi.mock("@gate/gate-ui", () => {
  const MockButton = ({
    children,
    onClick,
    disabled,
  }: {
    children?: ReactNode;
    onClick?: () => void;
    disabled?: boolean;
  }) => <button disabled={disabled} onClick={onClick}>{children}</button>;

  const MockInput = Object.assign(
    ({
      value,
      onChange,
      rightSection: _rightSection,
      classNames: _classNames,
      ...props
    }: {
      value?: string;
      onChange?: ChangeEventHandler<HTMLInputElement>;
      rightSection?: ReactNode;
      classNames?: unknown;
      [key: string]: unknown;
    }) => <input value={value ?? ""} onChange={onChange} {...props} />,
    {
      Wrapper: ({ children, label }: { children?: ReactNode; label?: ReactNode }) => (
        <label>
          {label}
          {children}
        </label>
      ),
    },
  );

  const MockSelect = ({
    data = [],
    value,
    onChange,
    placeholder,
    classNames: _classNames,
    ...props
  }: {
    data?: Array<{ value: string; label: string }> | string[];
    value?: string | null;
    onChange?: (value: string | null) => void;
    placeholder?: string;
    classNames?: unknown;
    [key: string]: unknown;
  }) => (
    <select
      value={value ?? ""}
      aria-label={placeholder}
      onChange={(event) => onChange?.(event.currentTarget.value || null)}
      {...props}
    >
      <option key="__empty" value="">{placeholder}</option>
      {data.map((item, index) => {
        const option = typeof item === "string" ? { value: item, label: item } : item;
        return (
          <option key={option.value + "-" + index} value={option.value}>
            {option.label}
          </option>
        );
      })}
    </select>
  );

  return {
    Avatar: ({ name }: { name?: string }) => <span>{name}</span>,
    Button: MockButton,
    Input: MockInput,
    NumberInputV2: ({ value, onChange, allowDecimal }: { value?: number | string; onChange?: (value: number | string) => void; allowDecimal?: boolean }) => (
      <input data-testid="duration-input" data-allow-decimal={String(allowDecimal)} type="number" value={value ?? ""} onChange={(event) => onChange?.(event.currentTarget.value)} />
    ),
    Select: MockSelect,
    Switch: ({ checked, onChange }: { checked?: boolean; onChange?: ChangeEventHandler<HTMLInputElement> }) => (
      <input type="checkbox" checked={checked} onChange={onChange} />
    ),
    Textarea: ({ value, onChange }: { value?: string; onChange?: ChangeEventHandler<HTMLTextAreaElement> }) => (
      <textarea value={value ?? ""} onChange={onChange} />
    ),
    showNotification: vi.fn(),
  };
});

// Dynamic import is required so the component loads after the test-only module mocks.
const { TopicSubmissionDialog } = await import("./TopicSubmissionDialog");

describe("TopicSubmissionDialog", () => {
  const draftStorageKey = "aicp:vibe-share:topic-draft:space-1";

  beforeEach(() => {
    localStorage.removeItem(draftStorageKey);
    createTopic.mockReset();
    deleteAttachment.mockReset();
    updateTopic.mockReset();
    uploadAttachment.mockReset();
    uploadPreUploadAttachment.mockReset();
    useAllUsersQuery.mockReset();
    useAllUsersQuery.mockReturnValue({
      data: [{ id: "user-2", userKey: "other-user", username: "Other User" }],
      isLoading: false,
      isFetching: false,
    });
    createTopic.mockResolvedValue({ id: "topic-1", version: 1 });
    deleteAttachment.mockResolvedValue(undefined);
    updateTopic.mockResolvedValue({ id: "topic-1", version: 2 });
    uploadAttachment.mockResolvedValue({
      id: "attachment-1",
      fileName: "share.pdf",
      contentType: "application/pdf",
      sizeBytes: 7,
      uploadStatus: "ready",
    });
    uploadPreUploadAttachment.mockResolvedValue({
      id: "attachment-1",
      fileName: "share.pdf",
      contentType: "application/pdf",
      sizeBytes: 7,
      uploadStatus: "ready",
    });
  });

  afterEach(() => {
    localStorage.removeItem(draftStorageKey);
  });
  it("hides edit-only fields when submitting a new topic", () => {
    render(
      <TopicSubmissionDialog
        open
        spaceId="space-1"
        onOpenChange={vi.fn()}
      />,
    );

    expect(screen.queryByText("分享日期")).toBeNull();
    expect(screen.queryByText("是否接入CoDrive")).toBeNull();
    expect(screen.queryByText("是否已落地")).toBeNull();
    expect(screen.queryByText("是否后续跟进")).toBeNull();
    expect(screen.queryByText("是否展示")).toBeNull();
  });
  it("lists active users without a wildcard space scope", () => {
    render(
      <TopicSubmissionDialog
        open
        spaceId="space-1"
        onOpenChange={vi.fn()}
      />,
    );

    expect(screen.getByText("Other User")).toBeTruthy();
    expect(useAllUsersQuery).toHaveBeenCalledWith(
      { status: "ACTIVE", pageSize: 100 },
      { enabled: true },
    );
  });

  it("requires a speaker before submitting a new topic", () => {
    render(
      <TopicSubmissionDialog
        open
        spaceId="space-1"
        onOpenChange={vi.fn()}
      />,
    );

    fireEvent.change(screen.getByRole("textbox", { name: "议题名称" }), {
      target: { value: "待提交议题" },
    });
    fireEvent.change(screen.getByLabelText("所属职能"), { target: { value: "FE" } });
    fireEvent.change(screen.getByLabelText("分享类别"), { target: { value: "codrive" } });
    fireEvent.change(screen.getByTestId("duration-input"), { target: { value: "20" } });

    expect((screen.getByRole("button", { name: "提交议题" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("requires a speaker before saving topic edits", () => {
    render(
      <TopicSubmissionDialog
        open
        spaceId="space-1"
        onOpenChange={vi.fn()}
        topic={{
          id: "topic-1",
          spaceId: "space-1",
          title: "可编辑议题",
          function: "FE",
          category: "internal_efficiency",
          durationMinutes: 20,
          speakerIds: [],
          shareDate: "2026-08-26",
          materialDescription: "材料",
          integratesCodrive: true,
          implemented: false,
          needsFollowUp: true,
          displayed: true,
          status: "submitted",
          version: 1,
        }}
      />,
    );

    expect((screen.getByRole("button", { name: "保存修改" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("shows edit-only fields when editing a topic", () => {
    render(
      <TopicSubmissionDialog
        open
        spaceId="space-1"
        onOpenChange={vi.fn()}
        topic={{
          id: "topic-1",
          spaceId: "space-1",
          title: "议题",
          function: "FE",
          category: "internal_efficiency",
          durationMinutes: 20,
          speakerIds: ["user-1"],
          shareDate: "2026-08-26",
          materialDescription: "材料",
          attachments: [{
            id: "attachment-1",
            fileName: "existing.pdf",
            contentType: "application/pdf",
            sizeBytes: 7,
            uploadStatus: "ready",
          }],
          integratesCodrive: true,
          implemented: false,
          needsFollowUp: true,
          displayed: true,
          status: "submitted",
          version: 1,
        }}
      />,
    );

    expect(screen.getByText("分享日期")).toBeTruthy();
    expect(screen.getByText("是否接入CoDrive")).toBeTruthy();
    expect(screen.getByText("是否已落地")).toBeTruthy();
    expect(screen.getByText("是否后续跟进")).toBeTruthy();
    expect(screen.getByText("是否展示")).toBeTruthy();
    expect(screen.getByText("existing.pdf")).toBeTruthy();
  });
  it("includes spaceId when updating an existing topic", async () => {
    render(
      <TopicSubmissionDialog
        open
        spaceId="*"
        onOpenChange={vi.fn()}
        topic={{
          id: "topic-1",
          spaceId: "*",
          title: "可编辑议题",
          function: "FE",
          category: "internal_efficiency",
          durationMinutes: 20,
          speakerIds: ["user-1"],
          shareDate: "2026-08-26",
          materialDescription: "材料",
          integratesCodrive: true,
          implemented: false,
          needsFollowUp: true,
          displayed: true,
          status: "submitted",
          version: 1,
        }}
      />,
    );

    fireEvent.click(screen.getByText("保存修改"));
    fireEvent.click(screen.getByText("确定"));

    await waitFor(() => expect(updateTopic).toHaveBeenCalledWith({
      topicId: "topic-1",
      input: expect.objectContaining({
        spaceId: "*",
        version: 1,
        submit: true,
      }),
    }));
  });
  it("restores a saved local draft when opening a new topic", () => {
    localStorage.setItem(draftStorageKey, JSON.stringify({
      title: "本地草稿议题",
      functionKey: "FE",
      category: "codrive",
      durationMinutes: 30,
      speakerIds: ["user-2"],
      materialDescription: "草稿材料说明",
      integratesCodrive: false,
      implemented: false,
      needsFollowUp: true,
      displayed: true,
    }));

    render(
      <TopicSubmissionDialog
        open
        spaceId="space-1"
        onOpenChange={vi.fn()}
      />,
    );

    expect(screen.getByDisplayValue("本地草稿议题")).toBeTruthy();
    expect(screen.getByDisplayValue("30")).toBeTruthy();
    expect(screen.getByDisplayValue("草稿材料说明")).toBeTruthy();
  });

  it("saves a draft locally without calling topic or attachment APIs", () => {
    const onOpenChange = vi.fn();
    render(
      <TopicSubmissionDialog
        open
        spaceId="space-1"
        onOpenChange={onOpenChange}
      />,
    );

    fireEvent.change(screen.getByRole("textbox", { name: "议题名称" }), {
      target: { value: "待完善议题" },
    });
    fireEvent.click(screen.getByText("保存草稿"));

    expect(createTopic).not.toHaveBeenCalled();
    expect(updateTopic).not.toHaveBeenCalled();
    expect(uploadAttachment).not.toHaveBeenCalled();
    expect(JSON.parse(localStorage.getItem(draftStorageKey) ?? "null")).toMatchObject({
      title: "待完善议题",
      durationMinutes: 20,
    });
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("saves a draft with immediately uploaded attachment references", async () => {
    const onOpenChange = vi.fn();
    render(
      <TopicSubmissionDialog
        open
        spaceId="space-1"
        onOpenChange={onOpenChange}
      />,
    );

    fireEvent.change(screen.getByRole("textbox", { name: "议题名称" }), {
      target: { value: "带附件的议题" },
    });
    fireEvent.click(screen.getByRole("button", { name: "选择附件" }));
    await waitFor(() => expect(uploadPreUploadAttachment).toHaveBeenCalledWith("space-1", expect.any(String), expect.any(File)));
    await waitFor(() => expect(screen.getByText("share.pdf")).toBeTruthy());
    fireEvent.click(screen.getByText("保存草稿"));

    expect(createTopic).not.toHaveBeenCalled();
    expect(updateTopic).not.toHaveBeenCalled();
    expect(uploadAttachment).not.toHaveBeenCalled();
    expect(JSON.parse(localStorage.getItem(draftStorageKey) ?? "null")).toMatchObject({
      title: "带附件的议题",
      draftKey: expect.any(String),
      attachments: [{ id: "attachment-1", fileName: "share.pdf" }],
    });
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("uploads attachments immediately and binds their ids on submit", async () => {
    localStorage.setItem(draftStorageKey, JSON.stringify({ speakerIds: ["user-2"] }));
    render(
      <TopicSubmissionDialog
        open
        spaceId="space-1"
        onOpenChange={vi.fn()}
      />,
    );

    fireEvent.change(screen.getByRole("textbox", { name: "议题名称" }), {
      target: { value: "提交附件议题" },
    });
    fireEvent.change(screen.getByLabelText("所属职能"), { target: { value: "FE" } });
    fireEvent.change(screen.getByLabelText("分享类别"), { target: { value: "codrive" } });
    fireEvent.change(screen.getByTestId("duration-input"), { target: { value: "20" } });
    fireEvent.click(screen.getByRole("button", { name: "选择附件" }));
    await waitFor(() => expect(uploadPreUploadAttachment).toHaveBeenCalledWith("space-1", expect.any(String), expect.any(File)));
    await waitFor(() => expect(screen.getByText("share.pdf")).toBeTruthy());
    fireEvent.click(screen.getByText("提交议题"));
    fireEvent.click(screen.getByText("确定"));

    await waitFor(() => expect(createTopic).toHaveBeenCalledWith(expect.objectContaining({
      submit: true,
      attachmentIds: ["attachment-1"],
      draftKey: expect.any(String),
    })));
    expect(uploadAttachment).not.toHaveBeenCalled();
  });

  it("limits attachments to ZIP, HTML, PDF, Markdown, and images", () => {
    render(
      <TopicSubmissionDialog
        open
        spaceId="space-1"
        onOpenChange={vi.fn()}
      />,
    );

    const fileUpload = screen.getByTestId("file-upload");
    expect(fileUpload.getAttribute("data-accept")).toBe(".zip,.html,.htm,.pdf,.md,.markdown,image/*");
    expect(fileUpload.getAttribute("data-invalid-file-message")).toBe("仅支持 ZIP、HTML、PDF、Markdown 或图片文件");
    expect(fileUpload.getAttribute("data-markdown-file-message")).toBe("");
  });

  it("rejects decimal durations for a new topic", () => {
    render(
      <TopicSubmissionDialog
        open
        spaceId="space-1"
        onOpenChange={vi.fn()}
      />,
    );

    const durationInput = screen.getByTestId("duration-input") as HTMLInputElement;
    expect(durationInput.dataset.allowDecimal).toBe("false");
    fireEvent.change(durationInput, { target: { value: "12.5" } });
    expect(durationInput.value).toBe("");
  });

  it("clears the local draft when the form is cleared", () => {
    localStorage.setItem(draftStorageKey, JSON.stringify({ title: "待清空" }));

    render(
      <TopicSubmissionDialog
        open
        spaceId="space-1"
        onOpenChange={vi.fn()}
      />,
    );

    fireEvent.click(screen.getByText("清空"));

    expect(localStorage.getItem(draftStorageKey)).toBeNull();
    expect((screen.getByRole("textbox", { name: "议题名称" }) as HTMLInputElement).value).toBe("");
  });

  it("clears the local draft after a successful submission", async () => {
    localStorage.setItem(draftStorageKey, JSON.stringify({
      title: "可提交议题",
      functionKey: "FE",
      category: "codrive",
      durationMinutes: 30,
      speakerIds: ["user-2"],
      materialDescription: "材料",
      integratesCodrive: false,
      implemented: false,
      needsFollowUp: false,
      displayed: true,
    }));

    render(
      <TopicSubmissionDialog
        open
        spaceId="space-1"
        onOpenChange={vi.fn()}
      />,
    );

    fireEvent.click(screen.getByText("提交议题"));
    fireEvent.click(screen.getByText("确定"));

    await waitFor(() => expect(createTopic).toHaveBeenCalled());
    expect(localStorage.getItem(draftStorageKey)).toBeNull();
  });
});
