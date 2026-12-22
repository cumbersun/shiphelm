import { Button } from '@/components/ui/button';
import type { Member } from '@/lib/types';
export function MemberSaveFeedback({
    error,
    needsReload,
    latest,
    busy,
    onReload,
    onLoadLatest,
}: {
    error: string;
    needsReload: boolean;
    latest?: Member;
    busy: boolean;
    onReload: () => void;
    onLoadLatest: () => void;
}) {
    if (!error) return null;
    return (
        <div role="alert" className="rounded-md bg-muted p-3 text-body">
            <p className="text-destructive">{error}</p>
            {needsReload && (
                <>
                    <p className="muted-text mt-2">
                        输入已保留。请先核对服务器最新结果，避免重复提交或覆盖他人修改。
                    </p>
                    <Button
                        type="button"
                        variant="secondary"
                        className="mt-3"
                        disabled={busy}
                        onClick={onReload}
                    >
                        查询最新记录
                    </Button>
                </>
            )}
            {latest && (
                <div className="mt-3">
                    <p>
                        最新版本：{latest.version}；身份：
                        {latest.role === 'admin' ? '管理员' : '普通成员'}
                        ；状态：{latest.status === 'active' ? '启用' : '停用'}
                    </p>
                    <Button
                        type="button"
                        variant="secondary"
                        className="mt-2"
                        onClick={onLoadLatest}
                    >
                        载入最新值重新编辑
                    </Button>
                </div>
            )}
        </div>
    );
}
