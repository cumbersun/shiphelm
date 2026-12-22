import { Component, type ReactNode } from 'react';

interface Props {
    children: ReactNode;
    fallback: ReactNode;
    onError: () => void;
}

/** Only the editor subtree is replaced; drafts and save guards live above it. */
export class RichTextEditorBoundary extends Component<Props, { failed: boolean }> {
    state = { failed: false };

    static getDerivedStateFromError() {
        return { failed: true };
    }

    componentDidCatch() {
        // Do not log vendor errors: messages can contain the complete Slate document.
        console.warn('[RichTextEditor] 编辑区域异常，已阻止保存');
        this.props.onError();
    }

    render() {
        return this.state.failed ? this.props.fallback : this.props.children;
    }
}
