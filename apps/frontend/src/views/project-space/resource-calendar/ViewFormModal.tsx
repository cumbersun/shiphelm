/**
 * @file src/views/project-space/resource-calendar/ViewFormModal.tsx
 * @module project-space/resource-calendar（资源日历）
 * @description 排期视图的新建/编辑表单弹窗与删除确认弹窗，被 ViewListPage.tsx 引用。
 * @owner miquel-fe
 */
import { useEffect, useRef, useState, type CSSProperties, type ElementRef } from 'react';
import dayjs, { type Dayjs } from 'dayjs';
import {
    Button as GateButton,
    Input as GateInput,
    Modal as GateModal,
    Radio,
    RadioGroup,
    Tooltip,
} from '@gate/gate-ui';
import { ManagementDateRangePicker } from '@/components/advanced-entity/ManagementDatePicker';
import { useDropdownEscape } from '@/hooks/useDropdownEscape';
import { PeopleGroupSelect } from './PeopleGroupSelect';
import type { CalendarViewScope, CreateViewFormState, PeopleGroupOption, ViewModalMode } from './types';

function PeopleRangeInfoIcon() {
    return (
        <svg width="12" height="12" viewBox="0 0 12 12" fill="none" xmlns="http://www.w3.org/2000/svg" aria-hidden="true">
            <path
                fillRule="evenodd"
                clipRule="evenodd"
                d="M6 11C8.76142 11 11 8.76142 11 6C11 3.23858 8.76142 1 6 1C3.23858 1 1 3.23858 1 6C1 8.76142 3.23858 11 6 11ZM6.70215 4.84551H6.75507C6.66101 5.30502 6.52973 5.7487 6.3989 6.19089C6.19916 6.86594 6.00046 7.53749 5.93682 8.2565C5.95204 8.27175 5.95851 8.27823 5.96629 8.28098C5.97203 8.28301 5.9785 8.28301 5.98973 8.28301C6.22285 8.37633 6.39192 8.12224 6.53466 7.90772C6.63433 7.75793 6.72115 7.62744 6.80798 7.648C7.04612 7.701 6.64973 8.124 6.5968 8.177C6.38563 8.4415 5.98973 8.9175 5.51446 8.9175C5.171 8.9175 4.8275 8.70701 4.88042 8.15051C4.91502 7.78679 5.06242 7.32248 5.20457 6.87469C5.27992 6.63734 5.3538 6.40463 5.40862 6.194C5.4205 6.14888 5.4328 6.10439 5.44486 6.0608C5.56707 5.61894 5.66399 5.26851 5.03919 5.26851V5.136C5.27681 5.04351 5.57382 5.01713 5.87078 4.99076C6.16779 4.96439 6.46474 4.93801 6.70215 4.84551ZM6.22104 3.19808C6.3166 3.13413 6.42895 3.1 6.54389 3.1C6.6976 3.10131 6.84466 3.16304 6.95335 3.27191C7.06205 3.38077 7.1237 3.52805 7.125 3.682C7.125 3.79711 7.09092 3.90963 7.02706 4.00534C6.96321 4.10105 6.87245 4.17565 6.76627 4.2197C6.66008 4.26375 6.54324 4.27528 6.43052 4.25282C6.31779 4.23036 6.21425 4.17493 6.13298 4.09354C6.05171 4.01214 5.99636 3.90844 5.97394 3.79554C5.95152 3.68265 5.96302 3.56563 6.00701 3.45928C6.05099 3.35293 6.12547 3.26204 6.22104 3.19808Z"
                fill="#A0A3A7"
            />
        </svg>
    );
}

export interface ScheduleViewFormModalProps {
    open: boolean;
    mode: ViewModalMode;
    formState: CreateViewFormState;
    spaceId?: string;
    initialSelectOptions: PeopleGroupOption[];
    canSave: boolean;
    saving: boolean;
    onCancel: () => void;
    onSave: () => void;
    onFormStateChange: (next: CreateViewFormState) => void;
}

