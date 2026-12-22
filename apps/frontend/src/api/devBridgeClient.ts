// 开发(dev) 本机 bridge 客户端：git/worktree/file/diff 全部直连本机 bridge（Mode A，仅桌面端）。
// 与云端 DevSession 元数据互补——这里做实时 git 操作，结果由调用方回灌云端 upsert。
import { bridgeJson } from './bridgeClient';

export interface GitFileChange {
    path: string;
    status: string;
}
export interface GitStatusSummary {
    branch: string;
    staged: GitFileChange[];
    unstaged: GitFileChange[];
    untracked: string[];
    stat: { files: number; insertions: number; deletions: number };
}
export interface GitDiffFile {
    unified: string;
    original: string;
    modified: string;
    language: string;
}
export interface GitTreeEntry {
    name: string;
    path: string;
    type: 'file' | 'dir';
    status?: string;
}
export interface GitFileContent {
    content: string;
    language: string;
    truncated: boolean;
}

const qs = (o: Record<string, string | undefined>) =>
    Object.entries(o)
        .filter(([, v]) => v !== undefined && v !== '')
        .map(([k, v]) => `${k}=${encodeURIComponent(v as string)}`)
        .join('&');

const jsonBody = (body: unknown): RequestInit => ({ method: 'POST', body: JSON.stringify(body) });

export const devBridge = {
    ensureWorktree: (body: { repoPath: string; roomId: string; topicId: string; unitId: string; mode: 'worktree' | 'inline' }) =>
        bridgeJson<{ worktreePath: string; branch: string; baseBranch: string }>('/v1/dev/worktree/ensure', jsonBody(body)),
    removeWorktree: (body: { repoPath: string; worktreePath: string }) => bridgeJson<{ ok: true }>('/v1/dev/worktree/remove', jsonBody(body)),

    status: (worktree: string) => bridgeJson<GitStatusSummary>(`/v1/dev/status?${qs({ worktree })}`),
    diff: (worktree: string, file: string, staged?: boolean) =>
        bridgeJson<GitDiffFile>(`/v1/dev/diff?${qs({ worktree, file, staged: staged ? 'true' : undefined })}`),
    hunks: (worktree: string, file: string, mode?: 'unstaged' | 'staged' | 'head') =>
        bridgeJson<{ unified: string }>(`/v1/dev/hunks?${qs({ worktree, file, mode })}`),
    commitPreview: (worktree: string) => bridgeJson<{ diff: string; stat: string }>(`/v1/dev/commit-preview?${qs({ worktree })}`),

    stage: (worktree: string, files?: string[]) => bridgeJson<{ ok: true }>('/v1/dev/stage', jsonBody({ worktree, files })),
    unstage: (worktree: string, files?: string[]) => bridgeJson<{ ok: true }>('/v1/dev/unstage', jsonBody({ worktree, files })),
    stageHunk: (worktree: string, patch: string) => bridgeJson<{ ok: true }>('/v1/dev/stage-hunk', jsonBody({ worktree, patch })),
    commit: (worktree: string, message: string, files?: string[]) =>
        bridgeJson<{ sha: string; stat?: { files: number; insertions: number; deletions: number } }>('/v1/dev/commit', jsonBody({ worktree, message, files })),

    push: (worktree: string, setUpstream?: boolean) =>
        bridgeJson<{ remoteBranch: string; ahead: number; behind: number }>('/v1/dev/push', jsonBody({ worktree, setUpstream })),
    pullRequest: (worktree: string, base: string, title: string, body?: string) =>
        bridgeJson<{ number: number; url: string; state: string; title: string }>('/v1/dev/pull-request', jsonBody({ worktree, base, title, body })),
    merge: (repoPath: string, source: string, target: string, strategy?: string, message?: string, push?: boolean) =>
        bridgeJson<{ target: string; strategy: string; commit: string; pushed?: boolean }>('/v1/dev/merge', jsonBody({ repoPath, source, target, strategy, message, push })),

    branches: (worktree: string) => bridgeJson<{ current: string; all: string[]; dirty: boolean }>(`/v1/dev/branches?${qs({ worktree })}`),
    checkout: (worktree: string, branch: string, create?: boolean) => bridgeJson<{ ok: true; branch: string }>('/v1/dev/checkout', jsonBody({ worktree, branch, create })),

    tree: (worktree: string, path?: string) => bridgeJson<{ entries: GitTreeEntry[] }>(`/v1/dev/tree?${qs({ worktree, path })}`),
    readFile: (worktree: string, path: string) => bridgeJson<GitFileContent>(`/v1/dev/file?${qs({ worktree, path })}`),
    writeFile: (worktree: string, path: string, content: string) => bridgeJson<{ ok: true }>('/v1/dev/file', { method: 'PUT', body: JSON.stringify({ worktree, path, content }) }),
    reveal: (target: string) => bridgeJson<{ ok: true }>('/v1/dev/reveal', jsonBody({ target })),

    // 本地 IDE / 工具唤起（探测 + 打开工作目录）
    ideList: (force?: boolean) => bridgeJson<{ tools: { id: string; name: string }[] }>(`/v1/dev/ide/list?${qs({ force: force ? 'true' : undefined })}`),
    ideOpen: (toolId: string, dir: string) => bridgeJson<{ ok: true }>('/v1/dev/ide/open', jsonBody({ toolId, dir })),

    // AI 提交信息（复用既有 topic commit-message 接口）
    commitMessage: (diff: string, stat: string) => bridgeJson<{ message: string }>('/v1/topic/commit-message', jsonBody({ diff, stat })),

    // 终端 pty
    spawnTerminal: (body: { owner: string; cwd: string; shell: string; cols?: number; rows?: number }) =>
        bridgeJson<{ sessionId: string; pid: number; cols: number; rows: number }>('/v1/terminal/spawn', jsonBody(body)),
    destroyTerminal: (sessionId: string) => bridgeJson<{ ok: true }>(`/v1/terminal/sessions/${sessionId}`, { method: 'DELETE' }),
    resizeTerminal: (sessionId: string, cols: number, rows: number) =>
        bridgeJson<{ ok: true }>(`/v1/terminal/sessions/${sessionId}/resize`, jsonBody({ cols, rows })),
};
