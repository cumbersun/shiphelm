import { useState, type ReactNode } from 'react';
import { Select as GateSelect, Tooltip as GateTooltip } from '@gate/gate-ui';
import { getErrorMessage } from '@/utils/errorToast';
import {
    useRequirementTypeSwitchPreview,
    type RequirementSwitchType,
} from '@/api/requirementApi';
import { RequirementTypeIcon } from '@/components/RequirementTypeIcon';
import { PropertySelectOption } from '@/ui/PropertySelectOption';
import type { Requirement } from '@/types/requirementWorkflow';
import type { SsoUser } from '@/store/useCurrentUserStore';
import {
    SIDEBAR_FIELD_LEADING_CLASS,
    SIDEBAR_SELECT_OPTION_CLASS,
    SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS,
    SidebarFieldEditor,
    SidebarFieldSelectSlot,
    SidebarFieldTrigger,
    sidebarFieldValueTextClass,
} from './requirementDetailSidebarRowLayout';
import { REQUIREMENT_SWITCH_TYPE_LABELS, RequirementTypeSwitchDialog, canSwitchRequirementType } from './RequirementTypeSwitchDialog';

const SIDEBAR_FLAT_SELECT_DROPDOWN_PROPS = {
    popoverWidth: 160,
    dropdownPosition: 'bottom-start' as const,
};

const TYPE_OPTIONS: Array<{ value: RequirementSwitchType; label: string }> = [
    { value: 'PRODUCT', label: REQUIREMENT_SWITCH_TYPE_LABELS.PRODUCT },
    { value: 'QUICK_OPT', label: REQUIREMENT_SWITCH_TYPE_LABELS.QUICK_OPT },
];

function unsupportedTemplateMessage(error: unknown): string | null {
    const message = getErrorMessage(error, '');
    return message.includes('不支持切换类型') ? message : null;
}

/**
 * 侧栏「类型」字段：可切换时点击展开下拉（常规需求 / 快速优化），
 * 选择另一个类型后先弹极简确认框，确认后才发起切换请求。
 */
export function RequirementTypeSwitchField({
    requirement,
    currentUser,
    editable,
    modalZIndex,
}: {
    requirement: Requirement;
    currentUser: SsoUser | null | undefined;
    editable: boolean;
    modalZIndex?: number;
}) {
    const requirementId = requirement.id;
    const allowed = editable && canSwitchRequirementType(requirement, currentUser);
    const [activated, setActivated] = useState(false);
    // 详情页打开且允许切换时即请求预览。点击只消费这次结果，不另起一次阻塞请求。
    const previewQuery = useRequirementTypeSwitchPreview(requirementId, allowed);
    // 切换可能同时完成需求。只读时使用详情快照，避免旧预览覆盖已保存的类型。
    const currentType = allowed ? previewQuery.data?.currentType : undefined;

    const [pendingTarget, setPendingTarget] = useState<RequirementSwitchType | null>(null);
    const [typeBubble, setTypeBubble] = useState<string | null>(null);

    const snapshotLabel = requirement.templateName || '需求模板';
    const currentLabel = currentType ? REQUIREMENT_SWITCH_TYPE_LABELS[currentType] : snapshotLabel;

    const handleTypeFocus = () => {
        if (!allowed || (currentType && !previewQuery.isError)) {
            setTypeBubble(null);
            return;
        }
        if (previewQuery.isError) {
            setTypeBubble(unsupportedTemplateMessage(previewQuery.error));
            return;
        }
        void previewQuery.refetch({ cancelRefetch: false }).then((result) => {
            setTypeBubble(result.isError ? unsupportedTemplateMessage(result.error) : null);
        });
    };

    const startEdit = () => {
        if (!allowed) return;
        // 点开下拉就刷新版本号，不等待返回；确认时若仍在请求中再等待。
        const refresh = previewQuery.refetch({ cancelRefetch: false });
        if (previewQuery.data?.currentType) {
            setTypeBubble(null);
            setActivated(true);
            return;
        }
        void refresh.then((result) => {
            if (result.data?.currentType && !result.isError) {
                setTypeBubble(null);
                setActivated(true);
            }
        });
    };

    let fieldNode: ReactNode;
    if (activated && currentType) {
        fieldNode = (
            <SidebarFieldEditor label="类型">
                <SidebarFieldSelectSlot
                    leading={<span className={SIDEBAR_FIELD_LEADING_CLASS}><RequirementTypeIcon type={currentType} name={requirement.templateName} /></span>}
                    label={REQUIREMENT_SWITCH_TYPE_LABELS[currentType]}
                >
                    <GateSelect
                        {...SIDEBAR_FLAT_SELECT_DROPDOWN_PROPS}
                        size="xs"
                        h={24}
                        value={currentType}
                        data={TYPE_OPTIONS}
                        renderOption={({ option, checked }) => {
                            const type = typeof option === 'string' ? option : option.value;
                            const label = typeof option === 'string' ? option : option.label;
                            return <PropertySelectOption checked={checked}><span className="flex min-w-0 items-center gap-2"><RequirementTypeIcon type={type} /><span>{label}</span></span></PropertySelectOption>;
                        }}
                        allowDeselect={false}
                        noDefaultIcon
                        defaultDropdownOpened
                        withinPortal
                        zIndex={modalZIndex ?? 1300}
                        className="h-full w-full"
                        classNames={{
                            input: SIDEBAR_SELECT_TRANSPARENT_INPUT_CLASS,
                            section: '!hidden',
                            option: SIDEBAR_SELECT_OPTION_CLASS,
                        }}
                        onChange={(value: string | null) => {
                            if (value === 'PRODUCT' || value === 'QUICK_OPT') {
                                if (value !== currentType) setPendingTarget(value);
                            }
                            setActivated(false);
                        }}
                        onDropdownClose={() => setActivated(false)}
                    />
                </SidebarFieldSelectSlot>
            </SidebarFieldEditor>
        );
    } else {
        fieldNode = (
            <GateTooltip
                label={typeBubble}
                opened={Boolean(typeBubble)}
                withArrow
                position="top"
                withinPortal
                zIndex={(modalZIndex ?? 1300) + 10}
                events={{ hover: false, focus: false, touch: false }}
                styles={{ tooltip: { opacity: 0.8 } }}
            >
                <span
                    className="block w-full"
                    onMouseEnter={handleTypeFocus}
                    onMouseLeave={() => setTypeBubble(null)}
                >
                    <SidebarFieldTrigger
                        label="类型"
                        readOnly={!allowed}
                        aria-label={allowed ? '切换需求类型' : undefined}
                        onClick={startEdit}
                        onFocus={handleTypeFocus}
                        onBlur={() => setTypeBubble(null)}
                    >
                        <span className={SIDEBAR_FIELD_LEADING_CLASS}><RequirementTypeIcon type={currentType} name={requirement.templateName} /></span>
                        <span className={sidebarFieldValueTextClass(!currentType && !requirement.templateName)}>{currentLabel}</span>
                    </SidebarFieldTrigger>
                </span>
            </GateTooltip>
        );
    }

    return (
        <>
            {fieldNode}
            {pendingTarget ? (
                <RequirementTypeSwitchDialog
                    requirementId={requirementId}
                    targetType={pendingTarget}
                    open
                    onOpenChange={(open) => {
                        if (!open) setPendingTarget(null);
                    }}
                    zIndex={modalZIndex}
                />
            ) : null}
        </>
    );
}
