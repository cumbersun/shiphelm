import { describe, expect, it, vi } from 'vitest';
import { CaseFieldRuleListTool } from './case-field-rule-list.tool';

describe('CaseFieldRuleListTool', () => {
    const rules = {
        business_id: 'business-1',
        unknown_tag_policy: 'PENDING',
        fields: [{
            id: 'field-1', business_id: 'business-1', field_key: 'level', field_type: 'ENUM',
            required: true, options: ['P0', 'P1', 'P2'], default_value: 'P1', disabled: false,
            fill_guide: '按影响面定级', version: 1,
        }],
        tags: [{ id: 'tag-1', business_id: 'business-1', name: '回归', status: 'ACTIVE', version: 1 }],
        template: { level: '按影响面定级' },
        max_cases_per_set: 1000,
    };

    it('按 business_id 查询字段与标签规则', async () => {
        const agentApi = { request: vi.fn().mockResolvedValue(rules) };

        const result = await new CaseFieldRuleListTool(agentApi as never).handle({ business_id: 'business-1' });

        expect(result.isError).toBeUndefined();
        expect(agentApi.request).toHaveBeenCalledWith('GET', '/api/agent/case-field-rules?business_id=business-1');
        expect(String(result.content?.[0]?.text)).toContain('unknown_tag_policy');
    });

    it('没配过字段与标签的业务线返回 null（Go 无 omitempty 空切片）不算契约违例', async () => {
        const agentApi = { request: vi.fn().mockResolvedValue({ ...rules, fields: null, tags: null }) };

        const result = await new CaseFieldRuleListTool(agentApi as never).handle({ business_id: 'business-1' });

        expect(result.isError).toBeUndefined();
    });

    it('返回的是别的业务线时要判错，不能当成本次结果', async () => {
        const agentApi = { request: vi.fn().mockResolvedValue({ ...rules, business_id: 'business-2' }) };

        const result = await new CaseFieldRuleListTool(agentApi as never).handle({ business_id: 'business-1' });

        expect(result.isError).toBe(true);
    });

    it('缺 business_id 在打后端前就被拒', async () => {
        const agentApi = { request: vi.fn() };

        const result = await new CaseFieldRuleListTool(agentApi as never).handle({});

        expect(result.isError).toBe(true);
        expect(agentApi.request).not.toHaveBeenCalled();
    });

    it('describe 要把「写用例前先读这里」的用途说清', () => {
        const tool = new CaseFieldRuleListTool({ request: vi.fn() } as never);

        expect(tool.description).toContain('codrive.case_set.save');
        expect(tool.description).toContain('unknown_tag_policy');
    });
});
