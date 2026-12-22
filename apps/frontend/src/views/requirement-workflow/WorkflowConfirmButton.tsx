import { useRef, useState, type ReactNode } from 'react';
import { Button } from '@gate/gate-ui';
import { IconArrowRight } from '@/ui/icons';
import { InlineLoading } from '@/ui/InlineLoading';
import { Dialog } from '@/ui/Dialog';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { get } from '../local-conversation/api';

type Pending = { running: number; queued: number };
/** Confirmation never cancels existing work. The waiting choice does not submit. */
export function WorkflowConfirmButton({ disabled, onClick, children, stepId }: { disabled?: boolean; onClick: () => Promise<void>; children: ReactNode; stepId?: string }) {
    const [loading, setLoading] = useState(false);
    const [unfinished, setUnfinished] = useState<Pending>();
    const [error, setError] = useState('');
    const pending = useRef(false);
    const confirm = async (accepted = false) => {
        if (pending.current || disabled) return;
        pending.current = true; setLoading(true); setError('');
        try {
            if (stepId && !accepted) {
                const response = await get<{ pending: Pending }>(`/conversations?workflow_step_id=${stepId}&page_size=1`);
                if (response.pending.running + response.pending.queued > 0) { setUnfinished(response.pending); return; }
            }
            setUnfinished(undefined);
            await onClick();
        } catch (e) { setError(e instanceof Error ? e.message : '确认失败，请重试'); }
        finally { pending.current = false; setLoading(false); }
    };
    return <>
        {error && <span className="wf-footer-message" role="alert">{error}</span>}
        <button type="button" className="wf-primary wf-confirm-button" disabled={disabled || loading} aria-busy={loading} aria-label={typeof children === 'string' ? children : undefined} onClick={() => void confirm()}>
            <span className="wf-confirm-label" style={{ visibility: loading ? 'hidden' : undefined }}>{children}<IconArrowRight size={14} stroke={1.5} aria-hidden /></span>
            {loading && <span className="wf-confirm-loading"><InlineLoading size={16} label="正在确认" /></span>}
        </button>
        <Dialog open={!!unfinished} onOpenChange={open => { if (!open && !loading) setUnfinished(undefined); }}><Dialog.Content type="sm" title="仍有任务未结束" zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal}><Dialog.Body><p>当前节点还有 {unfinished?.running ?? 0} 个任务正在运行、{unfinished?.queued ?? 0} 个任务等待执行。继续后，这些任务会照常执行，产物保留在当前节点，不自动影响下一节点。</p></Dialog.Body><Dialog.Footer><div className="flex justify-end gap-2"><Button type="secondary" disabled={loading} onClick={() => setUnfinished(undefined)}>留在当前节点</Button><Button type="primary" disabled={disabled || loading} onClick={() => void confirm(true)}>继续下一步</Button></div></Dialog.Footer></Dialog.Content></Dialog>
    </>;
}
