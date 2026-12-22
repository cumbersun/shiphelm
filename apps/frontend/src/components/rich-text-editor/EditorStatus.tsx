import type { ReactNode } from 'react';
import { IconAlertCircle, IconCheck, IconLoader2 } from '@/ui/icons';

export type EditorStatusTone = 'progress' | 'success' | 'error';
export interface EditorStatusAction { label: string; onClick: () => void; disabled?: boolean }

/** 编辑器统一状态提示：保存中 / 已保存 / 上传中 / 错误，固定显示在右上角（编辑时在工具栏末端，预览时在区块标题右侧）。 */
export function EditorStatus({ tone, message, actions = [] }: { tone: EditorStatusTone; message: ReactNode; actions?: EditorStatusAction[] }) {
    const Icon = tone === 'error' ? IconAlertCircle : tone === 'success' ? IconCheck : IconLoader2;
    return <div className="crte-status-chip" data-tone={tone} role={tone === 'error' ? 'alert' : 'status'} aria-live="polite">
        <Icon className="crte-status-chip-icon" size={14} stroke={1.8} aria-hidden />
        <span className="crte-status-chip-text" title={typeof message === 'string' ? message : undefined}>{message}</span>
        {actions.map(action => <button key={action.label} type="button" disabled={action.disabled}
            onMouseDown={event => event.preventDefault()} onClick={event => { event.stopPropagation(); action.onClick(); }}>{action.label}</button>)}
    </div>;
}
