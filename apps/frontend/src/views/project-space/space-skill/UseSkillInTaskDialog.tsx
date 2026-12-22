import type { SkillWithCardsItem } from '@/api/spaceSkillApi';
import type { WorkItem } from '@/api/workbenchApi';
import { UseInTaskDialog } from '@/views/requirement-lifecycle/UseInTaskDialog';

interface UseSkillInTaskDialogProps {
    open: boolean;
    skill: SkillWithCardsItem | null;
    onOpenChange: (open: boolean) => void;
    onEnterTask: (task: WorkItem, skill: SkillWithCardsItem) => void;
}

export function UseSkillInTaskDialog({ open, skill, onOpenChange, onEnterTask }: UseSkillInTaskDialogProps) {
    return (
        <UseInTaskDialog
            open={open && Boolean(skill)}
            capabilityName={skill?.displayName || skill?.name || 'Skill'}
            description="能力会被预选到任务中，但不会自动开始执行。"
            onOpenChange={onOpenChange}
            onEnterTask={(task) => { if (skill) onEnterTask(task, skill); }}
        />
    );
}
