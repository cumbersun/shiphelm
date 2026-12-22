import { useQuery, QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { DetailHeaderActions } from '@/ui/DetailHeaderActions';
import { usePatchCardMutation } from '@/api/requirementApi';
import { request } from '@/utils/request';
import type { Requirement } from '@/types/requirementWorkflow';
import { collectSkippableFlowCards, filterSkippedFlowCards } from './flowSkipControls';
import { RequirementFlowSkipControls } from './RequirementFlowSkipControls';

vi.mock('@/utils/request', () => ({ request: { patch: vi.fn() } }));
vi.mock('@/api/activityApi', () => ({ scheduleActivityTimelineRefresh: vi.fn() }));

const phases = [['test', { cards: [
    { id: 'test_1', title: '测试验证' },
    { id: 'pre_release_1', title: '预发验证' },
] }]] as const;
let stored: Requirement;
const clients: QueryClient[] = [];

beforeEach(() => {
    vi.clearAllMocks();
    stored = { id: 'req-1', cards: {
        test_1: { canSkip: false, status: 'pending' },
        pre_release_1: { canSkip: true, status: 'pending' },
    } } as unknown as Requirement;
    vi.mocked(request.patch).mockImplementation(async (_url, patch) => {
        stored = { ...stored, cards: { ...stored.cards, pre_release_1: { ...stored.cards.pre_release_1, ...(patch as object) } } };
        return { data: stored };
    });
});
afterEach(() => { clients.forEach(client => client.clear()); clients.length = 0; });

function Detail({ frozen = false }: { frozen?: boolean }) {
    const { data: req } = useQuery({ queryKey: ['requirement', 'req-1'], queryFn: async () => stored, initialData: stored });
    const patch = usePatchCardMutation('req-1');
    const cards = collectSkippableFlowCards(phases, req.cards);
    return <>
        <DetailHeaderActions close={{ label: '关闭', onClick: vi.fn() }} more={{ items: [
            { key: 'copy', label: '复制需求' },
            { key: 'delete', label: '删除需求' },
        ] }} />
        <RequirementFlowSkipControls cards={cards} disabled={frozen || patch.isPending} onToggle={(cardId, nextSkip) => {
            patch.mutate({ cardId, patch: { status: nextSkip ? 'skipped' : 'pending' } });
        }} />
        <section aria-label="流程图">{filterSkippedFlowCards(phases, req.cards).flatMap(([, phase]) => phase.cards.map(card => <span key={card.id}>{card.title}</span>))}</section>
    </>;
}
function openDetail(frozen = false) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    clients.push(client);
    render(<QueryClientProvider client={client}><Detail frozen={frozen} /></QueryClientProvider>);
    return client;
}
const openMenu = () => fireEvent.click(screen.getByRole('button', { name: '更多' }));
const choice = () => screen.getByRole('radio', { name: '是否跳过预发验证' });

