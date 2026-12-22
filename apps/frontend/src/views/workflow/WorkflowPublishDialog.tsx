import { Button } from '@gate/gate-ui';
import { Dialog } from '@/ui/Dialog';
import type { WorkflowPublishPayload } from './workflowTypes';

interface WorkflowPublishDialogProps {
    open: boolean;
    onOpenChange: (open: boolean) => void;
    error?: string;
    publishing: boolean;
    onPublish: (payload: WorkflowPublishPayload) => void;
}

export function WorkflowPublishDialog({ open, onOpenChange, error, publishing, onPublish }: WorkflowPublishDialogProps) {
    return <Dialog open={open} onOpenChange={(nextOpen) => { if (!publishing) onOpenChange(nextOpen); }}>
        <Dialog.Content type="md" withCloseButton title="发布 Workflow" closeOnClickOutside={!publishing} closeOnEscape={!publishing} classNames={{ content: 'workflow-modal-content' }} styles={{ body: { padding: 0 } }}>
            <Dialog.Body className="workflow-publish-dialog">
                {!error ? <div className="workflow-publish-success">发布前校验已通过</div> : null}
                <p>发布后可在需求模板的节点任务配置中选择此 Workflow。已有任务继续使用原发布版本。</p>
                {error ? <div className="workflow-publish-error" role="alert">{error}</div> : null}
            </Dialog.Body>
            <Dialog.Footer className="flex items-center justify-end gap-3 px-8 py-5">
                <Button type="secondary" disabled={publishing} onClick={() => onOpenChange(false)}>取消</Button>
                <Button type="primary" loading={publishing} disabled={publishing} onClick={() => onPublish({})}>确认发布</Button>
            </Dialog.Footer>
        </Dialog.Content>
    </Dialog>;
}
