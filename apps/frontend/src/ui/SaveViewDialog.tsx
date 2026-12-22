import { InlineLoading } from './InlineLoading';
import { useEffect, useState, type ReactNode } from 'react';
import { Button, Input, Modal, Select } from '@gate/gate-ui';
import { UserSelect, type UserPickerOption } from './UserSelect';

export type SaveViewVisibility = 'private' | 'space' | 'specified';
export type SaveViewNavScope = 'personal' | 'space';

export type SaveViewCollaborator = {
    type: 'user' | 'group';
    id: string;
    name?: string;
    role: 'viewer' | 'editor';
};

export type SaveViewPayload = {
    name: string;
    visibility: SaveViewVisibility;
    collaborators: SaveViewCollaborator[];
    nav: {
        pinned: boolean;
        scope: SaveViewNavScope;
    };
};

export type SaveViewDialogProps = {
    title?: string;
    initialName?: string;
    collaboratorOptions?: UserPickerOption[];
    collaboratorLoading?: boolean;
    showPinToNav?: boolean;
    triggerText?: string;
    triggerDisabled?: boolean;
    triggerLoading?: boolean;
    triggerClassName?: string;
    triggerLeftSection?: ReactNode;
    triggerType?: 'primary' | 'secondary';
    triggerSize?: 'sm' | 'md' | 'lg';
    open?: boolean;
    submitting?: boolean;
    onOpenChange?: (open: boolean) => void;
    onTriggerSubmit?: () => void | Promise<void>;
    onCancel?: () => void;
    onSubmit: (payload: SaveViewPayload) => void | Promise<void>;
};

type ViewUserSelectProps = {
    label: string;
    value: string[];
    options: UserPickerOption[];
    loading: boolean;
    onChange: (value: string[]) => void;
    hint?: string;
};

function ViewUserSelect({ label, value, options, loading, onChange, hint }: ViewUserSelectProps) {
    return (
        <label className="block">
            <span className="mb-1 flex items-center justify-between text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
                <span>{label}</span>
                {hint ? <span className="text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">{hint}</span> : null}
            </span>
            <UserSelect
                options={options}
                selectedIds={value}
                onSelectedIdsChange={onChange}
                placeholder={loading ? '加载中…' : '搜索人员'}
                nothingFound={loading ? <span className="inline-flex items-center gap-2"><InlineLoading />正在加载用户…</span> : '暂无可选用户'}
            />
        </label>
    );
}

function buildNameLookup(options: UserPickerOption[], ids: string[]) {
    const nameById = new Map(options.map((option) => [option.value, option.label]));
    ids.forEach((id) => {
        if (!nameById.has(id)) nameById.set(id, id);
    });
    return nameById;
}

