import { useEffect, useState } from 'react';
import { Alert, Button } from '@gate/gate-ui';
import { ArtifactPreviewModal } from '@/components/ArtifactPreviewModal';
import { fetchFeedbackAttachmentPreview } from '@/api/feedbackApi';

export function FeedbackAttachmentPreview({ id, fileName, submissionId, onClose }: { id: string; fileName: string; submissionId?: string; onClose: () => void }) {
    const [content, setContent] = useState({ body: '', mimeType: '' });
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState('');
    const [attempt, setAttempt] = useState(0);
    useEffect(() => {
        const controller = new AbortController();
        setLoading(true); setError(''); setContent({ body: '', mimeType: '' });
        void fetchFeedbackAttachmentPreview(id, submissionId, controller.signal).then((result) => {
            if (!controller.signal.aborted) setContent(result);
        }).catch((failure) => {
            if (!controller.signal.aborted) setError(failure instanceof Error ? failure.message : '附件预览失败');
        }).finally(() => { if (!controller.signal.aborted) setLoading(false); });
        return () => controller.abort();
    }, [id, submissionId, attempt]);
    return <>
        <ArtifactPreviewModal open fileName={fileName} body={content.body} mimeType={content.mimeType} loading={loading} onClose={onClose} zIndex={1100} />
        {error ? <Alert type="error" title="附件预览失败" className="fixed bottom-8 left-1/2 z-[1101] -translate-x-1/2">{error}<Button type="text" onClick={() => setAttempt((value) => value + 1)}>重试</Button></Alert> : null}
    </>;
}
