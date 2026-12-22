import { CascaderSelect } from '@/ui/CascaderSelect';

import type { WorkflowBusinessLineOption } from './workflowApi';

interface WorkflowBusinessLineCascaderProps {
    options: WorkflowBusinessLineOption[];
    value: string;
    onChange: (businessLineId: string) => void;
    disabled?: boolean;
    placeholder?: string;
    size?: 'sm' | 'md';
}

export function WorkflowBusinessLineCascader({ options, value, onChange, disabled, placeholder = '请选择业务线', size }: WorkflowBusinessLineCascaderProps) {
    const selectedParent = options.find((option) => option.id === value || option.children?.some((child) => child.id === value));
    const selectedPath = selectedParent ? selectedParent.id === value ? [value] : [selectedParent.id, value] : [];

    return <CascaderSelect
        options={options.map((option) => ({
            value: option.id,
            label: option.name,
            children: option.children?.map((child) => ({ value: child.id, label: child.name })),
        }))}
        value={selectedPath}
        onChange={(path) => onChange(path[path.length - 1] ?? '')}
        changeOnSelect
        searchable
        searchPlaceholder="搜索业务线"
        disabled={disabled}
        placeholder={placeholder}
        maxWidth={360}
        className="workflow-business-line-cascader"
        selectProps={{ 'aria-label': '业务线', size }}
        data-testid="workflow-business-line"
    />;
}
