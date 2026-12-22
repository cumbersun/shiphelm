export interface MainWindowHealthSnapshot {
	destroyed: boolean;
	crashed: boolean;
	loadingMainFrame: boolean;
	url: string;
}

/**
 * Electron exposes the BrowserWindow background when the main frame has no
 * document. Once loading has settled, an empty URL/about:blank is never a
 * valid Codriver main-window destination and must be recovered.
 */
export function isBlankMainWindowUrl(rawUrl: string): boolean {
	const url = rawUrl.trim().toLowerCase();
	return url === '' || url === 'about:blank';
}

export function shouldRecreateMainWindow(snapshot: MainWindowHealthSnapshot): boolean {
	if (snapshot.destroyed || snapshot.crashed) return true;
	if (snapshot.loadingMainFrame) return false;
	return isBlankMainWindowUrl(snapshot.url);
}

/** Prevent a persistent remote/load failure from creating windows forever. */
export class MainWindowRecoveryBudget {
	private attempts: number[] = [];
	private readonly maxAttempts: number;
	private readonly windowMs: number;

	constructor(maxAttempts = 3, windowMs = 60_000) {
		this.maxAttempts = maxAttempts;
		this.windowMs = windowMs;
	}

	tryAcquire(now = Date.now()): boolean {
		this.attempts = this.attempts.filter((at) => now - at < this.windowMs);
		if (this.attempts.length >= this.maxAttempts) return false;
		this.attempts.push(now);
		return true;
	}

	reset(): void {
		this.attempts = [];
	}

	count(now = Date.now()): number {
		this.attempts = this.attempts.filter((at) => now - at < this.windowMs);
		return this.attempts.length;
	}
}
