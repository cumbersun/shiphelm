import {
    RelatedRequirementsSidebarField,
    type RelatedRequirementSelectionItem,
} from '@/views/requirement-lifecycle/RelatedRequirementsSidebarField';

/**
 * 关联需求（单选）接成 antd Form 的 value / onChange，供 FeedbackFormItem 直接包裹：
 * 与需求 / BUG 管理同一控件（按可见范围搜索、展示标题），行内标签隐藏、浮层贴合字段。
 */
export function CaseRequirementPicker({
    value,
    onChange,
}: {
    value?: RelatedRequirementSelectionItem[];
    onChange?: (items: RelatedRequirementSelectionItem[]) => void;
}) {
    return (
        <RelatedRequirementsSidebarField
            selectedRequirements={value ?? []}
            multiple={false}
            hideLabel
            fitDropdownToField
            onChangeItems={onChange}
        />
    );
}
