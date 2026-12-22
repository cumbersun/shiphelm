import { fireEvent, render, screen } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import type { Requirement } from '@/types/requirementWorkflow';
import { AcceptanceReportView } from './AcceptanceReportView';

vi.mock('@/views/navigation', () => ({ useDocumentTitle: vi.fn() }));
vi.mock('../work-item-execution-v5/AcceptanceReportWorkspace', () => ({ AcceptanceReportWorkspace: () => <div>验收正文</div> }));

const requirement = { id: 'req', title: '验收需求', requirementNo: 'REQ-1' } as Requirement;

it.each([true, false])('验收任务保留复制、全屏、返回及关闭回调（抽屉=%s）', embeddedPreview => {
    const copy = vi.fn(); const toggle = vi.fn(); const back = vi.fn();
    const { rerender } = render(<AcceptanceReportView requirement={requirement} workItem={undefined} embeddedPreview={embeddedPreview} onBack={back} onCopyLink={copy} onToggleFullscreen={toggle} />);
    fireEvent.click(screen.getByRole('button', { name: '复制任务链接' }));
    expect(copy).toHaveBeenCalledOnce();
    fireEvent.click(screen.getByRole('button', { name: '全屏' }));
    expect(toggle).toHaveBeenCalledOnce();
    fireEvent.click(screen.getByRole('button', { name: '关闭验收文档' }));
    fireEvent.click(screen.getByRole('button', { name: '返回需求详情' }));
    expect(back).toHaveBeenCalledTimes(2);
    rerender(<AcceptanceReportView requirement={requirement} workItem={undefined} onBack={back} />);
    expect(screen.queryByRole('button', { name: '全屏' })).toBeNull();
    expect(screen.queryByRole('button', { name: '复制任务链接' })).toBeNull();
    expect(screen.queryByRole('button', { name: '更多' })).toBeNull();
});
