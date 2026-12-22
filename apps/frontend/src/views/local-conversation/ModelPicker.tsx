import { useState } from 'react';
import { PopupMenu } from '@/ui';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';

export function ModelPicker({ models = [], value, disabled, onChange }: {
    models?: { id: string; label?: string; is_default?: boolean }[];
    value: string;
    disabled: boolean;
    onChange: (model: string) => void;
}) {
    const [open, setOpen] = useState(false);
    const defaultModel = models.find((model) => model.is_default);
    const defaultLabel = defaultModel?.label || defaultModel?.id;
    const options = [{ id: '', label: defaultLabel ? `默认（${defaultLabel}）` : '默认' }, ...models];
    if (value && !models.some((model) => model.id === value)) {
        options.push({ id: value, label: `${value}（未在目录中）` });
    }
    const label = value ? options.find((model) => model.id === value)?.label || value : defaultLabel || '默认模型';
    return <PopupMenu open={open && !disabled} onOpenChange={setOpen} disabled={disabled}>
        <PopupMenu.Trigger><button type="button" disabled={disabled} className="cli-model-trigger" aria-label={`模型：${label}`}>
            <span>{label}</span>
            <svg width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.5" aria-hidden><path d="m4 6 4 4 4-4" /></svg>
        </button></PopupMenu.Trigger>
        <PopupMenu.Content side="top" align="end" sideOffset={10} aria-label="选择模型"
            classNames={{ content: 'cli-model-popup' }} styles={{ content: { zIndex: APP_OVERLAY_Z_INDEX.requirementDetailModal } }}
            popupRender={() => <>
                <div className="cli-model-heading">选择模型</div>
                <div role="group" aria-label="可用模型">
                    {options.map((model) => <button type="button" className="cli-model-option" key={model.id}
                        aria-pressed={model.id === value} onClick={() => { onChange(model.id); setOpen(false); }}>
                        <span>{model.label || model.id}</span>
                        {model.id === value && <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" aria-hidden><path d="m5 12 4 5L19 6" /></svg>}
                    </button>)}
                </div>
            </>} />
    </PopupMenu>;
}
