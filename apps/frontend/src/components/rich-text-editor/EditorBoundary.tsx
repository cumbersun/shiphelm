import { Component, type ReactNode } from 'react';
import { EditorStatus } from './EditorStatus';

/** 初始化/渲染失败时保持消费页面可用，由业务取消回到已保存的原文。 */
export class EditorBoundary extends Component<{ children: ReactNode; onCancel?: () => void }, { failed: boolean }> {
    state = { failed: false };
    static getDerivedStateFromError() { return { failed: true }; }
    render() {
        if (!this.state.failed) return this.props.children;
        // 与编辑器其余提示同一位置、同一样式（右上角状态提示）。
        return <div className="crte"><div className="crte-notices crte-notices-standalone"><EditorStatus tone="error" message="编辑器加载失败，原文未被修改" actions={this.props.onCancel ? [{ label: '取消编辑', onClick: this.props.onCancel }] : []} /></div></div>;
    }
}
