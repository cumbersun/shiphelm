import assert from 'node:assert/strict';
import test from 'node:test';
import { AGENT_HALF_WIDTH_DEFAULT_RATIO } from '../agentHalfPanelResize';
import { useAgentOverlayStore } from './agentOverlayStore';

test('half-panel width defaults to 50% and remains session-only overlay state', () => {
    const store = useAgentOverlayStore.getState();

    assert.equal(store.halfWidthRatio, AGENT_HALF_WIDTH_DEFAULT_RATIO);
    store.setHalfWidthRatio(0.42);
    assert.equal(useAgentOverlayStore.getState().halfWidthRatio, 0.42);

    useAgentOverlayStore.setState({ open: false });
    useAgentOverlayStore.setState({ open: true, mode: 'half' });
    assert.equal(useAgentOverlayStore.getState().halfWidthRatio, 0.42);
});

test('half-panel width setter clamps invalid and out-of-range values', () => {
    const store = useAgentOverlayStore.getState();

    store.setHalfWidthRatio(0.1);
    assert.equal(useAgentOverlayStore.getState().halfWidthRatio, 0.35);
    store.setHalfWidthRatio(0.9);
    assert.equal(useAgentOverlayStore.getState().halfWidthRatio, 0.6);
    store.setHalfWidthRatio(Number.NaN);
    assert.equal(
        useAgentOverlayStore.getState().halfWidthRatio,
        AGENT_HALF_WIDTH_DEFAULT_RATIO,
    );
});

test('page context detachment can be restored for close or route change', () => {
    type ContextState = ReturnType<typeof useAgentOverlayStore.getState> & {
        contextDetached: boolean;
        detachContext: () => void;
        restoreContext: () => void;
    };
    const getContextState = () =>
        useAgentOverlayStore.getState() as ContextState;
    const store = getContextState();

    assert.equal(store.contextDetached, false);
    store.detachContext();
    assert.equal(getContextState().contextDetached, true);

    getContextState().restoreContext();
    assert.equal(getContextState().contextDetached, false);
});

test('restores a docked Agent after a temporary requirement preview collapse', () => {
    useAgentOverlayStore.setState({
        open: true,
        mode: 'half',
        halfWidthRatio: 0.42,
        temporaryLayout: null,
    });

    useAgentOverlayStore
        .getState()
        .beginTemporaryDrawer('requirement_preview');
    assert.equal(useAgentOverlayStore.getState().open, true);
    assert.equal(useAgentOverlayStore.getState().mode, 'drawer');

    useAgentOverlayStore
        .getState()
        .restoreTemporaryLayout('requirement_preview');
    assert.equal(useAgentOverlayStore.getState().open, true);
    assert.equal(useAgentOverlayStore.getState().mode, 'half');
    assert.equal(useAgentOverlayStore.getState().halfWidthRatio, 0.42);
});

test('an explicit Agent action cancels automatic requirement preview restoration', () => {
    useAgentOverlayStore.setState({
        open: true,
        mode: 'half',
        temporaryLayout: null,
    });

    useAgentOverlayStore
        .getState()
        .beginTemporaryDrawer('requirement_preview');
    useAgentOverlayStore.getState().collapseToDrawer();
    useAgentOverlayStore
        .getState()
        .restoreTemporaryLayout('requirement_preview');

    assert.equal(useAgentOverlayStore.getState().open, true);
    assert.equal(useAgentOverlayStore.getState().mode, 'drawer');
});

test('turns a docked Agent into a floating window on detail navigation', () => {
    useAgentOverlayStore.setState({
        open: true,
        mode: 'half',
        temporaryLayout: null,
    });

    useAgentOverlayStore.getState().collapseOnRouteChange();

    assert.equal(useAgentOverlayStore.getState().open, true);
    assert.equal(useAgentOverlayStore.getState().mode, 'drawer');
});

test('leaves a closed or already floating Agent unchanged when opening detail', () => {
    useAgentOverlayStore.setState({ open: false, mode: 'half' });
    useAgentOverlayStore.getState().collapseToDrawerIfHalfOpen();
    assert.equal(useAgentOverlayStore.getState().mode, 'half');

    useAgentOverlayStore.setState({ open: true, mode: 'drawer' });
    useAgentOverlayStore.getState().collapseToDrawerIfHalfOpen();
    assert.equal(useAgentOverlayStore.getState().mode, 'drawer');
});

test('records detail visibility independently from Agent open state', () => {
    useAgentOverlayStore.setState({ open: true, mode: 'half', detailOpen: false });
    useAgentOverlayStore.getState().setDetailOpen(true);
    useAgentOverlayStore.getState().collapseToDrawerIfHalfOpen();
    assert.equal(useAgentOverlayStore.getState().detailOpen, true);
    assert.equal(useAgentOverlayStore.getState().mode, 'drawer');

    useAgentOverlayStore.getState().setDetailOpen(false);
    assert.equal(useAgentOverlayStore.getState().detailOpen, false);
});