export function SaveViewDialog({
    title = '存为视图',
    initialName = '',
    collaboratorOptions = [],
    collaboratorLoading = false,
    showPinToNav = true,
    triggerText = '存为视图',
    triggerDisabled = false,
    triggerLoading = false,
    triggerClassName,
    triggerLeftSection,
    triggerType = 'secondary',
    triggerSize = 'md',
    open,
    submitting = false,
    onOpenChange,
    onCancel,
    onTriggerSubmit,
    onSubmit,
}: SaveViewDialogProps) {
    const [internalOpen, setInternalOpen] = useState(false);
    const [triggerSubmitting, setTriggerSubmitting] = useState(false);
    const [internalSubmitting, setInternalSubmitting] = useState(false);
    const opened = open ?? internalOpen;
    const isSubmitting = submitting || internalSubmitting || triggerSubmitting;
    const [name, setName] = useState(initialName);
    const [visibility, setVisibility] = useState<SaveViewVisibility>('space');
    const [collaboratorIds, setCollaboratorIds] = useState<string[]>([]);
    const [memberIds, setMemberIds] = useState<string[]>([]);
    const [navScope, setNavScope] = useState<SaveViewNavScope>('personal');

    useEffect(() => {
        if (!opened) return;
        setName(initialName);
        setVisibility('space');
        setCollaboratorIds([]);
        setMemberIds([]);
        setNavScope('personal');
    }, [initialName, opened]);

    const trimmedName = name.trim();
    const allSelectedIds = [...collaboratorIds, ...memberIds];
    const nameById = buildNameLookup(collaboratorOptions, allSelectedIds);
    const editorCollaborators: SaveViewCollaborator[] = collaboratorIds.map((item) => ({
        type: 'user',
        id: item,
        name: nameById.get(item),
        role: 'editor',
    }));
    const viewerMembers: SaveViewCollaborator[] = memberIds.map((item) => ({
        type: 'user',
        id: item,
        name: nameById.get(item),
        role: 'viewer',
    }));
    const collaborators = [...editorCollaborators, ...viewerMembers];
    const specifiedMembersMissing = visibility === 'specified' && collaborators.length === 0;
    const memberOptions = collaboratorOptions.map((item) => ({
        ...item,
        disabled: collaboratorIds.includes(item.value),
    }));

    const handleCollaboratorsChange = (nextIds: string[]) => {
        setCollaboratorIds(nextIds);
        setMemberIds((currentIds) => currentIds.filter((id) => !nextIds.includes(id)));
    };

    const handleVisibilityChange = (nextVisibility: SaveViewVisibility) => {
        setVisibility(nextVisibility);
        if (nextVisibility !== 'specified') setMemberIds([]);
    };

    const setOpened = (nextOpen: boolean) => {
        if (open === undefined) setInternalOpen(nextOpen);
        onOpenChange?.(nextOpen);
        if (!nextOpen) onCancel?.();
    };

    const handleSubmit = async () => {
        if (!trimmedName || specifiedMembersMissing || isSubmitting) return;
        setInternalSubmitting(true);
        try {
            await onSubmit({
                name: trimmedName,
                visibility,
                collaborators,
                nav: {
                    pinned: true,
                    scope: navScope,
                },
            });
        } finally {
            setInternalSubmitting(false);
            setOpened(false);
        }
    };

    const handleTriggerClick = async () => {
        if (!onTriggerSubmit) {
            setOpened(true);
            return;
        }
        setTriggerSubmitting(true);
        try {
            await onTriggerSubmit();
        } finally {
            setTriggerSubmitting(false);
        }
    };

    return (
        <>
            <Button
                size={triggerSize}
                type={triggerType}
                radius={99}
                leftSection={triggerLeftSection}
                loading={triggerLoading || isSubmitting}
                disabled={triggerDisabled}
                className={triggerClassName}
                onClick={() => void handleTriggerClick()}
            >
                {triggerText}
            </Button>
            <Modal
                opened={opened}
                title={title}
                type="lg"
                onClose={() => setOpened(false)}
                closeOnClickOutside={!isSubmitting}
                closeOnEscape={!isSubmitting}
            classNames={{
                content: '!rounded-[12px] !bg-[var(--color-layer-1,var(--color-bg-primary,var(--app-surface)))]',
                header: '!items-start !gap-4 !rounded-t-[12px] !bg-[var(--color-layer-1,var(--color-bg-primary,var(--app-surface)))] !px-8 !pb-4 !pt-8',
                title: '!text-[20px] !font-semibold !leading-[1.3] !text-[var(--color-text-text-primary,var(--app-text))]',
                close: '!h-[26px] !w-6 !rounded-full !p-0',
                body: '!px-8 !pb-4 !pt-2',
            }}
            styles={{ content: { width: 588, maxWidth: 588 } }}
        >
            <div className="flex max-h-[432px] flex-col gap-6 overflow-y-auto overflow-x-hidden">
                <label className="flex flex-col gap-1">
                    <span className="flex items-center gap-1 text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
                        <span className="text-[var(--function-error,var(--app-danger))]">*</span>
                        <span>视图名称</span>
                    </span>
                    <Input
                        autoFocus
                        value={name}
                        maxLength={40}
                        placeholder="请输入视图名称"
                        className="w-full"
                        classNames={{ wrapper: '!w-full', input: '!h-10 !w-full !rounded-[6px] !border-0 !bg-[var(--color-cmpt-input,#f5f6f7)] !px-2 !py-[11px] !text-[14px] !font-medium !leading-[1.3] !text-[var(--color-text-text-primary,var(--app-text))] placeholder:!text-[var(--color-text-text-secondary,#84888c)]' }}
                        onChange={(event) => setName(event.currentTarget.value)}
                    />
                </label>

                <ViewUserSelect
                    label="协作者"
                    value={collaboratorIds}
                    options={collaboratorOptions}
                    loading={collaboratorLoading}
                    onChange={handleCollaboratorsChange}
                />

                <div>
                    <span className="mb-2 block text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">可见范围</span>
                    <div className="grid w-full grid-cols-2 gap-3">
                        <label className={`flex h-[62px] cursor-pointer items-center gap-3 rounded-[8px] border border-solid px-4 py-3 transition-colors ${
                            visibility === 'space'
                                ? 'border-[var(--color-text-text-primary,#070808)] bg-[var(--color-cmpt-input,#f5f6f7)]'
                                : 'border-transparent bg-[var(--color-cmpt-input,#f5f6f7)] hover:border-[var(--color-text-text-primary,#070808)]'
                        }`}>
                            <input
                                type="radio"
                                name="save-view-visibility"
                                value="space"
                                checked={visibility === 'space'}
                                className="size-4 shrink-0 accent-[var(--color-text-text-primary,#070808)]"
                                onChange={() => handleVisibilityChange('space')}
                            />
                            <span className="block min-w-0">
                                <span className="block text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">公开</span>
                                <span className="mt-1 block text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-muted))]">
                                    空间内所有成员可见
                                </span>
                            </span>
                        </label>
                        <label className={`flex h-[62px] cursor-pointer items-center gap-3 rounded-[8px] border border-solid px-4 py-3 transition-colors ${
                            visibility === 'specified'
                                ? 'border-[var(--color-text-text-primary,#070808)] bg-[var(--color-cmpt-input,#f5f6f7)]'
                                : 'border-transparent bg-[var(--color-cmpt-input,#f5f6f7)] hover:border-[var(--color-text-text-primary,#070808)]'
                        }`}>
                            <input
                                type="radio"
                                name="save-view-visibility"
                                value="specified"
                                checked={visibility === 'specified'}
                                className="size-4 shrink-0 accent-[var(--color-text-text-primary,#070808)]"
                                onChange={() => handleVisibilityChange('specified')}
                            />
                            <span className="block min-w-0">
                                <span className="block text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">指定成员</span>
                                <span className="mt-1 block text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-muted))]">
                                    协作者、管理员和指定成员可见
                                </span>
                            </span>
                        </label>
                    </div>
                    {visibility === 'specified' ? (
                        <div className="mt-6">
                            <ViewUserSelect
                                label="成员"
                                hint="仅查看"
                                value={memberIds}
                                options={memberOptions}
                                loading={collaboratorLoading}
                                onChange={(nextIds) => {
                                    setMemberIds(nextIds.filter((id) => !collaboratorIds.includes(id)));
                                }}
                            />
                        </div>
                    ) : null}
                    {specifiedMembersMissing ? (
                        <div className="mt-1 text-[11px] text-[var(--app-danger)]">
                            请至少选择一位协作者或成员
                        </div>
                    ) : null}
                </div>

                {showPinToNav ? (
                    <div className="flex flex-col gap-1">
                        <span className="flex items-center gap-1 text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
                            <span className="text-[var(--function-error,var(--app-danger))]">*</span>
                            <span>添加至导航</span>
                        </span>
                        <Select
                            className="w-full"
                            data={[
                                { value: 'personal', label: '个人' },
                                { value: 'space', label: '空间' },
                            ]}
                            value={navScope}
                            allowDeselect={false}
                            styles={{ input: { height: 40, background: 'var(--color-cmpt-input,#f5f6f7)', borderRadius: 6, border: 0, paddingInline: 8, fontSize: 14, fontWeight: 500, lineHeight: 1.3, color: 'var(--color-text-text-primary,var(--app-text))' } }}
                            onChange={(value: string | null) => {
                                if (value === 'personal' || value === 'space') setNavScope(value);
                            }}
                        />
                    </div>
                ) : null}
            </div>
            <Modal.Footer className="!bg-[var(--color-layer-1,var(--color-bg-primary,var(--app-surface)))] !px-8 !pb-8 !pt-4">
                <div className="flex w-full justify-end gap-3">
                    <Button type="secondary" disabled={isSubmitting} onClick={() => setOpened(false)} styles={{ root: { background: 'var(--color-cmpt-button-soft,#f5f6f7)' }, label: { color: 'var(--color-text-text-primary,#070808)', fontSize: 14, fontWeight: 500, lineHeight: 1.3 } }}>
                        取消
                    </Button>
                    <Button
                        type="primary"
                        loading={isSubmitting}
                        onClick={handleSubmit}
                    >
                        保存
                    </Button>
                </div>
            </Modal.Footer>
            </Modal>
        </>
    );
}
