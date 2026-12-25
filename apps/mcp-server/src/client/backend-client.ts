import type { Config } from '../config.js';
import type {
    BackendEnvelope,
    TaskDetail,
    UpdateTaskStatusRequest,
    UpdateTaskStatusResponse,
    SubmitTaskResultRequest,
    SubmitTaskResultResponse,
    SkillContentResponse,
} from './types.js';
import {
    ConfigError,
    BackendUnavailableError,
    BackendAuthError,
    BackendForbiddenError,
    BackendApiError,
} from '../errors.js';

function isBackendEnvelope<T>(payload: unknown): payload is BackendEnvelope<T> {
    return (
        typeof payload === 'object' &&
        payload !== null &&
        'code' in payload &&
        'message' in payload &&
        'data' in payload
    );
}

function extractErrorDetail(rawText: string): string {
    const trimmed = rawText.trim();
    if (!trimmed) {
        return '';
    }
    try {
        const parsed: unknown = JSON.parse(trimmed);
        if (
            typeof parsed === 'object' &&
            parsed !== null &&
            'message' in parsed &&
            typeof (parsed as { message: unknown }).message === 'string'
        ) {
            return (parsed as { message: string }).message;
        }
    } catch {
        // Non-JSON error body; fall through to raw text
    }
    return trimmed;
}

export class BackendClient {
    private readonly baseUrl: string;
    private readonly timeoutMs: number;
    // Stored as ECMAScript private field so the token is never exposed via Object.keys, JSON.stringify, or util.inspect.
    readonly #mcpToken: string;

    constructor(config: Config) {
        const token = config.mcpToken?.trim();
        if (!token) {
            throw new ConfigError(
                'Missing required MCP credential: mcpToken must be configured before constructing BackendClient.',
            );
        }
        this.baseUrl = config.backendUrl.replace(/\/+$/, '');
        this.timeoutMs = config.backendTimeoutMs;
        this.#mcpToken = token;
    }

    async getTask(taskId: string): Promise<TaskDetail> {
        return this.request<TaskDetail>('GET', `/internal/v1/tasks/${taskId}`);
    }

    async updateTaskStatus(req: UpdateTaskStatusRequest): Promise<UpdateTaskStatusResponse> {
        return this.request<UpdateTaskStatusResponse>(
            'POST',
            `/internal/v1/tasks/${req.taskId}/status`,
            { status: req.status, note: req.note },
        );
    }

    async submitTaskResult(req: SubmitTaskResultRequest): Promise<SubmitTaskResultResponse> {
        return this.request<SubmitTaskResultResponse>(
            'POST',
            `/internal/v1/tasks/${req.taskId}/result`,
            { result_text: req.resultText, summary: req.summary, metadata: req.metadata },
        );
    }

    async getSkillContent(skillId: string): Promise<SkillContentResponse> {
        return this.request<SkillContentResponse>('GET', `/internal/v1/skills/${skillId}/content`);
    }

    private async request<T>(method: string, path: string, body?: unknown): Promise<T> {
        const url = `${this.baseUrl}${path}`;
        const secrets = [this.#mcpToken];
        try {
            const response = await fetch(url, {
                method,
                headers: {
                    'Content-Type': 'application/json',
                    Authorization: `Bearer ${this.#mcpToken}`,
                },
                body: body !== undefined ? JSON.stringify(body) : undefined,
                signal: AbortSignal.timeout(this.timeoutMs),
            });

            if (!response.ok) {
                const text = await response.text().catch(() => '');
                const detail = extractErrorDetail(text);
                if (response.status === 401) {
                    throw new BackendAuthError(detail, secrets);
                }
                if (response.status === 403) {
                    throw new BackendForbiddenError(detail, secrets);
                }
                throw new BackendApiError(response.status, detail || text, secrets);
            }

            const payload = await response.json();
            if (isBackendEnvelope<T>(payload)) {
                return payload.data;
            }
            return payload as T;
        } catch (error) {
            if (
                error instanceof BackendAuthError ||
                error instanceof BackendForbiddenError ||
                error instanceof BackendApiError
            ) {
                throw error;
            }
            throw new BackendUnavailableError(error, secrets, this.timeoutMs);
        }
    }
}
