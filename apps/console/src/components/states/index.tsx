import { IconInbox, IconShieldExclamation, IconAlertCircle } from '@/components/ui/icons';
import { Button } from '@/components/ui/button';
import { LogoutButton } from '@/components/LogoutButton';
export function EmptyState({ message = '暂无数据' }: { message?: string }) {
    return (
        <div className="muted-text flex flex-col items-center gap-3 py-16 text-body">
            <IconInbox className="icon-display" />
            <p>{message}</p>
        </div>
    );
}
export { PageSkeleton } from './PageSkeleton';
export function ErrorState({
    message,
    onRetry,
}: {
    message: string;
    onRetry?: () => void;
}) {
    return (
        <div
            role="alert"
            className="flex flex-col items-center gap-4 rounded-lg bg-muted/40 py-12"
        >
            <IconAlertCircle className="icon-display" />
            <p className="max-w-lg px-4 text-center text-body">{message}</p>
            {onRetry && (
                <Button variant="secondary" onClick={onRetry}>
                    重试
                </Button>
            )}
        </div>
    );
}
export function ForbiddenState() {
    return (
        <div className="flex flex-col items-center gap-4 py-20">
            <IconShieldExclamation className="icon-display" />
            <h1 className="text-title font-semibold">暂无访问权限</h1>
            <p className="muted-text text-body">
                当前账号未获此页面的访问权限，请联系后台管理员。
            </p>
            <Button asChild variant="secondary">
                <a href="/">返回 Codrive</a>
            </Button>
            <LogoutButton label="退出并切换账号" />
        </div>
    );
}
