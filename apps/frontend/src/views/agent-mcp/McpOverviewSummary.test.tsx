import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { McpOverviewSummary } from './McpOverviewSummary';
import type { CredentialSummary } from './credentialStatus';

const summary: CredentialSummary = { total: 4, active: 2, revoked: 1, scoped: 1, expiringSoon: 0 };

describe('McpOverviewSummary', () => {
    it('显示活跃 Token 上限', () => {
        render(<McpOverviewSummary summary={summary} toolTotal={41} />);
        expect(screen.getByText('上限 2 / 20')).toBeTruthy();
    });

    it('显示全部记录数量', () => {
        render(<McpOverviewSummary summary={summary} toolTotal={41} />);
        expect(screen.getByText('4')).toBeTruthy();
    });

    it('五项统计都在', () => {
        render(<McpOverviewSummary summary={summary} toolTotal={41} />);
        for (const label of ['活跃 Token', '全部记录', '已撤销', '14 天内到期', 'MCP 工具']) {
            expect(screen.getByText(label)).toBeTruthy();
        }
    });

    it('工具目录失败时仅工具数显示 --，不影响 Token 统计', () => {
        render(<McpOverviewSummary summary={summary} toolTotal={null} />);
        expect(screen.getByText('--')).toBeTruthy();
        expect(screen.getByText('上限 2 / 20')).toBeTruthy();
    });

    it('加载中不显示上限提示', () => {
        render(<McpOverviewSummary summary={summary} toolTotal={41} loading />);
        expect(screen.queryByText('上限 2 / 20')).toBeNull();
    });
});
