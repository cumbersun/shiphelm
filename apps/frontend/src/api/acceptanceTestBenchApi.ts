import { request } from '@/utils/request';
export type TestBenchView = 'candidates' | 'runs' | 'selections' | 'tasks';
export interface TestBenchRow {
    id: string; requirementId?: string; requirementNo?: string; title?: string; spaceId?: string;
    business?: string; grade?: number; pd?: string; state: string; reason?: string; participation?: string;
    pdCompletedAt?: string; eligibleFrom?: string; role?: string; mode?: string; reviewer?: string;
    missionId?: string; missionNo?: string; missionStatus?: string; result?: string; scheduledAt?: string;
    configFingerprint?: string;
    group?: { Percent: number; Population: number; DistinctPDs: number; Requested: number; Actual: number; PDShortfall: number; SharedPDShortfall: number };
}
export interface TestBenchPage { entries: TestBenchRow[]; hasMore: boolean; nextCursor?: string; }
export interface TestBenchSettings {
    nextScheduledDate?: string;
    initialWeekStart: string; schedule: string; ready: boolean; problem?: string; automaticEnabled: boolean; canDelete?: boolean;
}
export interface TestBenchAction { action: 'refresh' | 'establish' | 'sample' | 'generate' | 'resume' | 'clear'; runId?: string; scenario?: string; runDate?: string; }
export interface TestBenchOutcome { runId?: string; state: string; created: number; failed: number; cleared?: number; }
const base = '/api/product-acceptance-review/testbench';
export async function getTestBenchSettings(signal?: AbortSignal): Promise<TestBenchSettings> {
    const {data} = await request.get<TestBenchSettings>(base, {params: {kind: 'settings'}, signal, skipErrorToast: true}); return data;
}
export async function getTestBenchPage(params: {kind: TestBenchView; runId?: string; cursor?: string; state?: string}, signal?: AbortSignal): Promise<TestBenchPage> {
    const {data} = await request.get<TestBenchPage>(base, {params, signal, skipErrorToast: true}); return data;
}
export async function actTestBench(input: TestBenchAction): Promise<TestBenchOutcome> {
    // A timeout is recoverable by the original batch identity; never retry by
    // creating a different scenario or selecting a new random sample.
    const {data} = await request.post<TestBenchOutcome>(`${base}/actions`, input, {skipErrorToast: true, timeout: 120000}); return data;
}
