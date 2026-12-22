import { Injectable } from '@nestjs/common';
import { AppConfigService } from '../config/config.service';

interface RateWindow {
  startedAt: number;
  count: number;
}

@Injectable()
export class McpRateLimitService {
  private readonly windows = new Map<string, RateWindow>();
  private readonly networkWindows = new Map<string, RateWindow>();
  private lastSweepAt = 0;

  constructor(private readonly config: AppConfigService) {}

  consume(key: string, cost = 1, now = Date.now(), networkKey = 'unknown'): { allowed: boolean; retryAfterSeconds: number } {
    this.sweepExpired(now);
    const windowMs = this.config.mcpRateLimitWindowMs;
    if (!this.hasCapacity(this.windows, key, now, windowMs)
      || !this.hasCapacity(this.networkWindows, networkKey, now, windowMs)) {
      return { allowed: false, retryAfterSeconds: Math.max(1, Math.ceil(windowMs / 1000)) };
    }

    const maxRequests = this.config.mcpRateLimitMaxRequests;
    const existingNetwork = this.networkWindows.get(networkKey);
    const networkExpired = !existingNetwork || now - existingNetwork.startedAt >= windowMs;
    const networkWindow = networkExpired ? { startedAt: now, count: 0 } : existingNetwork;

    const current = this.windows.get(key);
    const currentExpired = !current || now - current.startedAt >= windowMs;
    const currentCount = currentExpired ? 0 : current.count;
    if (currentCount + cost > maxRequests) {
      return {
        allowed: false,
        retryAfterSeconds: retryAfter(current!, windowMs, now),
      };
    }
    if (networkWindow.count + cost > this.config.mcpRateLimitGlobalMaxRequests) {
      return {
        allowed: false,
        retryAfterSeconds: retryAfter(networkWindow, windowMs, now),
      };
    }

    networkWindow.count += cost;
    this.networkWindows.set(networkKey, networkWindow);
    if (currentExpired) this.windows.set(key, { startedAt: now, count: cost });
    else current.count += cost;
    return { allowed: true, retryAfterSeconds: 0 };
  }

  private hasCapacity(
    windows: Map<string, RateWindow>,
    key: string,
    now: number,
    windowMs: number,
  ): boolean {
    if (windows.has(key) || windows.size < this.config.mcpRateLimitMaxKeys) return true;
    for (const [existingKey, window] of windows) {
      if (now - window.startedAt >= windowMs) windows.delete(existingKey);
    }
    return windows.size < this.config.mcpRateLimitMaxKeys;
  }

  private sweepExpired(now: number): void {
    const windowMs = this.config.mcpRateLimitWindowMs;
    if (now - this.lastSweepAt < windowMs) return;
    this.lastSweepAt = now;
    for (const [key, window] of this.windows) {
      if (now - window.startedAt >= windowMs) this.windows.delete(key);
    }
    for (const [key, window] of this.networkWindows) {
      if (now - window.startedAt >= windowMs) this.networkWindows.delete(key);
    }
  }
}

function retryAfter(window: RateWindow, windowMs: number, now: number): number {
  return Math.max(1, Math.ceil((window.startedAt + windowMs - now) / 1000));
}
