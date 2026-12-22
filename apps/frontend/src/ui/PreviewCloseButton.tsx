import { X } from 'lucide-react';
import './previewMotion.css';

export function PreviewCloseButton({ onClick, label = '关闭预览', disabled = false }: {
    onClick: () => void;
    label?: string;
    disabled?: boolean;
}) {
    return (
        <button type="button" className="preview-close-button" aria-label={label} onClick={onClick} disabled={disabled}>
            <X size={16} aria-hidden="true" />
        </button>
    );
}
