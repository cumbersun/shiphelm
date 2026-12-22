import { REQUIREMENT_STATUS_MAP } from '@/views/requirement-lifecycle/constants';
import type { TagStatusTone } from '@/ui/Tag';

export function resolveFeedbackRequirementStatus(raw: string, display?: string): { label: string; tone: TagStatusTone } {
    const value = raw.trim().toLowerCase();
    const status = value === 'done' || value === 'completed' ? 'completed' : value === 'terminated' ? 'terminated' : 'in_progress';
    return { label: display?.trim() || REQUIREMENT_STATUS_MAP[status].label, tone: status === 'in_progress' ? 'success' : 'muted' };
}
