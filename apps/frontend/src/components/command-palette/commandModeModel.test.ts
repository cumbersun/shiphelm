import { describe, expect, it } from 'vitest';
import {
    buildCommandPreset,
    buildUnifiedSlashOptions,
    COMMAND_MODE_DEFINITIONS,
    filterUnifiedSlashOptions,
    filterCommandModeSpaces,
    resolveUnifiedScopeInput,
    resolveUnifiedSlashInput,
} from './commandModeModel';

describe('commandModeModel', () => {
    it('uses / as the only action entry and no longer treats > as a command prefix', () => {
        expect(resolveUnifiedSlashInput('/')).toEqual({ query: '' });
        expect(resolveUnifiedSlashInput('  / 复制')).toEqual({ query: '复制' });
        expect(resolveUnifiedSlashInput('>复制')).toBeNull();
        expect(resolveUnifiedSlashInput('需求 / 复制')).toBeNull();
    });

    it('resolves reserved scope words after the unified menu has opened', () => {
        expect(resolveUnifiedScopeInput('需求 支付')).toMatchObject({ scope: 'requirement', keyword: '支付' });
        expect(resolveUnifiedScopeInput('BUG 登录')).toMatchObject({ scope: 'bug', keyword: '登录' });
        expect(resolveUnifiedScopeInput('新建需求')).toBeNull();
    });

    it('merges search scopes and P0 commands into one option interface', () => {
        const options = buildUnifiedSlashOptions(COMMAND_MODE_DEFINITIONS);
        expect(options.slice(0, 6).map((option) => option.id)).toEqual([
            'scope:requirement', 'scope:task', 'scope:bug', 'scope:project', 'scope:query_view', 'scope:resource_calendar_view',
        ]);
        expect(options.slice(0, 6).map((option) => option.title)).toEqual([
            '需求', '任务', 'BUG', '项目', '查询视图', '资源日历',
        ]);
        expect(options.slice(0, 6).every((option) => option.kind === 'scope')).toBe(true);
        expect(COMMAND_MODE_DEFINITIONS.map((command) => command.id)).toEqual(expect.arrayContaining([
            'copy_current_link',
            'copy_current_object_link',
            'copy_current_number',
            'copy_current_title',
            'copy_current_reference',
            'toggle_current_favorite',
            'open_current_object',
            'create_requirement',
            'create_bug',
            'copy_link',
            'copy_number',
            'copy_title',
            'copy_reference',
            'toggle_favorite',
            'open_target',
            'open_target_new_tab',
            'my_tasks',
            'my_bugs',
            'my_requirements',
            'switch_space',
        ]));
        expect(COMMAND_MODE_DEFINITIONS.find((command) => command.id === 'copy_link')?.step).toBe('target');
        expect(COMMAND_MODE_DEFINITIONS.find((command) => command.id === 'switch_space')?.step).toBe('space');
        expect(COMMAND_MODE_DEFINITIONS.find((command) => command.id === 'create_requirement')?.step).toBe('immediate');
    });

    it('matches command titles and aliases and prioritizes exact matches', () => {
        const options = buildUnifiedSlashOptions(COMMAND_MODE_DEFINITIONS);
        const copyCommands = filterUnifiedSlashOptions(options, '拷贝');
        expect(copyCommands.map((command) => command.id)).toEqual(expect.arrayContaining(['copy_link', 'copy_number']));

        const exact = filterUnifiedSlashOptions(options, '新建 BUG');
        expect(exact[0]?.id).toBe('create_bug');

        const scope = filterUnifiedSlashOptions(options, '需求');
        expect(scope[0]?.id).toBe('scope:requirement');
    });

    it('builds current-user scoped presets without inventing a keyword', () => {
        expect(buildCommandPreset('my_tasks', 'user-1')).toEqual({
            scope: 'task',
            keyword: '',
            statuses: ['pending', 'in_progress'],
            priorities: [],
            personId: 'user-1',
            personName: '我',
        });
        expect(buildCommandPreset('my_bugs', 'user-1')).toMatchObject({
            scope: 'bug',
            statuses: ['new', 'handling', 'reopened'],
            personId: 'user-1',
        });
        expect(buildCommandPreset('my_requirements', 'user-1')).toMatchObject({
            scope: 'requirement',
            statuses: [],
            personId: 'user-1',
        });
        expect(buildCommandPreset('copy_link', 'user-1')).toBeNull();
        expect(buildCommandPreset('my_tasks')).toBeNull();
    });

    it('filters switch-space candidates by name and id', () => {
        const spaces = [
            { id: 'space-trade', name: '交易平台' },
            { id: 'space-risk', name: '风控平台' },
        ];
        expect(filterCommandModeSpaces(spaces, '交易')).toEqual([spaces[0]]);
        expect(filterCommandModeSpaces(spaces, 'risk')).toEqual([spaces[1]]);
        expect(filterCommandModeSpaces(spaces, '')).toEqual(spaces);
    });
});
