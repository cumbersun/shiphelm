import {
    resolveSlashScope,
    SLASH_SCOPE_OPTIONS,
    type CommandSearchScope,
    type ScopedSearchState,
    type SlashScopeResolution,
} from './commandPaletteModel';

export type CommandModeCommandId =
    | 'copy_current_link'
    | 'copy_current_object_link'
    | 'copy_current_number'
    | 'copy_current_title'
    | 'copy_current_reference'
    | 'toggle_current_favorite'
    | 'open_current_object'
    | 'create_requirement'
    | 'create_bug'
    | 'copy_link'
    | 'copy_number'
    | 'copy_title'
    | 'copy_reference'
    | 'toggle_favorite'
    | 'open_target'
    | 'open_target_new_tab'
    | 'my_tasks'
    | 'my_bugs'
    | 'my_requirements'
    | 'switch_space';

export type CommandModeGroup = 'scope' | 'current' | 'create' | 'object' | 'query' | 'workspace';
export type CommandModeStep = 'immediate' | 'target' | 'space';

export interface CommandModeDefinition {
    id: CommandModeCommandId;
    title: string;
    description: string;
    aliases: string[];
    group: CommandModeGroup;
    step: CommandModeStep;
}

export interface SlashScopeDefinition {
    kind: 'scope';
    id: `scope:${CommandSearchScope}`;
    scope: CommandSearchScope;
    title: string;
    description: string;
    aliases: string[];
    group: 'scope';
    step: 'immediate';
    disabledReason?: undefined;
}

export type UnifiedSlashOption<T extends CommandModeDefinition = CommandModeDefinition> =
    | SlashScopeDefinition
    | (T & { kind: 'command' });

export const COMMAND_MODE_GROUP_LABELS: Record<CommandModeGroup, string> = {
    scope: '搜索范围',
    current: '当前页面',
    create: '创建',
    object: '对象操作',
    query: '查询',
    workspace: '空间与导航',
};

export const COMMAND_MODE_DEFINITIONS: CommandModeDefinition[] = [
    {
        id: 'copy_current_link',
        title: '复制当前页面链接',
        description: '复制当前页面的内部链接',
        aliases: ['复制链接', '拷贝当前链接', '分享当前页面'],
        group: 'current',
        step: 'immediate',
    },
    {
        id: 'copy_current_object_link',
        title: '复制当前对象链接',
        description: '复制当前打开的需求、任务、BUG、项目或视图链接',
        aliases: ['复制当前详情链接', '当前对象链接'],
        group: 'current',
        step: 'immediate',
    },
    {
        id: 'copy_current_number',
        title: '复制当前对象编号',
        description: '复制当前打开对象的业务编号',
        aliases: ['复制当前编号', '当前编号'],
        group: 'current',
        step: 'immediate',
    },
    {
        id: 'copy_current_title',
        title: '复制当前对象标题',
        description: '复制当前打开对象的完整标题',
        aliases: ['复制当前标题', '当前标题'],
        group: 'current',
        step: 'immediate',
    },
    {
        id: 'copy_current_reference',
        title: '复制当前对象引用',
        description: '复制当前对象的编号与标题，便于引用',
        aliases: ['复制当前引用', '当前对象引用'],
        group: 'current',
        step: 'immediate',
    },
    {
        id: 'toggle_current_favorite',
        title: '收藏或取消收藏当前对象',
        description: '切换当前打开对象的收藏状态',
        aliases: ['收藏当前对象', '取消收藏当前对象'],
        group: 'current',
        step: 'immediate',
    },
    {
        id: 'open_current_object',
        title: '打开当前对象',
        description: '从抽屉进入当前对象的完整详情页',
        aliases: ['进入当前详情', '打开当前详情'],
        group: 'current',
        step: 'immediate',
    },
    {
        id: 'create_requirement',
        title: '新建需求',
        description: '在当前空间打开需求创建表单',
        aliases: ['创建需求', '新增需求'],
        group: 'create',
        step: 'immediate',
    },
    {
        id: 'create_bug',
        title: '新建 BUG',
        description: '在当前空间打开 BUG 创建表单',
        aliases: ['创建bug', '新增bug', '新建缺陷'],
        group: 'create',
        step: 'immediate',
    },
    {
        id: 'copy_link',
        title: '复制对象链接',
        description: '搜索对象并复制内部链接',
        aliases: ['复制链接', '拷贝链接', '分享链接'],
        group: 'object',
        step: 'target',
    },
    {
        id: 'copy_number',
        title: '复制编号',
        description: '搜索需求、BUG或项目并复制编号',
        aliases: ['拷贝编号', '复制id', '复制 ID'],
        group: 'object',
        step: 'target',
    },
    {
        id: 'copy_title',
        title: '复制标题',
        description: '搜索对象并复制完整标题',
        aliases: ['拷贝标题', '复制名称'],
        group: 'object',
        step: 'target',
    },
    {
        id: 'copy_reference',
        title: '复制编号和标题',
        description: '例如：REQ-1024 支付链路重构',
        aliases: ['复制引用', '拷贝编号和标题'],
        group: 'object',
        step: 'target',
    },
    {
        id: 'toggle_favorite',
        title: '收藏或取消收藏',
        description: '搜索对象并切换收藏状态',
        aliases: ['收藏对象', '取消收藏'],
        group: 'object',
        step: 'target',
    },
    {
        id: 'open_target',
        title: '打开对象',
        description: '搜索并在当前窗口打开对象或页面',
        aliases: ['打开页面', '跳转对象'],
        group: 'object',
        step: 'target',
    },
    {
        id: 'open_target_new_tab',
        title: '在新标签页打开',
        description: '搜索并在新的浏览器标签页打开',
        aliases: ['新窗口打开', '新标签打开'],
        group: 'object',
        step: 'target',
    },
    {
        id: 'my_tasks',
        title: '我的任务',
        description: '当前空间由我负责的待处理和处理中任务',
        aliases: ['我负责的任务', '未完成任务'],
        group: 'query',
        step: 'immediate',
    },
    {
        id: 'my_bugs',
        title: '我负责的 BUG',
        description: '当前空间由我负责且仍需处理的 BUG',
        aliases: ['我的bug', '我的缺陷'],
        group: 'query',
        step: 'immediate',
    },
    {
        id: 'my_requirements',
        title: '我参与的需求',
        description: '查看当前空间中我参与的需求',
        aliases: ['我的需求', '我负责的需求'],
        group: 'query',
        step: 'immediate',
    },
    {
        id: 'switch_space',
        title: '切换空间',
        description: '切换当前工作空间，不进行跨空间搜索',
        aliases: ['选择空间', '更换空间'],
        group: 'workspace',
        step: 'space',
    },
];

