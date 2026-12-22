import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, expect, it, vi } from 'vitest';
import type { CollaborationAssessmentDetail } from '@/api/requirementCollaborationAssessmentApi';
import type { WorkItem } from '@/types/requirementWorkflow';
import { RequirementCollaborationAssessmentWorkspace } from './RequirementCollaborationAssessmentWorkspace';

const mocks = vi.hoisted(() => ({
    detail: null as CollaborationAssessmentDetail | null,
    retry: vi.fn(),
    confirm: vi.fn(),
    manual: vi.fn(),
}));

vi.mock('@/api/requirementCollaborationAssessmentApi', () => ({
    useCollaborationAssessmentQuery: () => ({ data: mocks.detail, isLoading: false, isError: false }),
    useRetryCollaborationAssessmentMutation: () => ({ mutateAsync: mocks.retry, isPending: false }),
    useConfirmCollaborationAssessmentMutation: (_workItemId: string, manual: boolean) => ({
        mutateAsync: manual ? mocks.manual : mocks.confirm,
        isPending: false,
    }),
}));
vi.mock('@/ui', () => ({ Tag: ({ children }: { children: React.ReactNode }) => <span>{children}</span> }));
vi.mock('@gate/gate-ui', async () => {
    const React = await import('react');
    const radio = React.createContext<(value: string) => void>(() => undefined);
    const checkbox = React.createContext<{ values: string[]; onChange: (values: string[]) => void }>({ values: [], onChange: () => undefined });
    const Radio = Object.assign(({ value, label, disabled }: { value: string; label: string; disabled?: boolean }) => {
        const onChange = React.useContext(radio);
        return <label><input type="radio" aria-label={label} disabled={disabled} onChange={() => onChange(value)} />{label}</label>;
    }, { Group: ({ onChange, children }: { onChange: (value: string) => void; children: React.ReactNode }) => <radio.Provider value={onChange}>{children}</radio.Provider> });
    const Checkbox = Object.assign(({ value, label, disabled }: { value: string; label: string; disabled?: boolean }) => {
        const group = React.useContext(checkbox);
        return <label><input type="checkbox" aria-label={label} disabled={disabled} checked={group.values.includes(value)} onChange={() => group.onChange(group.values.includes(value) ? group.values.filter((item) => item !== value) : [...group.values, value])} />{label}</label>;
    }, { Group: ({ value, onChange, children }: { value: string[]; onChange: (value: string[]) => void; children: React.ReactNode }) => <checkbox.Provider value={{ values: value, onChange }}>{children}</checkbox.Provider> });
    return {
        Alert: ({ title, children }: { title: string; children: React.ReactNode }) => <div>{title}{children}</div>,
        Button: ({ children, onClick, disabled }: { children: React.ReactNode; onClick: () => void; disabled?: boolean }) => <button disabled={disabled} onClick={onClick}>{children}</button>,
        Checkbox, Radio,
        Tooltip: ({ children }: { children: React.ReactNode }) => <>{children}</>,
    };
});

beforeEach(() => {
    mocks.retry.mockReset();
    mocks.confirm.mockReset();
    mocks.manual.mockReset().mockResolvedValue({});
    mocks.detail = {
        workItemId: 'collab-1', requirementId: 'req-1', status: 'failed',
        qualityReview: { status: 'passed', workItemId: 'quality-1' },
        source: { artifactId: 'prd-1', artifactChecksum: 'checksum-1', contentHash: 'hash-1', completionVersion: 'v1' },
        currentCycle: { cycleId: 'cycle-1', roundId: '', roundNo: 0, aiStatus: 'failed' },
        decisions: null, aiPrediction: null, confirmation: null,
        permissions: { canConfirm: false, canEdit: false, canRetry: true, canManualConfirm: true },
        error: { code: 'AI_RESPONSE_INVALID', message: 'not a JSON object', retryable: true },
        interactionPolicy: { isControlledBusinessLine: true, disabledTagCodes: [], hiddenDecisionCodes: [] },
    };
});

it('lets the owner confirm manually only after making all six decisions', async () => {
    render(<RequirementCollaborationAssessmentWorkspace workItem={{ id: 'collab-1' } as WorkItem} />);
    const submit = screen.getByRole('button', { name: '人工确认' });
    expect((submit as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByText(/AI 返回格式不符合要求/)).toBeTruthy();
    screen.getAllByRole('radio', { name: '是' }).forEach((item) => fireEvent.click(item));
    fireEvent.click(screen.getByRole('checkbox', { name: '群消息' }));
    fireEvent.click(screen.getByRole('radio', { name: 'L0无感' }));
    expect((submit as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(submit);
    await waitFor(() => expect(mocks.manual).toHaveBeenCalledWith(expect.objectContaining({
        cycleId: 'cycle-1', sourceArtifactId: 'prd-1', sourceArtifactChecksum: 'checksum-1',
        decisions: expect.objectContaining({ promotion: 'yes', tsNotificationForms: ['group_message'] }),
    })));
    expect(mocks.confirm).not.toHaveBeenCalled();
});

it('submits not_involved for a hidden GatePay decision after AI failure', async () => {
    mocks.detail!.interactionPolicy.hiddenDecisionCodes = ['gatepayContractChange'];
    render(<RequirementCollaborationAssessmentWorkspace workItem={{ id: 'collab-1' } as WorkItem} />);
    const submit = screen.getByRole('button', { name: '人工确认' });
    screen.getAllByRole('radio', { name: '否' }).forEach((item) => fireEvent.click(item));
    fireEvent.click(screen.getByRole('checkbox', { name: '不需要' }));
    expect((submit as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(submit);
    await waitFor(() => expect(mocks.manual).toHaveBeenCalledWith(expect.objectContaining({
        decisions: expect.objectContaining({ gatepayContractChange: 'not_involved' }),
    })));
});

it('labels a confirmed manual round as human decisions', () => {
    mocks.detail!.status = 'confirmed';
    mocks.detail!.error = null;
    mocks.detail!.interactionPolicy.hiddenDecisionCodes = ['gatepayContractChange'];
    mocks.detail!.permissions = { canConfirm: true, canEdit: true, canRetry: false, canManualConfirm: false };
    render(<RequirementCollaborationAssessmentWorkspace workItem={{ id: 'collab-1' } as WorkItem} />);
    expect(screen.getAllByText('人工判定')).toHaveLength(5);
    expect(screen.queryByText('AI预判')).toBeNull();
});
