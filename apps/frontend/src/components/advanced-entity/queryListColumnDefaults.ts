import { queryViewColumnMatches, type QueryViewSchemaColumn } from './queryViewPageModel';

export function resolveProjectColumnPresetKey(column: QueryViewSchemaColumn) {
    const candidates: Array<[string, string[]]> = [
        ['name', ['name', 'title', 'project_name', 'project_title']],
        ['status', ['status', 'project_status']],
        ['healthStatus', ['health_status', 'healthStatus']],
        ['projectLevel', ['project_level', 'projectLevel']],
        ['projectType', ['project_type', 'projectType']],
        ['initiatorBusiness', ['initiator_business', 'initiating_business', 'business', 'business_id']],
        ['leadBusiness', ['lead_business', 'lead_business_id', 'leadBusiness']],
        ['collaborationBusiness', ['collaboration_business', 'collaboration_business_ids', 'business_ids']],
        ['PMO', ['pmo', 'PMO']],
        ['PDO', ['pdo', 'PDO']],
        ['TO', ['to', 'TO']],
        ['QCO', ['qco', 'QCO']],
        ['requirementCount', ['requirement_count', 'requirementCount']],
        ['approvalDate', ['approval_date', 'approvalDate']],
        ['benefitAchievement', ['benefit_achievement', 'benefitAchievement']],
    ];
    return candidates.find(([, aliases]) => queryViewColumnMatches(column, aliases))?.[0];
}

export function resolveBugColumnPresetKey(column: QueryViewSchemaColumn) {
    const candidates: Array<[string, string[]]> = [
        ['bugNo', ['bug_no', 'bugNo', 'bug_seq', 'number']],
        ['title', ['title', 'name', 'bug_title']],
        ['severity', ['severity']],
        ['status', ['status', 'bug_status']],
        ['assigneeName', ['assignee', 'assignees', 'assignee_name', 'assignee_user']],
        ['requirementNo', ['requirement_no', 'requirementNo', 'requirement']],
        ['clientType', ['client_type', 'clientType']],
        ['note', ['note', 'root_cause', 'note_field']],
        ['updatedAt', ['updated_at', 'updatedAt']],
    ];
    return candidates.find(([, aliases]) => queryViewColumnMatches(column, aliases))?.[0];
}

export const PROJECT_DEFAULT_VISIBLE_PRESET_KEYS = [
    'name',
    'projectType',
    'healthStatus',
    'projectLevel',
    'status',
    'leadBusiness',
    'PMO',
    'requirementCount',
    'approvalDate',
] as const;
export const REQUIREMENT_DEFAULT_VISIBLE_COLUMN_KEYS = ['title', 'statusText', 'workflow_template', 'priority', 'projectName', 'PD', 'PM', 'updatedAt'] as const;
export const BUG_DEFAULT_VISIBLE_PRESET_KEYS = ['bugNo', 'title', 'requirementNo', 'status', 'severity', 'clientType', 'assigneeName', 'updatedAt'];

/** 新建视图沿用业务列表默认列；已保存视图不受影响。 */
export function defaultQueryViewColumnKeys(entity: string, columns: QueryViewSchemaColumn[]): string[] {
    let defaults: readonly string[];
    let resolve: (column: QueryViewSchemaColumn) => string | undefined;
    if (entity === 'project') {
        defaults = PROJECT_DEFAULT_VISIBLE_PRESET_KEYS;
        resolve = resolveProjectColumnPresetKey;
    } else if (entity === 'bug') {
        defaults = BUG_DEFAULT_VISIBLE_PRESET_KEYS;
        resolve = resolveBugColumnPresetKey;
    } else if (entity === 'requirement') {
        defaults = [...REQUIREMENT_DEFAULT_VISIBLE_COLUMN_KEYS];
        defaults = [...defaults.slice(0, 4), 'info_review_complexity', ...defaults.slice(4)];
        const aliases: Record<string, string[]> = {
            title: ['title', 'name', 'requirement_title'], statusText: ['current_visible_node', 'status_text', 'statusText'],
            projectName: ['project', 'project_name', 'projectName'], PD: ['pd'], PM: ['pmo', 'pm'],
            updatedAt: ['updated_at', 'updatedAt'],
        };
        resolve = column => defaults.find(key => queryViewColumnMatches(column, aliases[key] ?? [key]));
    } else {
        return columns.map(column => column.key);
    }
    return defaults.flatMap(key => columns.filter(column => resolve(column) === key).map(column => column.key));
}
