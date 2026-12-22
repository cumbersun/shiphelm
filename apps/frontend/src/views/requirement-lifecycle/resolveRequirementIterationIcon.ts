import dayjs, { type ConfigType } from 'dayjs';

export type RequirementIterationIconState = 'upcoming' | 'current' | 'passed' | 'none';

function parseIterationDay(value?: string) {
    const text = value?.trim();
    if (!text) return null;
    const parsed = dayjs(text);
    return parsed.isValid() ? parsed.startOf('day') : null;
}

export function resolveRequirementIterationIconState(input: {
    enabled?: boolean;
    startDate?: string;
    endDate?: string;
    now?: ConfigType;
}): RequirementIterationIconState {
    if (input.enabled === false) return 'none';
    const start = parseIterationDay(input.startDate);
    const end = parseIterationDay(input.endDate);
    if (!start || !end) return 'none';
    const today = dayjs(input.now).startOf('day');
    if (today.isAfter(end, 'day')) return 'passed';
    if (today.isBefore(start, 'day')) return 'upcoming';
    return 'current';
}
