import { IconButton } from './icon-button';
import { IconChevronLeft, IconChevronRight } from './icons';
export function Pagination({
    page,
    total,
    size = 20,
    onChange,
}: {
    page: number;
    total: number;
    size?: number;
    onChange: (page: number) => void;
}) {
    return (
        <div className="mt-3 flex items-center justify-between gap-2 text-ui">
            <span className="muted-text">共 {total} 条</span>
            <div className="flex items-center gap-2">
                <IconButton
                    label="上一页"
                    disabled={page <= 1}
                    onClick={() => onChange(page - 1)}
                >
                    <IconChevronLeft aria-hidden="true" />
                </IconButton>
                <span>
                    {page} / {Math.max(1, Math.ceil(total / size))}
                </span>
                <IconButton
                    label="下一页"
                    disabled={page * size >= total}
                    onClick={() => onChange(page + 1)}
                >
                    <IconChevronRight aria-hidden="true" />
                </IconButton>
            </div>
        </div>
    );
}
