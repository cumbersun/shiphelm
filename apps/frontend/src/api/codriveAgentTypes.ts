/**
 * Codrive Agent 会话协议类型（对齐 docs/agent/orchestrator/02-前后端交互契约.md）
 * 边界保持 snake_case；组件层可再映射 camelCase。
 */

// ─── Envelope ───────────────────────────────────────────────

export interface AgentError {
    code: string;
    message: string;
    retryable: boolean;
    details?: Record<string, unknown>;
}

export interface ApiEnvelope<T> {
    data: T | null;
    error: AgentError | null;
    trace_id: string;
}

// ─── Enums (02 §4) ──────────────────────────────────────────

export type MessageRole = 'user' | 'assistant';

export type MessageStatus = 'streaming' | 'completed' | 'failed' | 'cancelled';

export type RunStatus = 'running' | 'waiting_user' | 'completed' | 'failed' | 'cancelled';

export type ActionStatus =
    | 'pending_confirmation'
    | 'executing'
    | 'succeeded'
    | 'failed'
    | 'cancelled'
    | 'expired';

export type SseEventType =
    | 'progress'
    | 'tool_call'
    | 'message_delta'
    | 'message_completed'
    | 'confirm_required'
    | 'clarification_required'
    | 'action_result'
    | 'chips'
    | 'navigation_open'
    | 'thread_bound'
    | 'run_completed';

// ─── Page context (02 §3.1) ─────────────────────────────────

export interface AgentContextNode {
    id?: string;
    node_code?: string;
    title?: string;
    status?: string;
    category?: string;
    assignee_user_id?: string;
    participant_user_ids?: string[];
}

export interface AgentContextMember {
    role_key: string;
    user_ids: string[];
}

export interface PageEntity {
    type?: string;
    id?: string;
    space_id?: string;
    space_name?: string;
    title?: string;
    version?: string;
    current_user_role?: string;
    current_user_roles?: string[];
    current_node?: AgentContextNode;
    nodes?: AgentContextNode[];
    members?: AgentContextMember[];
    filters?: Record<string, string | number | boolean | null | undefined>;
    [key: string]: unknown;
}

export interface PageContext {
    page_type: string;
    page_context_id: string;
    entity?: PageEntity | null;
}

export interface RecordPageContextVisitBody {
    context: PageContext & { page_type: 'requirement_detail' };
}

export interface PageTypeContract {
    page_type: string;
    label: string;
    page_context_required: boolean;
    supported_context_entities: string[];
    required_context_fields: string[];
    optional_context_fields: string[];
}

export interface AgentContracts {
    version: string;
    page_types: PageTypeContract[];
    message_roles: MessageRole[];
    message_statuses: MessageStatus[];
    run_statuses: RunStatus[];
    action_statuses: ActionStatus[];
}

// ─── Thread / messages ──────────────────────────────────────

export interface EnsureThreadData {
    thread_id: string;
    user_id: string;
    created: boolean;
}

export type AgentHistoryPresentation =
    | {
          kind: 'confirm';
          action_id: string;
          token: string;
          expires_at: string;
          action_status?: ActionStatus;
      }
    | {
          kind: 'action_result';
          action_id?: string;
          status: 'succeeded' | 'failed' | 'cancelled';
          text: string;
          error_code?: string;
          error_message?: string;
      };

export interface AgentHistoryMessage {
    message_id: string;
    thread_id: string;
    object_id?: string;
    page_type?: string;
    page_context_id?: string;
    role: MessageRole;
    status: MessageStatus;
    content: string;
    mentions?: AgentUserMention[];
    entity_list?: unknown;
    presentation?: AgentHistoryPresentation;
    created_at: string;
}

export interface AgentEntityListItem {
    type: 'requirement' | 'bug' | 'work_item';
    id: string;
    title: string;
    subtitle?: string;
    routeKey: 'requirement_detail' | 'bug_detail' | 'requirement_node_tasks';
    /** T101：work_item 走 requirement_node_tasks 路由需要的锚点（requirement_id/node_code）。 */
    params?: { requirement_id?: string; node_code?: string };
}

export interface ListMessagesParams {
    cursor?: string;
    limit?: number;
    object_id?: string;
}

export interface ListMessagesData {
    items: AgentHistoryMessage[];
    next_cursor: string | null;
    pending_workflow?: AgentPendingWorkflowSummary;
}

export interface AgentPendingWorkflowSummary {
    summary: string;
    awaiting: string;
    expires_at: string;
}

export interface ClearMessagesData {
    thread_id: string;
    deleted_count: number;
}

export interface AgentCurrentNode {
    node_code: string;
    title: string;
    status: string;
    category: string;
}

export interface GetChipsBody {
    context: PageContext;
    limit?: number;
    source?: string;
}

