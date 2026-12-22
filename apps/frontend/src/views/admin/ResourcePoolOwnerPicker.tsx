import { useState } from 'react';
import { Switch } from '@gate/gate-ui';
import type { ResourcePoolBusinessRef } from '@/api/resourcePoolApi';

type ResourcePoolOwnerPickerProps = {
    ariaLabel: string;
    businesses: ResourcePoolBusinessRef[];
    isOwner: boolean;
    onChange: (isOwner: boolean) => Promise<boolean>;
};

export function ResourcePoolOwnerPicker({
    ariaLabel,
    businesses,
    isOwner,
    onChange,
}: ResourcePoolOwnerPickerProps) {
    const [saving, setSaving] = useState(false);
    if (businesses.length === 0) {
        return (
            <button
                type="button"
                aria-label="请先选择业务线"
                className="inline-flex max-w-full cursor-not-allowed items-center gap-1 rounded px-1 text-left opacity-60"
                disabled
                title="请先选择业务线"
            >
                <span className="text-[13px] font-normal leading-6 text-[var(--color-text-text-tertiary)]">请先选择业务线</span>
            </button>
        );
    }

    const checked = isOwner;
    const save = async (next: boolean) => {
        if (next === checked || saving) return;
        setSaving(true);
        try {
            await onChange(next);
        } finally {
            setSaving(false);
        }
    };

    return (
        <span className="inline-flex items-center gap-2">
            <Switch
                aria-label={ariaLabel}
                checked={checked}
                disabled={saving}
                onChange={(event) => void save(event.currentTarget.checked)}
            />
            <span className="text-[13px] leading-6 text-[var(--color-text-text-primary)]">{checked ? '是' : '否'}</span>
        </span>
    );
}
