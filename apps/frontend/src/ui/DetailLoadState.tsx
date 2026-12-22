import { DetailHeaderActions } from './DetailHeaderActions';
import { DetailDrawerSkeleton } from './DetailDrawerSkeleton';
import { EmptyState } from './EmptyState';
import './DetailLoadState.css';

/** Keeps navigation available while a detail request is pending or has failed. */
export function DetailLoadState({ entity, loading = false, error, permissionDeniedLabel, retrying = false, fullscreen = false, onClose, onRetry, onToggleFullscreen, headerHeight }: {
    entity: string;
    headerHeight?: number;
    loading?: boolean;
    error?: unknown;
    permissionDeniedLabel?: string;
    retrying?: boolean;
    fullscreen?: boolean;
    onClose: () => void;
    onRetry: () => void;
    onToggleFullscreen?: () => void;
}) {
    const failure = error as { status?: number; httpStatus?: number; apiCode?: string; response?: { status?: number; data?: { errorCode?: string; code?: unknown } } } | undefined;
    const status = failure?.status ?? failure?.httpStatus ?? failure?.response?.status;
    const code = failure?.apiCode ?? failure?.response?.data?.errorCode ?? failure?.response?.data?.code;
    const permissionDenied = status === 403 || code === 'PERMISSION_DENIED';
    const unavailable = permissionDenied || status === 404 || !error;
    const label = permissionDenied ? permissionDeniedLabel ?? `没有权限查看该${entity}`
        : status === 404 || !error ? `${entity}不存在或已删除` : `${entity}详情加载失败，请重试`;
    return <div className="detail-layout detail-load-state" data-entity={entity}>
        <header data-detail-header="" className="detail-load-header" style={headerHeight ? { flexBasis: headerHeight, height: headerHeight } : undefined}>
            <span className="min-w-0 flex-1 truncate text-[14px] font-semibold">{entity}详情</span>
            <DetailHeaderActions
                fullscreen={onToggleFullscreen ? { expanded: fullscreen, onToggle: onToggleFullscreen } : undefined}
                close={{ label: `关闭${entity}详情`, onClick: onClose }}
            />
        </header>
        {loading ? <div className="detail-load-body" role="status" aria-label={`正在加载${entity}详情`} aria-busy="true">
            <DetailDrawerSkeleton withHeader={false} />
        </div> : <div className="detail-load-error" role="status">
            <EmptyState label={label} />
            {!unavailable && <button type="button" className="detail-load-retry" disabled={retrying} onClick={onRetry}>{retrying ? '重试中…' : '重试'}</button>}
        </div>}
    </div>;
}
