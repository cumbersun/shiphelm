import { Tooltip as GateTooltip } from '@gate/gate-ui';
import {
    useCallback,
    useId,
    useRef,
    useState,
    type DragEvent,
    type ButtonHTMLAttributes,
    type ReactNode,
} from 'react';

export type FileUploadItem = {
    id: string;
    file: File;
};

export interface FileUploadProps {
    value: FileUploadItem[];
    onChange: (value: FileUploadItem[]) => void;
    accept?: string;
    multiple?: boolean;
    maxCount?: number;
    disabled?: boolean;
    className?: string;
    compact?: boolean;
    title?: ReactNode;
    description?: ReactNode;
    /** 上传入口的悬浮说明；统一用 Tooltip 承载，不再写成常驻文字 */
    tooltip?: ReactNode;
    /** 抽屉/弹窗里的默认层级是 1003，Tooltip 必须更高才不会被盖住 */
    tooltipZIndex?: number;
    /** 自定义入口时复用文件选择、拖拽和禁用逻辑。 */
    renderTrigger?: (props: ButtonHTMLAttributes<HTMLButtonElement>) => ReactNode;
    validateFile?: (file: File, currentFiles: FileUploadItem[]) => string | null;
    onValidationError?: (file: File, message: string) => void;
    onFileAccepted?: (file: File) => void;
}

function createFileUploadItem(file: File): FileUploadItem {
    return {
        id: `${file.name}-${file.size}-${file.lastModified}-${Math.random().toString(36).slice(2)}`,
        file,
    };
}


export function FileUploadIllustration() {
    return (
        <svg
            className="h-[50px] w-[46px]"
            viewBox="0 0 46 50"
            fill="none"
            xmlns="http://www.w3.org/2000/svg"
            aria-hidden="true"
        >
            <path
                d="M2.92285 0.5H26.0996L37.5 11.9561V44.0625C37.5 45.411 36.413 46.4999 35.0771 46.5H2.92285C1.587 46.4999 0.5 45.411 0.5 44.0625V2.9375C0.5 1.58901 1.587 0.500122 2.92285 0.5Z"
                fill="var(--color-bg-always-white,#fff)"
                stroke="var(--color-line-border-subtle,#dfe0e2)"
            />
            <path
                d="M26.4375 0L38.1875 11.75H29.375C27.7526 11.75 26.4375 10.4349 26.4375 8.8125V0Z"
                fill="var(--color-line-border-subtle,#dfe0e2)"
            />
            <circle cx="35" cy="39" r="11" fill="var(--color-bg-inverse-secondary,#484b51)" />
            <path
                d="M31.7083 38.4346C31.3833 38.4346 31.1667 38.2129 31.1667 37.8803C31.1667 35.7184 32.8458 34 34.9583 34C36.5833 34 38.0458 35.1086 38.5875 36.7162C38.6417 36.9933 38.5333 37.3259 38.2083 37.3814C37.9375 37.4922 37.6125 37.3259 37.5042 37.0488C37.1792 35.8847 36.15 35.1086 34.9583 35.1086C33.4417 35.1086 32.25 36.3282 32.25 37.8803C32.25 38.2129 32.0333 38.4346 31.7083 38.4346ZM38.75 42.8692C38.425 42.8692 38.2083 42.6475 38.2083 42.3149C38.2083 41.9823 38.425 41.7605 38.75 41.7605C39.9417 41.7605 40.9167 40.7627 40.9167 39.5432C40.9167 38.3237 39.9417 37.3259 38.75 37.3259C38.5875 37.3259 38.3708 37.3259 38.2083 37.3814C37.9375 37.4368 37.6125 37.2705 37.5583 36.9933C37.5042 36.7162 37.6667 36.3836 37.9375 36.3282C38.2083 36.2727 38.4792 36.2173 38.75 36.2173C40.5375 36.2173 42 37.714 42 39.5432C42 41.3725 40.5375 42.8692 38.75 42.8692ZM33.3333 42.8692H31.7083C31.3833 42.8692 31.1667 42.6475 31.1667 42.3149C31.1667 41.9823 31.3833 41.7605 31.7083 41.7605H33.3333C33.6583 41.7605 33.875 41.9823 33.875 42.3149C33.875 42.6475 33.6583 42.8692 33.3333 42.8692ZM38.75 42.8692H37.6667C37.3417 42.8692 37.125 42.6475 37.125 42.3149C37.125 41.9823 37.3417 41.7605 37.6667 41.7605H38.75C39.075 41.7605 39.2917 41.9823 39.2917 42.3149C39.2917 42.6475 39.075 42.8692 38.75 42.8692ZM31.7083 42.8692C30.1917 42.8692 29 41.6497 29 40.0976C29 38.5455 30.1917 37.3259 31.7083 37.3259C32.0333 37.3259 32.25 37.5477 32.25 37.8803C32.25 38.2129 32.0333 38.4346 31.7083 38.4346C30.7875 38.4346 30.0833 39.1552 30.0833 40.0976C30.0833 41.0399 30.7875 41.7605 31.7083 41.7605C32.0333 41.7605 32.25 41.9823 32.25 42.3149C32.25 42.6475 32.0333 42.8692 31.7083 42.8692ZM35.5 44C35.175 44 34.9583 43.7783 34.9583 43.4457V38.9889C34.9583 38.6563 35.175 38.4346 35.5 38.4346C35.825 38.4346 36.0417 38.6563 36.0417 38.9889V43.4457C36.0417 43.7783 35.825 44 35.5 44ZM33.875 41.2062C33.7125 41.2062 33.6042 41.1508 33.4958 41.0399C33.2792 40.8182 33.2792 40.4856 33.4958 40.2639L35.1208 38.6009C35.3375 38.3792 35.6625 38.3792 35.8792 38.6009C36.0958 38.8226 36.0958 39.1552 35.8792 39.3769L34.2542 41.0399C34.1458 41.1508 34.0375 41.2062 33.875 41.2062ZM37.125 41.2062C36.9625 41.2062 36.8542 41.1508 36.7458 41.0399L35.1208 39.3769C34.9042 39.1552 34.9042 38.8226 35.1208 38.6009C35.3375 38.3792 35.6625 38.3792 35.8792 38.6009L37.5042 40.2639C37.7208 40.4856 37.7208 40.8182 37.5042 41.0399C37.3958 41.1508 37.2875 41.2062 37.125 41.2062Z"
                fill="var(--color-text-inverse-primary,#fff)"
            />
        </svg>
    );
}

