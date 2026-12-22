import { beforeEach, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
    post: vi.fn(),
}));

vi.mock('@/utils/request', () => ({
    request: { post: mocks.post },
}));

import { analyzeGlobalSkillContent } from './spaceSkillApi';

beforeEach(() => {
    mocks.post.mockReset();
    mocks.post.mockResolvedValue({ data: { overview: {}, model: 'test' } });
});

it('allows the AI analysis request to run longer than the shared 30 second timeout', async () => {
    await analyzeGlobalSkillContent({ name: 'PRD Agent', content: '分析需求并生成 PRD' });

    expect(mocks.post).toHaveBeenCalledWith(
        '/api/skill-management/skills/analyze',
        { name: 'PRD Agent', content: '分析需求并生成 PRD' },
        { timeout: 120_000 },
    );
});
