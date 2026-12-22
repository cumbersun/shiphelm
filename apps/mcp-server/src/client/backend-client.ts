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
import { BackendUnavailableError, BackendApiError } from '../errors.js';

function isBackendEnvelope<T>(payload: unknown): payload is BackendEnvelope<T> {
    return (
        typeof payload === 'object' &&
        payload !== null &&
        'code' in payload &&
        'message' in payload &&
        'data' in payload
    );
}

export class BackendClient {
    private readonly baseUrl: string;
    private readonly timeoutMs: number;

    constructor(config: Config) {
        this.baseUrl = config.backendUrl.replace(/\/+$/, '');
        this.timeoutMs = config.backendTimeoutMs;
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
        try {
            const response = await fetch(url, {
                method,
                headers: { 'Content-Type': 'application/json' },
                body: body !== undefined ? JSON.stringify(body) : undefined,
                signal: AbortSignal.timeout(this.timeoutMs),
            });

            if (!response.ok) {
                const text = await response.text().catch(() => '');
                throw new BackendApiError(response.status, text);
            }

            const payload = await response.json();
            if (isBackendEnvelope<T>(payload)) {
                return payload.data;
            }
            return payload as T;
        } catch (error) {
            if (error instanceof BackendApiError) throw error;
            throw new BackendUnavailableError(error);
        }
    }
}
