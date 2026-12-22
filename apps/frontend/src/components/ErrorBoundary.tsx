import { Component, type ErrorInfo, type ReactNode } from 'react';
import { Button, Empty } from '@gate/gate-ui';

type ErrorBoundaryProps = {
    children: ReactNode;
    /** Optional override for the fallback UI */
    fallback?: ReactNode;
};

type ErrorBoundaryState = {
    hasError: boolean;
    error: Error | null;
};

function DefaultErrorFallback({
    error,
    onRetry,
    onGoHome,
}: {
    error: Error | null;
    onRetry: () => void;
    onGoHome: () => void;
}) {
    const isDev = import.meta.env.DEV;
    const detail =
        isDev && error?.message
            ? error.message
            : '可以尝试重新加载当前页面，或返回首页继续使用';

    return (
        <div className="flex min-h-screen items-center justify-center bg-[var(--app-bg)] px-6">
            <Empty
                size="lg"
                title="页面出错了"
                label={detail}
                bottomSection={
                    <div className="mt-4 flex flex-wrap items-center justify-center gap-2">
                        <Button type="secondary" onClick={onGoHome}>
                            返回首页
                        </Button>
                        <Button type="primary" onClick={onRetry}>
                            重试
                        </Button>
                    </div>
                }
            />
        </div>
    );
}

/**
 * App-level React error boundary.
 * Catches render/lifecycle errors in the child tree and shows a gate-ui fallback.
 * Does not catch event-handler or async errors — those need try/catch or global listeners.
 */
export class ErrorBoundary extends Component<ErrorBoundaryProps, ErrorBoundaryState> {
    state: ErrorBoundaryState = {
        hasError: false,
        error: null,
    };

    static getDerivedStateFromError(error: Error): ErrorBoundaryState {
        return { hasError: true, error };
    }

    componentDidCatch(error: Error, info: ErrorInfo) {
        console.error('[ErrorBoundary]', error, info.componentStack);
    }

    private handleRetry = () => {
        window.location.reload();
    };

    private handleGoHome = () => {
        this.setState({ hasError: false, error: null });
        window.location.assign('/');
    };

    render() {
        if (this.state.hasError) {
            if (this.props.fallback) {
                return this.props.fallback;
            }
            return (
                <DefaultErrorFallback
                    error={this.state.error}
                    onRetry={this.handleRetry}
                    onGoHome={this.handleGoHome}
                />
            );
        }
        return this.props.children;
    }
}