export function resolveUnifiedSlashInput(rawValue: string): { query: string } | null {
    const leadingTrimmed = rawValue.trimStart();
    if (!leadingTrimmed.startsWith('/')) return null;
    return { query: leadingTrimmed.slice(1).trimStart() };
}

export function resolveUnifiedScopeInput(rawValue: string): SlashScopeResolution | null {
    const leadingTrimmed = rawValue.trimStart();
    if (!leadingTrimmed) return null;
    return resolveSlashScope(leadingTrimmed.startsWith('/') ? leadingTrimmed : `/${leadingTrimmed}`);
}

export function buildUnifiedSlashOptions<T extends CommandModeDefinition>(
    commands: T[],
): UnifiedSlashOption<T>[] {
    const scopes: SlashScopeDefinition[] = SLASH_SCOPE_OPTIONS.map((option) => ({
        kind: 'scope',
        id: `scope:${option.scope}`,
        scope: option.scope,
        title: option.label,
        description: `仅搜索当前空间的${option.label}`,
        aliases: [option.label, ...option.aliases.map((alias) => alias.replace(/^\//, ''))],
        group: 'scope',
        step: 'immediate',
    }));
    return [...scopes, ...commands.map((command) => ({ ...command, kind: 'command' as const }))];
}

export function filterUnifiedSlashOptions<T extends UnifiedSlashOption>(
    commands: T[],
    rawQuery: string,
): T[] {
    const query = rawQuery.trim().toLocaleLowerCase();
    if (!query) return commands;
    return commands
        .flatMap((command, index) => {
            const title = command.title.toLocaleLowerCase();
            const aliases = command.aliases.map((alias) => alias.toLocaleLowerCase());
            if (![title, command.description.toLocaleLowerCase(), ...aliases].some((value) => value.includes(query))) return [];
            let score = 100;
            if (title === query) score = 1_000;
            else if (aliases.includes(query)) score = 900;
            else if (title.startsWith(query)) score = 700;
            return [{ command, score, index }];
        })
        .sort((left, right) => right.score - left.score || left.index - right.index)
        .map(({ command }) => command);
}

export function buildCommandPreset(
    commandId: CommandModeCommandId,
    userId?: string | null,
): ScopedSearchState | null {
    if (!userId) return null;
    const common = { keyword: '', priorities: [], personId: userId, personName: '我' };
    switch (commandId) {
        case 'my_tasks':
            return { ...common, scope: 'task', statuses: ['pending', 'in_progress'] };
        case 'my_bugs':
            return { ...common, scope: 'bug', statuses: ['new', 'handling', 'reopened'] };
        case 'my_requirements':
            return { ...common, scope: 'requirement', statuses: [] };
        default:
            return null;
    }
}

export function filterCommandModeSpaces<T extends { id: string; name: string }>(spaces: T[], rawQuery: string): T[] {
    const query = rawQuery.trim().toLocaleLowerCase();
    if (!query) return spaces;
    return spaces.filter((space) => [space.id, space.name].some((value) => value.toLocaleLowerCase().includes(query)));
}