export interface GetChipsData {
    object_id: string;
    stage?: string;
    stage_name?: string;
    role?: string;
    role_source?: string;
    current_node?: AgentCurrentNode;
    chips: AgentChip[];
}


export interface SendMessageBody {
    text: string;
    context: PageContext;
    trigger?: AgentMessageTrigger;
    /** 输入框中由用户明确选中的人员引用；仅作实体消歧，仍由 Orchestrator 校验。 */
    mentions?: AgentUserMention[];
}

export interface AgentUserMention {
    type: 'user';
    /** 平台稳定用户 ID，不等于 user_key。 */
    id: string;
    /** 用户账号快照，仅供 Orchestrator 核验；正文展示 @label。 */
    user_key: string;
    /** 发送时的展示名快照，供历史回显。 */
    label: string;
}

export type AgentMessageTrigger =
    | { type: 'chip'; chip_key: string }
    | { type: 'retry_action'; action_id: string }
    | {
          type: 'action_decision';
          action_id: string;
          decision: 'confirm' | 'cancel';
      }
    | {
          type: 'interaction_reply';
          interaction_id: string;
          value: 'confirm' | 'cancel';
      }
    | {
          type: 'interaction_reply';
          interaction_id: string;
          choice_id: string;
      };

// ─── SSE shell + payload (02 §6 / §7) ───────────────────────

export interface SsePayloadBase {
    message_id: string | null;
    text: string | null;
    status: string;
    data: Record<string, unknown>;
    error: AgentError | null;
}

export interface SseFrameShell {
    event_id: string;
    thread_id: string;
    run_id: string;
    object_id: string;
    event: SseEventType | string;
    created_at: string;
    payload: SsePayloadBase;
}

/** 归一化后的内部事件（组件 / reducer 消费） */
export type AgentStreamEvent =
    | {
          type: 'progress';
          runId: string;
          eventId: string;
          objectId?: string;
          text: string | null;
          /** 02 data.step，如 intent_routing / mcp_query_requirement */
          step?: string;
          /** data 扩展：工具名（MCP 包装层可回填，兼容 step 推断） */
          toolName?: string;
          toolStatus?: 'running' | 'succeeded' | 'failed' | string;
          /** 可选细节摘要，勿塞全文 */
          detail?: string;
      }
    | {
          type: 'message_delta';
          runId: string;
          eventId: string;
          messageId: string;
          delta: string;
      }
    | {
          type: 'message_completed';
          runId: string;
          eventId: string;
          messageId: string;
          content: string;
          entityList?: AgentEntityListItem[];
      }
    | {
          type: 'confirm_required';
          runId: string;
          eventId: string;
          messageId: string | null;
          text: string | null;
          actionId: string;
          token: string;
          interactionId?: string;
          expiresAt: string;
          target?: { type: string; id?: string; title?: string };
      }
    | {
          type: 'clarification_required';
          runId: string;
          eventId: string;
          messageId: string | null;
          text: string | null;
          missingFields?: string[];
          interactionId?: string;
          candidates?: Array<{
              label: string;
              value: string;
              choiceId?: string;
          }>;
      }
    | {
          type: 'action_result';
          runId: string;
          eventId: string;
          messageId: string | null;
          text: string | null;
          status: 'succeeded' | 'failed' | 'cancelled' | string;
          actionId: string;
          error?: AgentError | null;
          result?: unknown;
      }
    | {
          type: 'chips';
          runId: string;
          eventId: string;
          chips: AgentChip[];
      }
    | {
          type: 'navigation_open';
          runId: string;
          eventId: string;
          routeKey: string;
          target?: { type: string; id: string; title?: string };
          params?: Record<string, string>;
      }
    | {
          type: 'thread_bound';
          runId: string;
          eventId: string;
          objectId: string;
          pageType: string;
          pageContextId: string;
          entity?: PageEntity;
          text?: string | null;
      }
    | {
          type: 'run_completed';
          runId: string;
          eventId: string;
          status: RunStatus | string;
          error?: AgentError | null;
      }
    | {
          type: 'unknown';
          runId: string;
          eventId: string;
          event: string;
          raw: SseFrameShell;
      };

export interface AgentChip {
    chip_key?: string;
    label: string;
    message?: string;
    intent?: string;
    skill?: string;
    action_type?: 'read' | 'write' | string;
    payload?: Record<string, unknown>;
    source?: 'page' | 'server' | 'clarification' | 'confirm';
    kind?: 'primary' | 'secondary' | 'danger' | 'question';
    requires_confirmation?: boolean;
    rank?: number;
    reason?: string;
}

export interface StreamMessageOptions {
    signal?: AbortSignal;
    onEvent: (event: AgentStreamEvent) => void;
    onOpen?: () => void;
    onError?: (error: AgentError | Error) => void;
    onDone?: () => void;
}
