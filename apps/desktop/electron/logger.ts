import log from 'electron-log/main';
import pino from 'pino';
import pretty from 'pino-pretty';
import { appendFile, mkdir, readdir, rm, stat } from 'node:fs/promises';
import { appendFileSync, existsSync, statSync } from 'node:fs';
import { homedir } from 'node:os';
import { join } from 'node:path';
import { createInterface } from 'node:readline';
import type { Readable } from 'node:stream';

type LogLevel = 'debug' | 'info' | 'warn' | 'error';

interface LogEntry {
	ts: string;
	level: LogLevel;
	scope: string;
	msg: string;
	args?: unknown[];
}

interface Logger {
	debug: (...args: unknown[]) => void;
	log: (...args: unknown[]) => void;
	info: (...args: unknown[]) => void;
	warn: (...args: unknown[]) => void;
	error: (...args: unknown[]) => void;
	streamLog: (stream: Readable | null | undefined) => void;
	streamError: (stream: Readable | null | undefined) => void;
}

const LOG_DIR = join(homedir(), '.gate-codriver', 'logs');
const MAX_FILE_BYTES = 10 * 1024 * 1024;
const CLEANUP_AFTER_MS = 7 * 24 * 60 * 60 * 1000;
const FLUSH_INTERVAL_MS = 1000;
const FLUSH_BYTES_THRESHOLD = 64 * 1024;
const IS_DEV = process.env.NODE_ENV === 'development' || Boolean(process.env.AICP_DEV_URL);

let currentLevel: LogLevel = IS_DEV ? 'debug' : 'info';
let pending = '';
let flushTimer: NodeJS.Timeout | null = null;
let flushPromise: Promise<void> | null = null;
let lastCleanupDay = '';
let currentDay = '';
let currentSegment = 1;

const prettyStream = pretty({
	colorize: true,
	ignore: 'pid,hostname',
	messageFormat: '{scope} › {msg}',
	singleLine: true,
	translateTime: 'SYS:yyyy-mm-dd HH:MM:ss.l',
});

const devLogger = pino(
	{
		level: currentLevel,
		base: undefined,
		timestamp: pino.stdTimeFunctions.isoTime,
		formatters: {
			level: (label) => ({ level: label }),
		},
	},
	prettyStream,
);

log.transports.file.level = false;
log.transports.console.level = IS_DEV ? false : currentLevel;
log.transports.console.format = '[{y}-{m}-{d} {h}:{i}:{s}.{ms}] [{level}] {text}';

void ensureLogDir();

export function createLogger(scope: string): Logger {
	return {
		debug: (...args) => write(scope, 'debug', args),
		log: (...args) => write(scope, 'info', args),
		info: (...args) => write(scope, 'info', args),
		warn: (...args) => write(scope, 'warn', args),
		error: (...args) => write(scope, 'error', args),
		streamLog: (stream) => streamByLine(scope, 'info', stream),
		streamError: (stream) => streamByLine(scope, 'error', stream),
	};
}

export function setLogLevel(level: LogLevel): void {
	currentLevel = level;
	log.transports.console.level = IS_DEV ? false : level;
	devLogger.level = level;
}

export function getLogFilePath(): string {
	const day = today();
	if (currentDay !== day) {
		currentDay = day;
		currentSegment = 1;
	}
	return join(LOG_DIR, `desktop-${currentDay}.${currentSegment}.log`);
}

export function flushLogs(): void {
	if (!pending) return;
	const chunk = pending;
	pending = '';
	if (flushTimer) {
		clearTimeout(flushTimer);
		flushTimer = null;
	}
	try {
		void ensureLogDir();
		const path = rotatePathForChunk(chunk.length);
		appendFileSync(path, chunk, 'utf-8');
	} catch (err) {
		console.error('[desktop-logger] flushLogs failed', err);
	}
}

function write(scope: string, level: LogLevel, args: unknown[]): void {
	const entry = toEntry(scope, level, args);
	emitConsole(scope, level, entry.msg, entry.args ?? []);
	queueFileWrite(entry);
}

