import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { FeedbackAttachmentPreview } from './FeedbackAttachmentPreview';

const preview = vi.hoisted(() => vi.fn());
vi.mock('@/api/feedbackApi', () => ({ fetchFeedbackAttachmentPreview: preview }));
vi.mock('@/components/ArtifactPreviewModal', () => ({ ArtifactPreviewModal: ({ body, loading }: { body: string; loading: boolean }) => <div>{loading ? '加载附件' : body}</div> }));
beforeEach(() => preview.mockReset());
describe('authorized feedback attachment preview', () => {
    it('retries the same formal attachment and clears the previous error', async () => {
        preview.mockRejectedValueOnce(new Error('临时读取失败')).mockResolvedValueOnce({ body: '历史附件内容', mimeType: 'text/plain' });
        render(<FeedbackAttachmentPreview id="attachment-1" submissionId="formal-1" fileName="历史.txt" onClose={() => undefined} />);
        expect((await screen.findByRole('alert')).textContent).toContain('临时读取失败');
        fireEvent.click(screen.getByRole('button', { name: '重试' }));
        await screen.findByText('历史附件内容');
        expect(preview.mock.calls.map(([id, submission]) => [id, submission])).toEqual([['attachment-1', 'formal-1'], ['attachment-1', 'formal-1']]);
        expect(screen.queryByRole('alert')).toBeNull();
    });
    it('aborts the old request and ignores its result when the selected attachment changes', async () => {
        let resolveOld!: (value: unknown) => void;
        preview.mockReturnValueOnce(new Promise((resolve) => { resolveOld = resolve; })).mockResolvedValueOnce({ body: '新附件内容', mimeType: 'text/plain' });
        const view = render(<FeedbackAttachmentPreview id="old" fileName="旧.txt" onClose={() => undefined} />);
        const oldSignal = preview.mock.calls[0][2] as AbortSignal;
        view.rerender(<FeedbackAttachmentPreview id="new" fileName="新.txt" onClose={() => undefined} />);
        await screen.findByText('新附件内容');
        expect(oldSignal.aborted).toBe(true);
        resolveOld({ body: '旧附件迟到内容', mimeType: 'text/plain' });
        await waitFor(() => expect(screen.getByText('新附件内容')).toBeTruthy());
        expect(screen.queryByText('旧附件迟到内容')).toBeNull();
        const newSignal = preview.mock.calls[1][2] as AbortSignal;
        view.unmount();
        expect(newSignal.aborted).toBe(true);
    });
});
