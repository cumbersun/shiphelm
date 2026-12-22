import { useId, useRef, type ComponentProps, type ReactNode } from 'react';
import { Tooltip } from '@gate/gate-ui';
import { ChevronDown } from 'lucide-react';
import { InlineLoading, PopupMenu } from '@/ui';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { ComposerInput } from './ComposerInput';
import { ExecutionTools } from './ExecutionTools';
import { ModelPicker } from './ModelPicker';
import { PermissionPicker } from './Permissions';
import { RequestContextPicker } from './RequestContextPicker';

type WithDisabledReason<T> = T & { disabledReason?: string };
export interface ConversationComposerProps {
    input: Omit<ComponentProps<typeof ComposerInput>, 'onKeyDown'>;
    directory: {
        label: string;
        tooltip?: string;
        tooltipOpened?: boolean;
        disabled: boolean;
        disabledReason?: string;
        onChoose: () => void;
        popup?: { open: boolean; onOpenChange: (open: boolean) => void; content: ReactNode };
    };
    client: ComponentProps<typeof ExecutionTools>;
    resources: WithDisabledReason<ComponentProps<typeof RequestContextPicker>>;
    permission: WithDisabledReason<ComponentProps<typeof PermissionPicker>>;
    model: WithDisabledReason<ComponentProps<typeof ModelPicker>>;
    beforeInput?: ReactNode;
    resourceActions?: ReactNode;
    status?: string;
    action?: ReactNode;
    active?: boolean;
    pending?: boolean;
    sendDisabled: boolean;
    sending?: boolean;
    stopPending?: boolean;
    localFinished?: boolean;
    onSend: () => void;
    onStop: () => void;
}

// A focusable wrapper lets disabled controls explain why they are unavailable.
// The nested native button remains disabled, including keyboard activation.
function ComposerControl({ label, reason, className = '', children }: { label: string; reason?: string; className?: string; children: ReactNode }) {
    const descriptionID = useId();
    return <Tooltip label={reason || label} position="top" withArrow withClose={false} withinPortal
        zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal} events={{ hover: true, focus: true }}>
        <div className={`cli-composer-control ${className}`} tabIndex={reason ? 0 : undefined} role={reason ? 'group' : undefined}
            aria-label={reason ? `${label}不可用` : undefined} aria-describedby={reason ? descriptionID : undefined}>
            {children}
            {reason && <span id={descriptionID} className="sr-only">{reason}</span>}
        </div>
    </Tooltip>;
}

export function ConversationComposer({ input, directory, client, resources, permission, model, beforeInput, resourceActions, status, action,
    active, pending, sending, sendDisabled, stopPending, localFinished, onSend, onStop }: ConversationComposerProps) {
    const directoryContentRef = useRef<HTMLDivElement>(null);
    const send = () => { if (!sendDisabled) onSend(); };
    const directoryButton = <button type="button" className="cli-directory-trigger" disabled={directory.disabled} onClick={directory.popup ? undefined : directory.onChoose}>
        <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden><path d="M3 7V5h7l2 2h9v13H3Z" /></svg>
        <span>工作目录：{directory.label}</span><ChevronDown size={12} aria-hidden />
    </button>;
    const directoryPicker = directory.popup ? <PopupMenu open={directory.popup.open} onOpenChange={directory.popup.onOpenChange} disabled={directory.disabled}>
        <PopupMenu.Trigger>{directoryButton}</PopupMenu.Trigger>
        <PopupMenu.Content aria-label="选择工作目录" side="top" align="start" sideOffset={8}
            onOpenAutoFocus={(event) => { event.preventDefault(); directoryContentRef.current?.focus(); }}
            classNames={{ content: 'cli-request-popup cli-directory-popup' }}
            styles={{ content: { zIndex: APP_OVERLAY_Z_INDEX.requirementDetailModal } }}
            popupRender={() => <div ref={directoryContentRef} tabIndex={-1} className="cli-directory-content">{directory.popup?.content}</div>} />
    </PopupMenu> : directoryButton;
    return <div className="cli-composer-shell">
        <form className="cli-composer" onSubmit={(event) => { event.preventDefault(); send(); }}>
            {beforeInput}
            <ComposerInput {...input} onKeyDown={(event) => {
                if (event.key === 'Enter' && !event.shiftKey && !event.altKey && !event.repeat && !event.isComposing && event.keyCode !== 229) {
                    event.preventDefault(); send();
                }
            }} />
            <div className="cli-composer-tools">
                <ComposerControl label="添加资料" reason={resources.disabled ? resources.disabledReason : undefined}><RequestContextPicker key={input.scope} {...resources} /></ComposerControl>
                {resourceActions}
                <ComposerControl label="权限设置" reason={permission.disabled ? permission.disabledReason : undefined}><PermissionPicker {...permission} /></ComposerControl>
                <span className="cli-composer-status">{status}</span>
                <ComposerControl label="选择模型" reason={model.disabled ? model.disabledReason : undefined} className="cli-model-control"><ModelPicker {...model} /></ComposerControl>
                {active && <button type="button" className="cli-stop" aria-label="停止当前执行" title="停止当前执行，不撤销已完成的修改" disabled={stopPending || localFinished} onClick={onStop}>{stopPending || localFinished ? <InlineLoading size={12} /> : null}{localFinished ? '同步中' : stopPending ? '停止中' : '停止'}</button>}
                {action || <button className="cli-primary cli-round" aria-label={pending ? '等待会话就绪' : active ? '加入队列' : '发送'} disabled={sendDisabled}>
                    {pending ? <span aria-label="暂不可发送"><SendIcon /></span> : active || sending ? <InlineLoading size={14} label={active ? '执行中' : '发送中'} /> : <SendIcon />}
                </button>}
            </div>
        </form>
        <div className="cli-work-location">
            {directory.disabled && directory.disabledReason
                ? <ComposerControl label="工作目录" reason={directory.disabledReason} className="cli-directory-control">{directoryPicker}</ComposerControl>
                : <Tooltip label={directory.tooltip} opened={directory.tooltipOpened} position="top-start" withArrow withClose={false} withinPortal zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal} events={{ hover: true, focus: true }}><div className="cli-composer-control cli-directory-control">{directoryPicker}</div></Tooltip>}
            <ExecutionTools {...client} />
        </div>
    </div>;
}

function SendIcon() {
    return <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden><path d="M12 19V5m-7 7 7-7 7 7" /></svg>;
}
