import { render, screen } from '@testing-library/react';
import { expect, test, vi } from 'vitest';
const source = vi.hoisted(() => ({data: undefined as undefined | {title:string;requirementNo:string;statusText:string}}));
vi.mock('@/api/requirementApi', () => ({useRequirementQuery: () => source}));
import { AcceptanceRequirementLink, acceptanceSourceURL } from './AcceptanceRequirementLink';

test('源需求名称、状态和编号组成链接，不显示裸 URL 或任务标题', () => {
    source.data={title:'需求验收报告优化',requirementNo:'REQ-7193',statusText:'待评审'};
    render(<AcceptanceRequirementLink requirementId="req" href="https://example.test/board/req" taskTitle="修改后的任务标题" />);
    expect(screen.getByText('需求链接')).toBeTruthy();
    const link=screen.getByRole('link',{name:'【待评审】需求验收报告优化 · REQ-7193'});
    expect(link.getAttribute('href')).toBe('https://example.test/board/req');
    expect(link.textContent).not.toContain('https://');
    expect(link.getAttribute('rel')).toBe('noopener noreferrer');
});
test('兼容旧 URL 和已保存的富文本链接，其他自定义描述保持原编辑展示',()=>{
    expect(acceptanceSourceURL('https://example.test/board/req','req')).toBe('https://example.test/board/req');
    expect(acceptanceSourceURL('<p><a href="https://example.test/board/req">需求链接</a></p>','req')).toBe('https://example.test/board/req');
    expect(acceptanceSourceURL('<p>补充说明</p><a href="https://example.test/board/req">链接</a>','req')).toBeNull();
    expect(acceptanceSourceURL('javascript:alert(1)','req')).toBeNull();
    expect(acceptanceSourceURL('https://example.test/board/other','req')).toBeNull();
});
test('需求读取不可用时不编造状态，保留原任务中的需求名称编号',()=>{
    source.data=undefined;
    render(<AcceptanceRequirementLink requirementId="req" href="https://example.test/board/req" taskTitle="【产品验收复核】REQ-7193 需求验收报告优化"/>);
    expect(screen.getByRole('link',{name:'需求验收报告优化 · REQ-7193'})).toBeTruthy();
});
