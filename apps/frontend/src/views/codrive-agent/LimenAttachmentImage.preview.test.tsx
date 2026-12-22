import { fireEvent, render, screen } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import { usePreviewModalStore } from '@/components/GlobalPreviewModal/store';
import { LimenAttachmentImage } from './LimenAttachmentImage';

const fetchContent = vi.hoisted(() => vi.fn());
vi.mock('@/api/limen/files', () => ({ fetchLimenThreadFileContent: fetchContent }));

beforeEach(() => {
    fetchContent.mockReset();
    usePreviewModalStore.setState({ open: false, item: null });
});

it('opens the shared image preview above the Abee shell', async () => {
    fetchContent.mockResolvedValue({ encoding: 'base64', truncated: false, content: 'aGVsbG8=' });
    render(<LimenAttachmentImage threadId="thread-preview" path="/tmp/shot.png" fileId="file-1" filename="shot.png" />);
    fireEvent.click(await screen.findByRole('button', { name: '预览 shot.png' }));
    expect(usePreviewModalStore.getState().item).toMatchObject({
        url: 'data:image/png;base64,aGVsbG8=',
        fileName: 'shot.png',
        kind: 'image',
        zIndex: 3000,
    });
    expect(usePreviewModalStore.getState().open).toBe(true);
});
