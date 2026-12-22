import { useEffect, useState, type RefObject } from 'react';
import { Tooltip } from '@gate/gate-ui';
import { ChevronDown } from 'lucide-react';
import { PopupMenu } from '@/ui';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import type { Capability } from './api';
import './requestTools.css';
import { ExecutionProviderIcon } from './ExecutionProviderIcon';

export function RequestIcon({ name }: { name: 'terminal' | 'settings' | 'plus' | 'skill' | 'agent' }) {
    const paths = {
        terminal: 'M4 4h16v16H4ZM8 8l4 4-4 4m6 0h3',
        settings: 'M3 7h4m4 0h10M3 17h10m4 0h4M7 4h4v6H7Zm6 10h4v6h-4Z',
        plus: 'M12 4v16M4 12h16',
        skill: 'm12 3 9 5v9l-9 5-9-5V8Zm-9 5 9 5 9-5m-9 5v9',
        agent: 'M12 2v3M5 7h14v13H5ZM2 11v5m20-5v5M8 12h.01M16 12h.01M9 16h6',
    };
    return <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden><path d={paths[name]} /></svg>;
}

export function ExecutionTools({ value, capability, capabilities, nativeTools, warning, disabled, disabledReason = '已有对话，无法切换客户端。请新建会话后选择。', triggerRef, onSelect }: {
    value: string; capability?: Capability; capabilities?: Capability[]; disabled: boolean; triggerRef?: RefObject<HTMLButtonElement>;
    nativeTools?: Pick<Capability, 'provider' | 'installed' | 'authentication'>[];
    warning?: string;
    disabledReason?: string;
    model: string; onSelect: (provider: string) => void;
}) {
    const [open, setOpen] = useState(false);
    useEffect(() => { if (disabled) setOpen(false); }, [disabled]);
    const label = ({ codex: 'Codex', cursor: 'Cursor', claude: 'Claude Code' } as Record<string, string>)[value] || '选择执行工具';
    const trigger = <button type="button" ref={triggerRef} aria-label="选择执行工具" aria-description={warning && label + ' CLI ' + warning} disabled={disabled} className="cli-tool-trigger"><ExecutionProviderIcon provider={value} /><span>{label}</span>{warning && <span className="cli-provider-warning">{warning}</span>}<ChevronDown className="cli-tool-chevron" size={12} aria-hidden /></button>;
    return <div className="cli-execution-tools">
        {disabled ? <Tooltip label={disabledReason} position="top" withArrow withClose={false} withinPortal zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal} events={{ hover: true, focus: true }}><span className="cli-provider-disabled" tabIndex={0} role="group" aria-label="客户端不可用" aria-disabled="true">{trigger}</span></Tooltip> : <Tooltip label="切换客户端" opened={open ? false : undefined} position="top" withArrow withClose={false} withinPortal zIndex={APP_OVERLAY_Z_INDEX.requirementDetailModal} events={{ hover: true, focus: true }}><span><PopupMenu open={open} onOpenChange={setOpen}>
            <PopupMenu.Trigger>{trigger}</PopupMenu.Trigger>
            <PopupMenu.Content side="top" align="end" sideOffset={8} classNames={{ content: 'cli-request-popup cli-provider-popup' }} styles={{ content: { zIndex: APP_OVERLAY_Z_INDEX.requirementDetailModal } }} popupRender={() => <>
                <div className="cli-request-hint">选择执行工具</div>
                {(['codex', 'cursor', 'claude'] as const).map((id) => {
                    const name = ({ codex: 'Codex', cursor: 'Cursor', claude: 'Claude Code' })[id];
                    const item = capabilities?.find(item => item.provider === id) ?? (id === 'codex' ? capability : undefined);
                    const observed = nativeTools?.find(tool => tool.provider === id);
                    const authentication = observed?.authentication ?? item?.authentication;
                    const auth = authentication?.error_code ? undefined : authentication?.state;
                    const missing = (value === id && warning === '未安装') || auth === 'not_installed' || !(observed?.installed ?? item?.installed);
                    const loginLabel = value === id ? warning : auth === 'expired' ? '登录已过期' : auth === 'login_required' ? '未登录' : undefined;
                    const status = missing ? '未检测到安装' : loginLabel ? `已安装，${loginLabel}` : '已安装';
                    return <button type="button" className="cli-request-option" key={id} disabled={disabled} aria-pressed={value === id} onClick={() => { setOpen(false); onSelect(id); }}>
                        <ExecutionProviderIcon provider={id} /><span><strong>{name}</strong><small>{status}</small></span>{(id === 'claude') && <span className="cli-provider-beta">Beta</span>}{value === id && <span aria-hidden>✓</span>}
                    </button>;
                })}
            </>} />
        </PopupMenu></span></Tooltip>}
    </div>;
}