function PaperclipIcon() {
    return (
        <svg className="size-4 shrink-0" viewBox="0 0 16 16" fill="none" aria-hidden="true">
            <path
                d="M11.0208 4.3125L6.1875 9.14583C5.52083 9.8125 5.52083 10.8958 6.1875 11.5625C6.85417 12.2292 7.9375 12.2292 8.60417 11.5625L12.8958 7.27083C14.2292 5.9375 14.2292 3.77083 12.8958 2.4375C11.5625 1.10417 9.39583 1.10417 8.0625 2.4375L3.60417 6.89583C1.60417 8.89583 1.60417 12.1458 3.60417 14.1458C5.60417 16.1458 8.85417 16.1458 10.8542 14.1458L14.6458 10.3542"
                stroke="currentColor"
                strokeWidth="1.2"
                strokeLinecap="round"
                strokeLinejoin="round"
            />
        </svg>
    );
}

function RemoveIcon() {
    return (
        <svg className="size-4" viewBox="0 0 16 16" fill="none" aria-hidden="true">
            <path
                d="M4.66667 4.66667L11.3333 11.3333M11.3333 4.66667L4.66667 11.3333"
                stroke="currentColor"
                strokeWidth="1.33333"
                strokeLinecap="round"
            />
        </svg>
    );
}

