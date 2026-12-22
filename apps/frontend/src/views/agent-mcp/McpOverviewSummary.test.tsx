import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { McpOverviewSummary } from './McpOverviewSummary';
import type { CredentialSummary } from './credentialStatus';

const summary: CredentialSummary = { total: 4, dated: 2, enabled: 3, readWrite: 3, expiringSoon: 0 };

/**
 * 补一次真实事故：额度显示曾和另一个功能挤在同一个提交里，
 * 那次 revert 把它一起撤了，而当时的测试只覆盖 summarizeCredentials 的计算，
 * UI 上整整少一行也全绿，只能靠人眼发现。这里把「渲染出来」本身钉住。
 */
describe('McpOverviewSummary', () => {
    it('显示新建额度，用户才知道有 5 个上限这回事', () => {
        render(<McpOverviewSummary summary={summary} toolTotal={41} />);
        expect(screen.getByText('新建额度 2 / 5')).toBeTruthy();
    });

    it('总数与额度分开表达：永久凭证只进总数', () => {
        render(<McpOverviewSummary summary={summary} toolTotal={41} />);
        expect(screen.getByText('4')).toBeTruthy();
        // 不能合成 4/5 这种矛盾读数
        expect(screen.queryByText('4 / 5')).toBeNull();
    });

    it('五项统计都在', () => {
        render(<McpOverviewSummary summary={summary} toolTotal={41} />);
        for (const label of ['全部凭证', '启用中', '读写权限', '14 天内到期', 'MCP 工具']) {
            expect(screen.getByText(label)).toBeTruthy();
        }
    });

    it('工具目录挂了只让工具数变 --，不影响凭证统计', () => {
        render(<McpOverviewSummary summary={summary} toolTotal={null} />);
        expect(screen.getByText('--')).toBeTruthy();
        expect(screen.getByText('新建额度 2 / 5')).toBeTruthy();
    });

    it('加载中不显示额度，避免先给一个错数字', () => {
        render(<McpOverviewSummary summary={summary} toolTotal={41} loading />);
        expect(screen.queryByText('新建额度 2 / 5')).toBeNull();
    });
});
