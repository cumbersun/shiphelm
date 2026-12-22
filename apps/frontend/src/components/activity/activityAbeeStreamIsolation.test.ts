import { readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';

const dir = path.dirname(fileURLToPath(import.meta.url));

function panelAvoidsLiveStreamSubscription(source: string): boolean {
    return source.includes('useOptionalSharedLimenThreadStreamApi')
        && source.includes('ActivityAbeeLimenFinalizeHost')
        && !/useOptionalSharedLimenThreadStream\(\)/.test(source)
        && !/limenStream\?\.streamRevision/.test(source);
}

function finalizeHostUsesLiveOnly(source: string): boolean {
    return source.includes('useOptionalSharedLimenThreadStreamLive')
        && !/useOptionalSharedLimenThreadStream\(\)/.test(source)
        && !source.includes('useOptionalSharedLimenThreadStreamApi');
}

describe('Activity Abee stream subscription isolation', () => {
    it('Panel only subscribes to limen API context and hosts finalize separately', () => {
        const panelSource = readFileSync(path.join(dir, 'ActivityTimelinePanel.tsx'), 'utf8');
        expect(panelAvoidsLiveStreamSubscription(panelSource)).toBe(true);
        expect(panelSource).not.toMatch(/limenMessages=/);
        expect(panelSource).not.toMatch(/limenIsLoading=/);
    });

    it('FinalizeHost only subscribes to limen live context', () => {
        const hostSource = readFileSync(path.join(dir, 'ActivityAbeeLimenFinalizeHost.tsx'), 'utf8');
        expect(finalizeHostUsesLiveOnly(hostSource)).toBe(true);
    });

    it('streaming reply card reads live stream itself, not parent props', () => {
        const replySource = readFileSync(path.join(dir, 'ActivityAbeeLimenReply.tsx'), 'utf8');
        const threadSource = readFileSync(path.join(dir, 'ActivityCommentThread.tsx'), 'utf8');
        expect(replySource).toMatch(/useOptionalSharedLimenThreadStreamLive/);
        expect(threadSource).not.toMatch(/limenMessages/);
        expect(threadSource).not.toMatch(/limenIsLoading/);
    });
});