export function FileUpload({
    value,
    onChange,
    accept,
    multiple = true,
    maxCount,
    disabled = false,
    className,
    compact = false,
    title = '点击或拖拽上传',
    description,
    tooltip,
    tooltipZIndex = 1300,
    renderTrigger,
    validateFile,
    onValidationError,
    onFileAccepted,
}: FileUploadProps) {
    const inputId = useId();
    const inputRef = useRef<HTMLInputElement | null>(null);
    const [dragActive, setDragActive] = useState(false);

    const appendFiles = useCallback((incoming: File[]) => {
        if (disabled) return;

        let next = [...value];
        for (const file of incoming) {
            if (maxCount !== undefined && next.length >= maxCount) {
                onValidationError?.(file, `最多 ${maxCount} 份附件`);
                break;
            }

            const message = validateFile?.(file, next) ?? null;
            if (message) {
                onValidationError?.(file, message);
                continue;
            }

            next = [...next, createFileUploadItem(file)];
            onFileAccepted?.(file);
        }

        if (maxCount !== undefined) {
            next = next.slice(0, maxCount);
        }
        onChange(next);
    }, [disabled, maxCount, onChange, onFileAccepted, onValidationError, validateFile, value]);

    const handleInputChange = (event: React.ChangeEvent<HTMLInputElement>) => {
        const files = Array.from(event.target.files ?? []);
        if (files.length > 0) {
            appendFiles(files);
        }
        event.target.value = '';
    };

    const handleDragOver = (event: DragEvent<HTMLElement>) => {
        event.preventDefault();
        if (!disabled) {
            setDragActive(true);
        }
    };

    const handleDragLeave = (event: DragEvent<HTMLElement>) => {
        event.preventDefault();
        setDragActive(false);
    };

    const handleDrop = (event: DragEvent<HTMLElement>) => {
        event.preventDefault();
        setDragActive(false);
        if (disabled) return;
        appendFiles(Array.from(event.dataTransfer.files ?? []));
    };

    const handleRemove = (id: string) => {
        onChange(value.filter((item) => item.id !== id));
    };

    const trigger = (
        <label
            htmlFor={disabled ? undefined : inputId}
            className={compact
                ? 'inline-flex size-5 cursor-pointer items-center justify-center rounded-full text-[var(--color-text-text-secondary,var(--app-text-secondary))] transition-colors hover:bg-[var(--color-cmpt-input,var(--app-surface-alt))]'
                : [
                    'flex cursor-pointer flex-col items-center gap-2 rounded-[8px] border border-dashed px-4 py-4 text-center transition-colors',
                    'border-[var(--color-line-border-subtle,var(--app-border))] bg-[var(--color-cmpt-input,var(--app-surface-alt))]',
                    disabled ? 'cursor-not-allowed opacity-60' : 'hover:border-[var(--color-line-border-primary,var(--app-text))]',
                    dragActive && !disabled ? 'border-[var(--color-line-border-primary,var(--app-text))]' : '',
                ].filter(Boolean).join(' ')}
            onDragOver={handleDragOver}
            onDragLeave={handleDragLeave}
            onDrop={handleDrop}
        >
            {compact ? <PaperclipIcon /> : (
                <>
                    <FileUploadIllustration />
                    <div className="text-[13px] font-medium text-[var(--app-text-secondary)]">{title}</div>
                    {description ? <div className="text-[12px] text-[var(--app-text-muted)]">{description}</div> : null}
                </>
            )}
        </label>
    );
    const uploadTrigger = renderTrigger ? renderTrigger({
        disabled: disabled || (maxCount !== undefined && value.length >= maxCount),
        onClick: () => inputRef.current?.click(),
        onDragOver: handleDragOver,
        onDragLeave: handleDragLeave,
        onDrop: handleDrop,
    }) : tooltip ? <GateTooltip label={tooltip} zIndex={tooltipZIndex}>{trigger}</GateTooltip> : trigger;

    const attachmentList = value.length > 0 ? (
        <ul className={[
            'm-0 flex max-w-full list-none flex-row flex-wrap items-start gap-2 self-start p-0 text-left',
            compact ? '' : 'mt-2',
        ].join(' ')}>
            {value.map((item) => (
                <li
                    key={item.id}
                    className={[
                        'flex max-w-full w-fit items-center justify-start gap-2 rounded-[99px] border border-solid border-[var(--color-line-border-subtle,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))] px-3 text-left',
                        compact
                            ? 'h-[28px] text-[14px] text-[var(--color-text-text-primary,var(--app-text))]'
                            : 'h-10 text-[13px] text-[var(--color-text-text-secondary,var(--app-text-secondary))]',
                    ].join(' ')}
                >
                    <span className={compact ? '[&>svg]:size-[14px]' : ''}>
                        <PaperclipIcon />
                    </span>
                    <span className="min-w-0 flex-1 truncate text-left leading-none" title={item.file.name}>
                        {item.file.name}
                    </span>
                    <button
                        type="button"
                        aria-label={"移除 " + item.file.name}
                        className="inline-flex size-7 shrink-0 items-center justify-center rounded-full text-[var(--app-text-muted)] transition-colors hover:bg-[var(--color-cmpt-input,var(--app-surface-alt))] hover:text-[var(--app-text)] disabled:cursor-not-allowed disabled:opacity-50"
                        disabled={disabled}
                        onClick={(event) => {
                            event.stopPropagation();
                            handleRemove(item.id);
                        }}
                    >
                        <RemoveIcon />
                    </button>
                </li>
            ))}
        </ul>
    ) : null;

    return (
        <div className={className}>
            <input
                ref={inputRef}
                id={inputId}
                type="file"
                hidden
                tabIndex={-1}
                aria-hidden="true"
                style={{ display: 'none' }}
                accept={accept}
                multiple={multiple}
                disabled={disabled}
                onChange={handleInputChange}
            />

            {compact ? (
                <>
                    {attachmentList}
                    {uploadTrigger}
                </>
            ) : (
                <>
                    {uploadTrigger}
                    {attachmentList}
                </>
            )}
        </div>
    );
}
