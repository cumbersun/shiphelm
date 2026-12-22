import { useState } from 'react';
import { Switch, Tooltip } from '@gate/gate-ui';
import { PopupMenu } from '@/ui/PopupMenu';
import { IconCircleCheck, IconList, IconDotsVertical, IconRefresh, IconRotate } from '@/ui/icons';
import '@/ui/DetailHeaderActions/style.css';
import type { WorkbenchPreferences } from './workbenchPreferences';

export function WorkbenchMoreMenu({ preferences, onChange, onRefresh, onReset, refreshing, disabled, tourOpen = false }: {
    tourOpen?: boolean;
    preferences: WorkbenchPreferences;
    onChange: (next: WorkbenchPreferences) => void;
    onRefresh: () => void;
    onReset: () => void;
    refreshing: boolean;
    disabled: boolean;
}) {
    const [open, setOpen] = useState(false);
    const changed = !preferences.showCompleted || preferences.showAllTasks;
    return <PopupMenu open={tourOpen || open} onOpenChange={value => { if (!tourOpen) setOpen(value); }}>
        <PopupMenu.Trigger asChild>
            <button data-workbench-tour="more" type="button" aria-label="工作台更多选项" title={changed ? '更多 · 已调整显示设置' : '更多'}
                className="flex size-8 shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent text-[var(--color-icon-icon-secondary)] hover:bg-[var(--color-bg-secondary)] focus-visible:outline focus-visible:outline-2 focus-visible:outline-[var(--app-accent)]">
                <IconDotsVertical size={16} aria-hidden="true" />
            </button>
        </PopupMenu.Trigger>
        <PopupMenu.Content onOpenAutoFocus={event => { if (tourOpen) event.preventDefault(); }} onCloseAutoFocus={event => { if (tourOpen) event.preventDefault(); }} size="sm" align="end" classNames={{ content: 'detail-header-menu' }} styles={{ content: { width: 248 } }}
            popupRender={() => <div data-workbench-tour="settings" role="group" aria-label="工作台显示设置">
                {([
                    { key: 'showAllTasks', inverted: false, label: '查看所有任务', icon: IconList, description: '关闭后仅展示逾期事项、排期覆盖今天的任务和修复截止日为今天的 Bug。' },
                    { key: 'showCompleted', inverted: true, label: '隐藏已完成任务', icon: IconCircleCheck, description: '开启后隐藏已完成事项；关闭后显示近 7 天已完成事项。' },
                ] as const).map(item => {
                    const label = <span className="flex items-center gap-2"><item.icon size={16} aria-hidden="true" />{item.label}</span>;
                    return <Tooltip key={item.key} label={item.description} position="left" withinPortal zIndex={1700} offset={12} withArrow={false} multiline w={280}>
                        <div>
                            <Switch role="switch" aria-label={item.label} size={16}
                                className="workbench-more-toggle" checked={item.inverted ? !preferences[item.key] : preferences[item.key]} disabled={disabled || tourOpen}
                                label={label}
                                styles={{ body: { flexDirection: 'row-reverse', alignItems: 'center', width: '100%', padding: '0 8px', cursor: disabled ? 'not-allowed' : 'pointer' }, labelWrapper: { flex: 1, padding: 0 }, label: { display: 'flex', alignItems: 'center', minHeight: 32, padding: 0, fontSize: 13, fontWeight: 400, cursor: disabled ? 'not-allowed' : 'pointer' }, track: { margin: 0, cursor: disabled ? 'not-allowed' : 'pointer' } }}
                                onChange={event => { onChange({ ...preferences, [item.key]: item.inverted ? !event.currentTarget.checked : event.currentTarget.checked }); setOpen(false); }} />
                        </div>
                    </Tooltip>;
                })}
                {!tourOpen && <><div role="separator" className="my-1 h-px w-full bg-[var(--color-line-divider-strong)]" />
                <button type="button" className="detail-header-menu-item" disabled={disabled || refreshing}
                    onClick={() => { onRefresh(); setOpen(false); }}>
                    <IconRefresh size={16} aria-hidden="true" /><span>{refreshing ? '正在刷新…' : '刷新数据'}</span>
                </button>
                <button type="button" className="detail-header-menu-item" disabled={disabled || !changed}
                    onClick={() => { onReset(); setOpen(false); }}>
                    <IconRotate size={16} aria-hidden="true" /><span>恢复默认设置</span>
                </button></>}
            </div>} />
    </PopupMenu>;
}
