import { SearchMultiSelect, SelectItemCheckIcon } from '@gate/gate-ui';
import type { AgentSkillOptionDTO } from '@/api/agentApi';
import { selectWorkflowSkillBindings } from './workflowConfiguration';
import type { WorkflowSkillBinding } from './workflowTypes';

interface WorkflowSkillsSelectProps {
    label: string;
    bindings: WorkflowSkillBinding[];
    options: AgentSkillOptionDTO[];
    readOnly?: boolean;
    loading?: boolean;
    error?: boolean;
    onChange: (bindings: WorkflowSkillBinding[]) => void;
}

export function WorkflowSkillsSelect({ label, bindings, options, loading, error, readOnly, onChange }: WorkflowSkillsSelectProps) {
    const choices = new Map(options.map((skill) => [skill.id, {
        value: skill.id,
        label: skill.displayName?.trim() || skill.name || skill.skillKey || skill.id,
        technicalName: skill.name,
        skillKey: skill.skillKey,
    }]));
    bindings.forEach(({ skillId }) => {
        if (!choices.has(skillId)) choices.set(skillId, { value: skillId, label: 'Skill 名称不可用', technicalName: '', skillKey: '' });
    });
    return <div className="workflow-field workflow-skills-field">
        <div className="workflow-capability-heading"><strong>Skills</strong><span>已选 {bindings.length} 项</span></div>
        <SearchMultiSelect
            aria-label={label}
            className="workflow-skills-select"
            size="sm"
            title={bindings.map(({ skillId }) => choices.get(skillId)?.label).join('、') || undefined}
            value={bindings.map(({ skillId }) => skillId)}
            data={[...choices.values()]}
            onChange={(skillIds: string[]) => onChange(selectWorkflowSkillBindings(bindings, skillIds))}
            enablePill isShowClearButton withSearchBox
            searchPlaceholder="搜索 Skill 名称"
            placeholder={loading ? '正在加载 Skills…' : error ? 'Skills 加载失败' : '选择 Skills'}
            disabled={readOnly || loading || error}
            filter={(search, option) => {
                const value = typeof option === 'string' ? option : option.value;
                const skill = choices.get(value);
                return `${skill?.label || ''} ${skill?.technicalName || ''} ${skill?.skillKey || ''}`.toLocaleLowerCase().includes(search.trim().toLocaleLowerCase());
            }}
            renderOption={({ option, checked }) => {
                const value = typeof option === 'string' ? option : option.value;
                const skill = choices.get(value);
                return <span className="flex min-w-0 flex-1 items-center gap-2 py-1">
                    <span className="flex min-w-0 flex-1 flex-col">
                        <span className="truncate font-medium" title={skill?.label}>{skill?.label}</span>
                        {skill?.technicalName && skill.technicalName !== skill.label ? <span className="truncate text-xs font-normal leading-4 text-[var(--color-text-text-secondary)]">{skill.technicalName}</span> : null}
                    </span>
                    <SelectItemCheckIcon checked={Boolean(checked)} className="shrink-0" />
                </span>;
            }}
        />
    </div>;
}
