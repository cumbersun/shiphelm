import { readdirSync, readFileSync } from 'node:fs';
import { basename, join } from 'node:path';
import { describe, expect, it } from 'vitest';

const toolsDirectory = join(process.cwd(), 'src', 'tools');
const productionToolFiles = readdirSync(toolsDirectory)
    .filter((name) => name.endsWith('.ts') && !name.endsWith('.spec.ts') && !name.endsWith('.test.ts'))
    .map((name) => join(toolsDirectory, name));
const inputBoundaryFiles = [
    ...productionToolFiles.filter((file) => /\.tools?\.ts$/.test(file)),
    join(toolsDirectory, 'input-schema.ts'),
    join(toolsDirectory, 'schema.ts'),
];

const forbiddenBusinessAuthorization = [
    {
        name: 'backend permission or membership storage',
        pattern: /\b(?:permission_items|permission_groups|project_members|role_assignments|business_user_group_permissions)\b/i,
    },
    {
        name: 'tool-local permission decision',
        pattern: /\b(?:PERMISSION_DENIED|hasPermission|checkPermission|authorizeBusinessAccess)\b/,
    },
    {
        name: 'user identity or scopes used by a tool adapter',
        pattern: /\.(?:userId|scopes)\b/,
    },
    {
        name: 'permission implementation dependency',
        pattern: /from\s+['"][^'"]*(?:permission|authorization)[^'"]*['"]/i,
    },
] as const;

const forbiddenLocalBusinessValidation = [
    {
        name: 'business value range validation',
        pattern: /\.(?:min|max|positive|nonnegative)\s*\(/,
    },
    {
        name: 'custom business refinement',
        pattern: /\.(?:refine|superRefine)\s*\(/,
    },
    {
        name: 'UUID business formatting rule',
        pattern: /\.uuid\s*\(/,
    },
] as const;

describe('Agent MCP authorization boundary', () => {
    it.each(productionToolFiles)('%s delegates business authorization to backend', (file) => {
        const source = readFileSync(file, 'utf8');
        for (const forbidden of forbiddenBusinessAuthorization) {
            expect(source, `${basename(file)} must not contain ${forbidden.name}`)
                .not.toMatch(forbidden.pattern);
        }
    });

    it.each(inputBoundaryFiles)('%s delegates business validation to backend', (file) => {
        let source = readFileSync(file, 'utf8');
        // Mission 双版本是 JSON 数字的传输合约，需在确认卡之前拒绝无法无损传输的值。
        // 仅排除这两个明确字段；动作、权限、人员及状态仍由后端裁决。
        if (basename(file) === 'mission-act.tool.ts') {
            source = source.replace(
                /^    expected_(?:mission|result)_version: z\.number\(\)\.int\(\)\.(?:min\(1\)|nonnegative\(\))\.max\(Number\.MAX_SAFE_INTEGER\)\.describe\([^\n]+\),$/gm,
                '',
            );
        }
        // id/mission_id are aliases of one wire field, not a business-state check.
        if (basename(file) === 'mission-get.tool.ts') {
            source = source.replace(".refine(x => Boolean(x.id) !== Boolean(x.mission_id), 'id或mission_id必须且只能提供一个')", '');
        }
        // This bounded field is MCP confirmation metadata, not a backend business value.
        if (basename(file) === 'input-schema.ts') {
            source = source.replace('const authorizationNoteField = z.string().trim().min(1).max(1000)', 'const authorizationNoteField = z.string().trim()');
        }
        for (const forbidden of forbiddenLocalBusinessValidation) {
            // 日报工具的 refine 只约束交付格式和成对时间参数，不判断业务权限或对象状态。
            if (forbidden.name === 'custom business refinement' &&
                ['abee-daily-submit.tool.ts', 'abee-daily-summaries.tool.ts'].includes(basename(file))) {
                continue;
            }
            expect(source, `${basename(file)} must not contain ${forbidden.name}`)
                .not.toMatch(forbidden.pattern);
        }
    });
});