it('shows an unselected skip radio above the flow and keeps skip actions out of the header menu', () => {
    openDetail();
    expect((choice() as HTMLInputElement).checked).toBe(false);
    expect(choice().compareDocumentPosition(screen.getByRole('region', { name: '流程图' })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    openMenu();
    expect(screen.getByRole('button', { name: '复制需求' })).toBeTruthy();
    expect(screen.getByRole('button', { name: '删除需求' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: /^(跳过|恢复)预发验证$/ })).toBeNull();
    expect(screen.queryByRole('radio', { name: '是否跳过测试验证' })).toBeNull();
});

it('saves skipped then pending through the existing API and keeps the radio available for restoration', async () => {
    openDetail();
    fireEvent.click(choice());
    await waitFor(() => expect(request.patch).toHaveBeenCalledWith('/api/requirements/req-1/cards/pre_release_1', { status: 'skipped' }, { skipErrorToast: true }));
    const flow = screen.getByRole('region', { name: '流程图' });
    await waitFor(() => expect(within(flow).queryByText('预发验证')).toBeNull());
    expect(within(flow).getByText('测试验证')).toBeTruthy();
    await waitFor(() => expect(choice().hasAttribute('disabled')).toBe(false));
    expect((choice() as HTMLInputElement).checked).toBe(true);
    fireEvent.click(choice());
    await waitFor(() => expect(request.patch).toHaveBeenLastCalledWith('/api/requirements/req-1/cards/pre_release_1', { status: 'pending' }, { skipErrorToast: true }));
    await waitFor(() => expect(within(flow).getByText('预发验证')).toBeTruthy());
    expect((choice() as HTMLInputElement).checked).toBe(false);
});

it('reflects an already skipped node when the detail reopens', () => {
    stored.cards.pre_release_1.status = 'skipped';
    openDetail();
    expect((choice() as HTMLInputElement).checked).toBe(true);
    expect(within(screen.getByRole('region', { name: '流程图' })).queryByText('预发验证')).toBeNull();
    expect(request.patch).not.toHaveBeenCalled();
});

it('allows clicking the label without sending duplicate mutations', async () => {
    openDetail();
    fireEvent.click(screen.getByText('是否跳过预发验证'));
    await waitFor(() => expect(request.patch).toHaveBeenCalledOnce());
    expect((choice() as HTMLInputElement).checked).toBe(true);
});

it('disables in-flight choices without disabling unrelated menu actions', async () => {
    let finish!: () => void;
    vi.mocked(request.patch).mockImplementation(() => new Promise(resolve => { finish = () => resolve({ data: stored }); }));
    openDetail();
    fireEvent.click(choice());
    await waitFor(() => expect(request.patch).toHaveBeenCalledOnce());
    expect(choice().hasAttribute('disabled')).toBe(true);
    openMenu();
    expect(screen.getByRole('button', { name: '复制需求' }).hasAttribute('disabled')).toBe(false);
    fireEvent.click(choice());
    expect(request.patch).toHaveBeenCalledOnce();
    await act(async () => finish());
});

it('keeps frozen choices visible but does not send a state mutation', () => {
    openDetail(true);
    expect(choice().hasAttribute('disabled')).toBe(true);
    fireEvent.click(choice());
    expect(request.patch).not.toHaveBeenCalled();
});

it('lists every skippable node and preserves each node identity, including skipped nodes', () => {
    const toggle = vi.fn();
    const cards = Array.from({ length: 8 }, (_, i) => ({ id: `node-${i}`, title: `节点${i}`, status: i === 7 ? 'skipped' : 'pending' }));
    render(<RequirementFlowSkipControls cards={cards} disabled={false} onToggle={toggle} />);
    expect(screen.getAllByRole('radio')).toHaveLength(8);
    const last = screen.getByRole('radio', { name: '是否跳过节点7' });
    expect((last as HTMLInputElement).checked).toBe(true);
    fireEvent.click(last);
    expect(toggle).toHaveBeenCalledExactlyOnceWith('node-7', false);
});

it('renders no controls when the flow has no skippable nodes', () => {
    const { container } = render(<RequirementFlowSkipControls cards={[]} disabled={false} onToggle={vi.fn()} />);
    expect(container.childElementCount).toBe(0);
});

it('keeps controls in the skipped group checked while allowing a separate node and the group to be restored independently', () => {
    const onToggle = vi.fn();
    const onToggleDevelopmentFlow = vi.fn();
    render(<RequirementFlowSkipControls
        cards={[
            { id: 'assessment', title: '需求评估', status: 'skipped' },
            { id: 'acceptance', title: '本地验收', status: 'pending' },
        ]}
        developmentFlow={{ skipped: true, canToggle: true, skippedCardIds: ['assessment'] }}
        disabled={false}
        onToggle={onToggle}
        onToggleDevelopmentFlow={onToggleDevelopmentFlow}
    />);
    const assessment = screen.getByRole('radio', { name: '是否跳过需求评估' }) as HTMLInputElement;
    expect(assessment.checked).toBe(true);
    expect(assessment.disabled).toBe(true);
    fireEvent.click(assessment);
    expect(onToggle).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('radio', { name: '是否跳过本地验收' }));
    expect(onToggle).toHaveBeenCalledExactlyOnceWith('acceptance', true);
    fireEvent.click(screen.getByRole('radio', { name: '是否跳过研发流程' }));
    expect(onToggleDevelopmentFlow).toHaveBeenCalledExactlyOnceWith(false);
});

it('restores the saved selection and flow after a failed request', async () => {
    vi.mocked(request.patch).mockRejectedValue(new Error('保存失败'));
    openDetail();
    fireEvent.click(choice());
    await waitFor(() => expect(request.patch).toHaveBeenCalledOnce());
    await waitFor(() => {
        expect(choice().hasAttribute('disabled')).toBe(false);
        expect((choice() as HTMLInputElement).checked).toBe(false);
    });
    expect(within(screen.getByRole('region', { name: '流程图' })).getByText('预发验证')).toBeTruthy();
});
