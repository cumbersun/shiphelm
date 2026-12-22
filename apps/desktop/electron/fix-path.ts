import { execFile } from 'node:child_process';
import { homedir } from 'node:os';
import { delimiter, join } from 'node:path';

/**
 * macOS / Linux 的 GUI 应用（从 Finder / Dock / Spotlight 启动）不经过登录 shell，
 * `process.env.PATH` 只剩系统默认目录（/usr/bin:/bin:/usr/sbin:/sbin）。homebrew
 * (/opt/homebrew/bin)、nvm/fnm、~/.local/bin、pnpm/bun 全局目录都不在其中 →
 * 之后 spawn 出来的 gateway / 各 CLI（claude/codex/cursor）
 * 纯靠 PATH 解析裸命令名时一律 ENOENT，表现为「本地可用、打包后未安装」。
 *
 * 这里在 app 启动早期把「用户登录 shell 的真实 PATH」+「常见安装目录」合并回
 * process.env.PATH。所有子进程继承修正后的 PATH，是对 detector/CLAUDE_BIN 注入的
 * 通用兜底——不仅修探测，也修真正跑任务时的 PATH。Windows 不受影响（GUI 继承系统 PATH）。
 *
 * 幂等：重复调用只会去重合并，不会无限增长。
 */
export async function fixPathFromLoginShell(): Promise<void> {
	if (process.platform === 'win32') return;

	const home = homedir();
	// 静态兜底：登录 shell 解析失败（容器 / 精简环境 / shell 异常）时至少补回这些常见目录。
	const fallbackDirs = [
		'/opt/homebrew/bin',
		'/opt/homebrew/sbin',
		'/usr/local/bin',
		'/usr/bin',
		'/bin',
		'/usr/sbin',
		'/sbin',
		join(home, '.local', 'bin'),
		join(home, '.npm-global', 'bin'),
		join(home, '.bun', 'bin'),
		join(home, 'Library', 'pnpm'),
		join(home, '.cargo', 'bin'),
	];

	const [shellPath, shellEnv] = await Promise.all([
		readLoginShellPath(),
		readLoginShellEnv(CLAUDE_ENV_KEYS),
	]);

	const merged = new Set<string>();
	const add = (raw: string | undefined): void => {
		for (const dir of (raw ?? '').split(delimiter)) {
			const trimmed = dir.trim();
			if (trimmed) merged.add(trimmed);
		}
	};
	// 顺序：现有 PATH（系统默认在前）→ 登录 shell PATH（含 homebrew/nvm，优先级靠后但去重保留首次）→ 静态兜底。
	add(process.env.PATH);
	add(shellPath);
	for (const dir of fallbackDirs) merged.add(dir);

	process.env.PATH = Array.from(merged).join(delimiter);
	for (const key of CLAUDE_ENV_KEYS) {
		if (process.env[key]) continue;
		const value = shellEnv[key]?.trim();
		if (value) process.env[key] = value;
	}
}

/**
 * 用用户登录 shell 打印真实 PATH。`-l` 触发 profile（设置 homebrew/PATH），`-i` 触发
 * rc（nvm/fnm 常在交互 rc 里）。stdin 关掉避免交互阻塞，5s 超时兜底防止 rc 卡死。
 */
function readLoginShellPath(): Promise<string | undefined> {
	const shell = process.env.SHELL?.trim() || '/bin/zsh';
	return new Promise((resolve) => {
		execFile(shell, ['-ilc', 'command printf "%s" "$PATH"'], {
			encoding: 'utf8',
			timeout: 5000,
		}, (err: Error | null, stdout: string) => {
			if (err) return resolve(undefined);
			const value = stdout.trim();
			resolve(value || undefined);
		});
	});
}

const CLAUDE_ENV_KEYS = [
	'ANTHROPIC_AUTH_TOKEN',
	'ANTHROPIC_BASE_URL',
	'ANTHROPIC_MODEL',
	'CLAUDE_CODE_OAUTH_TOKEN',
	'CLAUDE_CONFIG_DIR',
];

function readLoginShellEnv(keys: string[]): Promise<Record<string, string>> {
	const shell = process.env.SHELL?.trim() || '/bin/zsh';
	const script = [
		'python3 - <<\'PY\'',
		'import json, os',
		`keys = ${JSON.stringify(keys)}`,
		'print(json.dumps({k: os.environ.get(k, "") for k in keys}))',
		'PY',
	].join('\n');
	return new Promise((resolve) => {
		execFile(shell, ['-ilc', script], {
			encoding: 'utf8',
			timeout: 5000,
		}, (err: Error | null, stdout: string) => {
			if (err) return resolve({});
			try {
				resolve(JSON.parse(stdout.trim()) as Record<string, string>);
			} catch {
				resolve({});
			}
		});
	});
}