function emitConsole(scope: string, level: LogLevel, msg: string, args: unknown[]): void {
	if (IS_DEV) {
		devLogger[level]({ scope, args: args.length ? args : undefined }, msg);
		return;
	}
	const scoped = log.scope(scope);
	const text = args.length ? `${msg} ${formatArgs(args)}` : msg;
	if (level === 'error') scoped.error(text);
	else if (level === 'warn') scoped.warn(text);
	else scoped.info(text);
}

function queueFileWrite(entry: LogEntry): void {
	pending += `${JSON.stringify(entry)}\n`;
	void maybeCleanup();
	if (Buffer.byteLength(pending, 'utf-8') >= FLUSH_BYTES_THRESHOLD) {
		void flushBufferedLogs();
		return;
	}
	if (!flushTimer) {
		flushTimer = setTimeout(() => {
			flushTimer = null;
			void flushBufferedLogs();
		}, FLUSH_INTERVAL_MS);
	}
}

async function flushBufferedLogs(): Promise<void> {
	if (flushPromise || !pending) return flushPromise ?? Promise.resolve();
	const chunk = pending;
	pending = '';
	if (flushTimer) {
		clearTimeout(flushTimer);
		flushTimer = null;
	}

	flushPromise = (async () => {
		try {
			await ensureLogDir();
			const path = rotatePathForChunk(Buffer.byteLength(chunk, 'utf-8'));
			await appendFile(path, chunk, 'utf-8');
		} catch (err) {
			console.error('[desktop-logger] async flush failed', err);
		} finally {
			flushPromise = null;
			if (pending) void flushBufferedLogs();
		}
	})();

	return flushPromise;
}

function rotatePathForChunk(chunkBytes: number): string {
	const day = today();
	if (currentDay !== day) {
		currentDay = day;
		currentSegment = 1;
	}

	let path = join(LOG_DIR, `desktop-${currentDay}.${currentSegment}.log`);
	while (existsSync(path)) {
		try {
			const size = statSync(path).size;
			if (size + chunkBytes <= MAX_FILE_BYTES) return path;
			currentSegment++;
			path = join(LOG_DIR, `desktop-${currentDay}.${currentSegment}.log`);
		} catch {
			return path;
		}
	}
	return path;
}

async function ensureLogDir(): Promise<void> {
	await mkdir(LOG_DIR, { recursive: true });
}

async function maybeCleanup(): Promise<void> {
	const day = today();
	if (lastCleanupDay === day) return;
	lastCleanupDay = day;

	try {
		await ensureLogDir();
		const names = await readdir(LOG_DIR);
		const now = Date.now();
		await Promise.all(
			names
				.filter((name) => /^desktop-\d{4}-\d{2}-\d{2}\.\d+\.log$/.test(name))
				.map(async (name) => {
					const path = join(LOG_DIR, name);
					const meta = await stat(path);
					if (now - meta.mtimeMs > CLEANUP_AFTER_MS) {
						await rm(path, { force: true });
					}
				}),
		);
	} catch {
		/* best effort */
	}
}

function toEntry(scope: string, level: LogLevel, args: unknown[]): LogEntry {
	const [first, ...rest] = args;
	if (typeof first === 'string') {
		return {
			ts: new Date().toISOString(),
			level,
			scope,
			msg: first,
			args: rest.length ? rest : undefined,
		};
	}
	return {
		ts: new Date().toISOString(),
		level,
		scope,
		msg: first === undefined ? '' : formatValue(first),
		args: rest.length ? rest : undefined,
	};
}

function streamByLine(scope: string, level: LogLevel, stream: Readable | null | undefined): void {
	if (!stream) return;
	const rl = createInterface({ input: stream });
	rl.on('line', (line) => {
		const text = line.trim();
		if (text) write(scope, level, [text]);
	});
}

function formatArgs(args: unknown[]): string {
	return args.map((arg) => formatValue(arg)).join(' ');
}

function formatValue(value: unknown): string {
	if (value instanceof Error) {
		return value.stack || value.message;
	}
	if (typeof value === 'string') return value;
	try {
		return JSON.stringify(value);
	} catch {
		return String(value);
	}
}

function today(): string {
	return new Date().toISOString().slice(0, 10);
}

process.on('exit', () => {
	flushLogs();
});

process.on('uncaughtException', () => {
	flushLogs();
});
