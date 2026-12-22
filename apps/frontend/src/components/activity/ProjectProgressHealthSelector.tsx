import { useProjectEnumsQuery } from '@/api/projectEnumApi';
import { toProjectEnumSelectOptions } from '@/views/project-space/project-manage/projectEnumModel';
import { ProjectHealthIcon } from '@/views/project-space/project-manage/detail/sidebar/projectHealthIcons';
import { PopupMenu } from '@/ui';

export function ProjectProgressHealthSelector({
    value,
    onChange,
}: {
    value?: string;
    onChange: (value: string) => void;
}) {
    const { data: projectEnums } = useProjectEnumsQuery();
    const healthOptions = toProjectEnumSelectOptions(projectEnums?.healthStatus);
    const selectedHealth = healthOptions.find((option) => option.value === value) ?? healthOptions[0];

    return (
        <PopupMenu>
            <PopupMenu.Trigger>
                <button
                    type="button"
                    className="flex h-8 items-center gap-1.5 self-start rounded-[4px] border-0 bg-transparent px-0 text-[14px] text-[var(--color-text-text-secondary,var(--app-text-muted))]"
                >
                    <span>健康度：</span>
                    <ProjectHealthIcon value={selectedHealth?.value} />
                    <span className="font-medium text-[var(--color-text-text-primary,var(--app-text))]">
                        {selectedHealth?.label ?? '请选择'}
                    </span>
                </button>
            </PopupMenu.Trigger>
            <PopupMenu.Content
                side="top"
                size="sm"
                menu={healthOptions.map((option) => ({
                    key: option.value,
                    label: (
                        <span className="flex items-center gap-2">
                            <ProjectHealthIcon value={option.value} />
                            {option.label}
                        </span>
                    ),
                    onClick: () => onChange(option.value),
                }))}
            />
        </PopupMenu>
    );
}
