export type ActiveAgentStream = {
    controller: AbortController;
    generation: number;
};

let generation = 0;
let activeStream: ActiveAgentStream | null = null;
let flushRunning = false;
let flushScheduled = false;

/**
 * Acquire the single transport slot shared by floating and docked views.
 * Returns null while another request still owns the slot.
 */
export function beginAgentStream(): ActiveAgentStream | null {
    if (activeStream) return null;
    generation += 1;
    activeStream = {
        controller: new AbortController(),
        generation,
    };
    return activeStream;
}

/** Invalidate every callback captured by the active run, then abort it. */
export function abortActiveAgentStream(): number {
    generation += 1;
    const current = activeStream;
    activeStream = null;
    current?.controller.abort();
    return generation;
}

/** Release the transport slot only when the finishing run still owns it. */
export function completeAgentStream(streamGeneration: number): boolean {
    if (
        !activeStream ||
        activeStream.generation !== streamGeneration ||
        generation !== streamGeneration
    ) {
        return false;
    }
    activeStream = null;
    return true;
}

export function isAgentStreamGenerationCurrent(
    streamGeneration: number,
): boolean {
    return generation === streamGeneration;
}

export function getAgentStreamGeneration(): number {
    return generation;
}

export function isAgentStreamActive(): boolean {
    return activeStream !== null;
}

export function tryAcquireAgentQueueFlush(): boolean {
    if (flushRunning) return false;
    flushRunning = true;
    return true;
}

export function releaseAgentQueueFlush(): void {
    flushRunning = false;
}

export function scheduleAgentQueueFlush(callback: () => void): void {
    if (flushScheduled) return;
    flushScheduled = true;
    const scheduledGeneration = generation;
    queueMicrotask(() => {
        flushScheduled = false;
        if (scheduledGeneration !== generation) return;
        callback();
    });
}

/** Idempotent lifecycle reset used for logout/account changes and tests. */
export function resetAgentStreamRuntime(): void {
    abortActiveAgentStream();
    flushRunning = false;
    flushScheduled = false;
}