export function ScheduleViewFormModal({
    open,
    mode,
    formState,
    spaceId,
    initialSelectOptions,
    canSave,
    saving,
    onCancel,
    onSave,
    onFormStateChange,
}: ScheduleViewFormModalProps) {
    const [collaboratorsOpen, setCollaboratorsOpen] = useState(false);
    const [membersOpen, setMembersOpen] = useState(false);
    const [peopleOpen, setPeopleOpen] = useState(false);
    const [dateOpen, setDateOpen] = useState(false);
    const datePickerRef = useRef<ElementRef<typeof ManagementDateRangePicker>>(null);
    const dateFieldRef = useRef<HTMLDivElement>(null);
    useDropdownEscape(open && dateOpen, () => {
        datePickerRef.current?.closeDropdown();
        dateFieldRef.current?.querySelector('input')?.focus();
    });
    useEffect(() => {
        if (!open) {
            setCollaboratorsOpen(false);
            setMembersOpen(false);
            setPeopleOpen(false);
            setDateOpen(false);
        }
    }, [open]);
    const setFormStateField = (patch: Partial<CreateViewFormState>) => {
        onFormStateChange({ ...formState, ...patch });
    };

    const toPickerRange = (): [Date | null, Date | null] => (
        formState.dateRange ? [formState.dateRange?.[0].toDate(), formState.dateRange?.[1].toDate()] : [null, null]
    );
    // 日期选择器需要保留“只选了开始日期”的中间态，否则受控值会被重置成空，导致第二个日期永远选不上。
    const [dateRangeDraft, setDateRangeDraft] = useState<[Date | null, Date | null]>(toPickerRange);

    useEffect(() => {
        setDateRangeDraft(toPickerRange());
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [formState.dateRange, open]);

    return (
        <GateModal
            opened={open}
            onClose={onCancel}
            title={mode === 'edit' ? '编辑人员排期视图' : '新建人员排期视图'}
            type="lg"
            withCloseButton
            closeOnClickOutside={false}
            closeOnEscape={!collaboratorsOpen && !membersOpen && !peopleOpen && !dateOpen}
            style={{ '--gui-modal-size': '588px' } as CSSProperties}
            classNames={{
                content: '!rounded-[12px] !bg-[var(--color-layer-1,var(--color-bg-primary,var(--app-surface)))]',
                header: '!items-start !gap-4 !rounded-t-[12px] !bg-[var(--color-layer-1,var(--color-bg-primary,var(--app-surface)))] !px-5 !pb-6 !pt-8 sm:!px-8',
                title: '!m-0 !text-[20px] !font-semibold !leading-[1.3] !text-[var(--color-text-text-primary,var(--app-text))]',
                body: '!px-5 !pb-0 !pt-0 sm:!px-8',
            }}
            styles={{
                overlay: { background: 'var(--color-bg-mask,rgba(0,0,0,0.5))' },
                content: { flex: '0 1 588px', width: 588, maxWidth: 588 },
            }}
        >
            <div className="flex max-h-[min(620px,calc(100vh-220px))] flex-col gap-6 overflow-y-auto overflow-x-hidden pr-1">
                <label className="block">
                    <span className="mb-1 block text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
                        <span className="text-[var(--color-function-red,#f04438)]">*</span> 视图名称
                    </span>
                    <GateInput
                        autoFocus
                        value={formState.name}
                        maxLength={60}
                        placeholder="请输入视图名称，如 PD (B端) 排期-PAY"
                        className="w-full"
                        styles={{ input: { background: 'var(--color-cmpt-input,var(--app-surface-alt))', borderRadius: 6, fontWeight: 500 } }}
                        onChange={(event) => {
                            const name = event.currentTarget.value;
                            setFormStateField({ name });
                        }}
                    />
                </label>

                <div className="block">
                    <span className="mb-1 block text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
                        协作者 <span className="text-[12px] font-normal text-[var(--color-text-text-secondary,var(--app-text-secondary))]">可改视图配置的人（可选）</span>
                    </span>
                    <PeopleGroupSelect
                        value={formState.collaboratorIds}
                        onDropdownOpenChange={setCollaboratorsOpen}
                        placeholder="搜索并选择协作者"
                        spaceId={spaceId}
                        initialOptions={initialSelectOptions}
                        onChange={(value) => setFormStateField({ collaboratorIds: value })}
                    />
                </div>

                <div>
                    <span className="mb-1 block text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">可见范围</span>
                    <RadioGroup
                        value={formState.visibility}
                        onChange={(value) => {
                            const visibility = value as CalendarViewScope;
                            setFormStateField({
                                visibility,
                                visibleMemberIds: visibility === 'space' ? [] : formState.visibleMemberIds,
                            });
                        }}
                    >
                        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                            <label className={`flex cursor-pointer items-center gap-3 rounded-[8px] border border-solid px-4 py-3 transition-colors ${formState.visibility === 'space' ? 'border-[var(--color-text-text-primary,var(--app-text))] bg-[var(--color-cmpt-input,var(--app-surface-alt))]' : 'border-transparent bg-[var(--color-cmpt-input,var(--app-surface-alt))] hover:border-[var(--color-text-text-primary,var(--app-text))]'}`}>
                                <Radio value="space" />
                                <span className="flex min-w-0 flex-col gap-1">
                                    <span className="text-[14px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">公开</span>
                                    <span className="text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">空间内所有成员可见</span>
                                </span>
                            </label>
                            <label className={`flex cursor-pointer items-center gap-3 rounded-[8px] border border-solid px-4 py-3 transition-colors ${formState.visibility === 'members' ? 'border-[var(--color-text-text-primary,var(--app-text))] bg-[var(--color-cmpt-input,var(--app-surface-alt))]' : 'border-transparent bg-[var(--color-cmpt-input,var(--app-surface-alt))] hover:border-[var(--color-text-text-primary,var(--app-text))]'}`}>
                                <Radio value="members" />
                                <span className="flex min-w-0 flex-col gap-1">
                                    <span className="text-[14px] font-semibold leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">指定成员</span>
                                    <span className="text-[12px] font-normal leading-[1.3] text-[var(--color-text-text-secondary,var(--app-text-secondary))]">协作者、管理员和指定成员可见</span>
                                </span>
                            </label>
                        </div>
                    </RadioGroup>
                </div>

                {formState.visibility === 'members' ? (
                    <div className="block">
                        <span className="mb-1 block text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">指定成员</span>
                        <PeopleGroupSelect
                            value={formState.visibleMemberIds}
                            onDropdownOpenChange={setMembersOpen}
                            placeholder="搜索并选择可见成员或群组"
                            spaceId={spaceId}
                            initialOptions={initialSelectOptions}
                            onChange={(value) => setFormStateField({ visibleMemberIds: value })}
                        />
                    </div>
                ) : null}

                <div className="block">
                    <span className="mb-1 flex items-center gap-1.5 text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">
                        <span><span className="text-[var(--color-function-red,#f04438)]">*</span> 人员范围</span>
                        <Tooltip label="资源日历会展示这些成员或群组中的人员排期" position="top" zIndex={1400}>
                            <span className="inline-flex" aria-hidden="true">
                                <PeopleRangeInfoIcon />
                            </span>
                        </Tooltip>
                    </span>
                    <PeopleGroupSelect
                        value={formState.peopleRangeIds}
                        onDropdownOpenChange={setPeopleOpen}
                        placeholder="搜索并选择人员范围"
                        spaceId={spaceId}
                        initialOptions={initialSelectOptions}
                        onChange={(value) => setFormStateField({ peopleRangeIds: value })}
                    />
                </div>

                <div className="block">
                    <span className="mb-1 block text-[14px] font-normal leading-[1.3] text-[var(--color-text-text-primary,var(--app-text))]">时间筛选</span>
                    <div ref={dateFieldRef} className="w-full p-px sm:w-[calc((100%_-_12px)/2)]">
                        <ManagementDateRangePicker
                            ref={datePickerRef}
                            onDropdownOpen={() => setDateOpen(true)}
                            onDropdownClose={() => setDateOpen(false)}
                            value={dateRangeDraft}
                            w="100%"
                            withinPortal
                            zIndex={1200}
                            onChange={(value) => {
                                const nextDraft: [Date | null, Date | null] = [value?.[0] ?? null, value?.[1] ?? null];
                                setDateRangeDraft(nextDraft);
                                if (value && value[0] && value[1]) {
                                    const dateRange: [Dayjs, Dayjs] = [dayjs(value[0]), dayjs(value[1])];
                                    setFormStateField({ dateRange });
                                } else if (!nextDraft[0] && !nextDraft[1]) {
                                    setFormStateField({ dateRange: null });
                                }
                            }}
                        />
                    </div>
                </div>
            </div>
            <GateModal.Footer className="!flex !justify-end !gap-3 !bg-[var(--color-layer-1,var(--color-bg-primary,var(--app-surface)))] !px-5 !pb-8 !pt-6 sm:!px-8">
                <GateButton type="secondary" size="md" h={40} radius={99} px={24} onClick={onCancel}>
                    取消
                </GateButton>
                <GateButton
                    type="primary"
                    size="md"
                    h={40}
                    radius={99}
                    px={24}
                    loading={saving}
                    disabled={!canSave || !spaceId}
                    onClick={onSave}
                >
                    {mode === 'edit' ? '保存' : '创建'}
                </GateButton>
            </GateModal.Footer>
        </GateModal>
    );
}

export interface DeleteScheduleViewModalProps {
    open: boolean;
    targetName: string;
    pending: boolean;
    onCancel: () => void;
    onConfirm: () => void;
}

export function DeleteScheduleViewModal({
    open,
    targetName,
    pending,
    onCancel,
    onConfirm,
}: DeleteScheduleViewModalProps) {
    return (
        <GateModal
            opened={open}
            onClose={onCancel}
            title="删除排期视图"
            type="lg"
            withCloseButton
            closeOnClickOutside={!pending}
            closeOnEscape={!pending}
            style={{ '--gui-modal-size': '420px' } as CSSProperties}
            classNames={{ close: '[&_span]:hidden' }}
            styles={{
                overlay: { background: 'var(--color-bg-mask,rgba(0,0,0,0.5))' },
                content: {
                    flex: '0 1 420px',
                    width: 420,
                    maxWidth: 'calc(100vw - 32px)',
                    borderRadius: 16,
                    background: 'var(--color-layer-1,var(--app-surface))',
                    padding: 0,
                },
                header: {
                    minHeight: 0,
                    padding: '24px 24px 0',
                    background: 'var(--color-layer-1,var(--app-surface))',
                    borderTopLeftRadius: 16,
                    borderTopRightRadius: 16,
                },
                title: {
                    margin: 0,
                    fontSize: 20,
                    lineHeight: '28px',
                    fontWeight: 600,
                    color: 'var(--color-text-text-primary,var(--app-text))',
                },
                close: {
                    width: 24,
                    height: 24,
                    color: 'var(--color-icon-icon-secondary,var(--color-text-text-secondary,var(--app-text-muted)))',
                },
                body: { padding: 0 },
            }}
        >
            <div className="px-6 pb-6 pt-5">
                <p className="m-0 max-w-full break-words text-[14px] font-normal leading-[22px] text-[var(--color-text-text-primary,var(--app-text))]">
                    {targetName ? `确定删除「${targetName}」吗？` : ''}
                </p>
            </div>
            <GateModal.Footer className="flex w-full shrink-0 items-start justify-center gap-4 rounded-b-2xl bg-[var(--color-layer-1,var(--app-surface))] px-6 pb-6 pt-0">
                <GateButton type="secondary" size="md" h={40} radius={99} fullWidth className="!min-w-0 !flex-1 !basis-0 !px-5" disabled={pending} onClick={onCancel}>
                    取消
                </GateButton>
                <GateButton type="primary" size="md" h={40} radius={99} fullWidth className="!min-w-0 !flex-1 !basis-0 !px-5" loading={pending} onClick={onConfirm}>
                    删除
                </GateButton>
            </GateModal.Footer>
        </GateModal>
    );
}
