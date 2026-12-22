import { Component, type ErrorInfo, type ReactNode } from 'react';
import { Alert as GateAlert, Button as GateButton } from '@gate/gate-ui';
import { RequirementDetailV5Section } from './RequirementDetailV5Layout';

interface RequirementTranslationErrorBoundaryProps {
    children: ReactNode;
    resetKey: string;
}

interface RequirementTranslationErrorBoundaryState {
    hasError: boolean;
}

/**
 * Keeps an isolated Transflow render failure from taking down the requirement detail page.
 */
export class RequirementTranslationErrorBoundary extends Component<
    RequirementTranslationErrorBoundaryProps,
    RequirementTranslationErrorBoundaryState
> {
    state: RequirementTranslationErrorBoundaryState = { hasError: false };

    static getDerivedStateFromError(): RequirementTranslationErrorBoundaryState {
        return { hasError: true };
    }

    componentDidCatch(error: Error, info: ErrorInfo) {
        console.error('[RequirementTranslationErrorBoundary]', error, info.componentStack);
    }

    componentDidUpdate(previousProps: RequirementTranslationErrorBoundaryProps) {
        if (this.state.hasError && previousProps.resetKey !== this.props.resetKey) {
            this.setState({ hasError: false });
        }
    }

    private handleRetry = () => {
        this.setState({ hasError: false });
    };

    render() {
        if (this.state.hasError) {
            return (
                <RequirementDetailV5Section title="翻译单">
                    <GateAlert type="error" title="翻译单模块加载失败">
                        <div className="flex items-center justify-between gap-4">
                            <span>需求详情的其他内容不受影响，可以稍后重试。</span>
                            <GateButton type="text" size="xxs" px={0} onClick={this.handleRetry}>
                                重试
                            </GateButton>
                        </div>
                    </GateAlert>
                </RequirementDetailV5Section>
            );
        }

        return this.props.children;
    }
}
