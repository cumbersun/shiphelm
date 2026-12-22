import '@/ui/detailSectionActionButton.css';
import { documentAddMenuStyles } from './documentAddMenuStyles';
import { useEffect, useRef, useState } from 'react';
import { Button, Input, Modal, showNotification, Tooltip } from '@gate/gate-ui';
import { InlineLoading, PopupMenu } from '@/ui';
import { IconAlertCircle, IconCircleCheck, IconFileText, IconInfoCircle, IconLink, IconPlus } from '@/ui/icons';
import { resolveLarkDocumentTitle, useCreateRequirementArtifactLinkMutation } from '@/api/requirementApi';
import { showErrorToast } from '@/utils/errorToast';
import type { ApiRequestError } from '@/utils/request';
import { validateArtifactLinkURL } from './work-item-execution-v5/artifactLinkValidation';

function isLarkDocumentURL(value: string) {
    try {
        const host = new URL(value).hostname.toLowerCase().replace(/\.$/, '');
        return host === 'feishu.cn' || host.endsWith('.feishu.cn') || host === 'feishu.com' || host.endsWith('.feishu.com') || host === 'larksuite.com' || host.endsWith('.larksuite.com');
    } catch {
        return false;
    }
}

type LarkRecognitionState = 'idle' | 'loading' | 'success' | 'keep-existing' | 'permission' | 'not-found' | 'timeout' | 'invalid-link';

function getLarkRecognitionErrorState(error: unknown): Exclude<LarkRecognitionState, 'idle' | 'loading' | 'success' | 'keep-existing'> {
    const apiCode = (error as ApiRequestError | undefined)?.apiCode?.toUpperCase();
    if (apiCode === 'LARK_DOCUMENT_PERMISSION_DENIED' || apiCode === '131006' || apiCode === '99991672') return 'permission';
    if (apiCode === 'LARK_DOCUMENT_TIMEOUT') return 'timeout';
    if (apiCode === 'LARK_DOCUMENT_NOT_FOUND') return 'not-found';
    if (apiCode === 'LARK_DOCUMENT_INVALID_LINK') return 'invalid-link';
    const message = error instanceof Error ? error.message.toLowerCase() : String(error).toLowerCase();
    if (message.includes('99991672') || message.includes('131006') || message.includes('access denied') || message.includes('permission')) return 'permission';
    if (message.includes('timeout') || message.includes('deadline exceeded') || message.includes('etimedout') || message.includes('504')) return 'timeout';
    if (message.includes('404') || message.includes('not found') || message.includes('does not exist') || message.includes('不存在') || message.includes('已删除') || message.includes('deleted')) return 'not-found';
    return 'invalid-link';
}

type DocumentAddActionProps = {
    uploading: boolean;
    onUpload: () => void;
    onCreated: () => Promise<unknown>;
    embeddedPreview: boolean;
};

export function RequirementDocumentAddAction({ reqId, ...props }: DocumentAddActionProps & { reqId: string }) {
    const createLinkMutation = useCreateRequirementArtifactLinkMutation(reqId);
    return <DocumentAddAction {...props} createLink={(title, url) => createLinkMutation.mutateAsync({ artifactType: 'FINAL', title, url })} />;
}

export function isProjectLarkDocumentLink(value: string) {
    try {
        const url = new URL(value);
        return url.protocol === 'https:' && !url.username && !url.password && !url.port
            && isLarkDocumentURL(value) && /^\/(docx|docs|wiki|sheets|base|slides)\/[^/]+/.test(url.pathname);
    } catch {
        return false;
    }
}

export function DocumentAddAction({ uploading, onUpload, onCreated, embeddedPreview, createLink, projectLarkOnly = false, disabled = false }: DocumentAddActionProps & {
    createLink: (title: string, url: string) => Promise<unknown>;
    projectLarkOnly?: boolean;
    disabled?: boolean;
}) {
    const [creating, setCreating] = useState(false);
    const createInFlight = useRef(false);
    const [linkDialogOpen, setLinkDialogOpen] = useState(false);
    const [linkTitle, setLinkTitle] = useState('');
    const [linkURL, setLinkURL] = useState('');
    const [linkTitleError, setLinkTitleError] = useState('');
    const [linkError, setLinkError] = useState('');
    const [resolvingLarkTitle, setResolvingLarkTitle] = useState(false);
    const [larkRecognitionState, setLarkRecognitionState] = useState<LarkRecognitionState>('idle');
    const [resolvedLarkTitle, setResolvedLarkTitle] = useState('');
    const [resolveRetry, setResolveRetry] = useState(0);

    useEffect(() => {
        if (!linkDialogOpen || !(projectLarkOnly ? isProjectLarkDocumentLink(linkURL) : isLarkDocumentURL(linkURL))) {
            setResolvingLarkTitle(false);
            setLarkRecognitionState('idle');
            setResolvedLarkTitle('');
            return undefined;
        }
        let cancelled = false;
        const timer = window.setTimeout(async () => {
            setResolvingLarkTitle(true);
            setLarkRecognitionState('loading');
            setLinkError('');
            try {
                const result = await resolveLarkDocumentTitle(linkURL.trim());
                if (!cancelled) {
                    const resolvedTitle = result.title.trim();
                    setResolvedLarkTitle(resolvedTitle);
                    if (linkTitle.trim()) {
                        setLarkRecognitionState('keep-existing');
                    } else if (resolvedTitle) {
                        setLinkTitle(resolvedTitle);
                        setLarkRecognitionState('success');
                    } else {
                        setLarkRecognitionState('invalid-link');
                    }
                }
            } catch (error) {
                if (!cancelled) setLarkRecognitionState(getLarkRecognitionErrorState(error));
            } finally {
                if (!cancelled) setResolvingLarkTitle(false);
            }
        }, 350);
        return () => {
            cancelled = true;
            window.clearTimeout(timer);
        };
    }, [linkDialogOpen, linkURL, resolveRetry, projectLarkOnly]);

    const useResolvedLarkTitle = () => {
        if (!resolvedLarkTitle) return;
        setLinkTitle(resolvedLarkTitle);
        setLarkRecognitionState('success');
    };

    const renderLarkRecognitionStatus = () => {
        if (!isLarkDocumentURL(linkURL) || larkRecognitionState === 'idle') return null;
        const status = {
            loading: { icon: <span className="size-3.5 animate-spin rounded-full border-2 border-solid border-[var(--color-function-info,#1677ff)] border-t-transparent" />, text: '正在识别飞书文档名称...', className: 'text-[var(--color-text-text-secondary,#84888c)]' },
            success: { icon: <IconCircleCheck size={16} />, text: '已自动识别飞书文档名称，可修改', className: 'text-[var(--color-function-success,#2bc235)]' },
            'keep-existing': { icon: <IconInfoCircle size={16} />, text: <>识别到飞书文档名称「{resolvedLarkTitle}」 <button type="button" className="ml-1 text-[var(--color-function-info,#1677ff)]" onClick={useResolvedLarkTitle}>使用</button></>, className: 'text-[var(--color-text-text-secondary,#84888c)]' },
            permission: { icon: <IconAlertCircle size={16} />, text: '无该文档的访问权限，无法识别名称，请手动填写', className: 'text-[var(--color-function-warning,#fa8c16)]' },
            'not-found': { icon: <IconAlertCircle size={16} />, text: '文档不存在或已删除，请检查链接地址', className: 'text-[var(--color-function-error,#ff4d4f)]' },
            timeout: { icon: <IconAlertCircle size={16} />, text: <>名称识别超时，请手动填写或 <button type="button" className="text-[var(--color-function-info,#1677ff)]" onClick={() => setResolveRetry((value) => value + 1)}>重试</button></>, className: 'text-[var(--color-function-warning,#fa8c16)]' },
            'invalid-link': { icon: <IconAlertCircle size={16} />, text: '无效的链接，请检查链接地址', className: 'text-[var(--color-function-error,#ff4d4f)]' },
        }[larkRecognitionState];
        return <div role="status" className={`flex items-center gap-2 text-[12px] leading-4 ${status.className}`}>{status.icon}<span>{status.text}</span></div>;
    };
    const handleCreateLink = async () => {
        if (createInFlight.current || resolvingLarkTitle || disabled) {
            showNotification({ type: 'warning', message: '正在添加链接' });
            return;
        }
        const title = linkTitle.trim();
        if (!projectLarkOnly && !title && !isLarkDocumentURL(linkURL)) {
            setLinkTitleError('请输入链接名称');
            return;
        }
        const validation = validateArtifactLinkURL(linkURL);
        if (!validation.ok) {
            setLinkError(validation.message);
            return;
        }
        if (projectLarkOnly && !isProjectLarkDocumentLink(validation.url)) {
            setLinkError('请输入有效的飞书或 Lark HTTPS 链接');
            return;
        }
        setLinkError('');
        setLinkTitleError('');
        createInFlight.current = true;
        setCreating(true);
        try {
            await createLink(title, validation.url);
            await onCreated();
            setLinkDialogOpen(false);
            setLinkTitle('');
            setLinkURL('');
            setLinkError('');
            setLinkTitleError('');
            showNotification({ type: 'success', message: '链接已添加' });
        } catch (error) {
            showErrorToast(error, '添加链接失败');
        } finally {
            createInFlight.current = false;
            setCreating(false);
        }
    };

    return (
        <>
            <Tooltip label={uploading ? '正在上传...' : '文档操作'}><span className="inline-flex">
            <PopupMenu>
                <PopupMenu.Trigger>
                    <button
                        type="button"
                        className="detail-section-action-button"
                        aria-label="文档操作"
                        disabled={disabled || uploading || creating}
                    >
                        {uploading ? <InlineLoading /> : <IconPlus size={16} aria-hidden />}
                    </button>
                </PopupMenu.Trigger>
                <PopupMenu.Content
                    size="sm"
                    classNames={{
                        ...documentAddMenuStyles,
                        content: documentAddMenuStyles.content + " after:mt-2 after:block after:border-0 after:border-t after:border-solid after:border-[var(--color-line-divider-strong,#f2f3f4)] after:px-0 after:pb-1 after:pt-4 after:text-[12px] after:font-normal after:leading-4 after:text-[var(--color-text-text-tertiary,#a0a3a7)] " + (projectLarkOnly ? "after:content-['资源挂在本项目上，由人手动添加']" : "after:content-['资源挂在本需求上，由人手动添加']"),
                    }}
                    menu={[
                        {
                            key: 'upload-file',
                            label: '上传文档',
                            icon: <IconFileText size={16} aria-hidden />,
                            disabled: uploading,
                            onClick: () => {
                                onUpload();
                            },
                        },
                        {
                            key: 'add-link',
                            label: '添加链接',
                            icon: <IconLink size={16} aria-hidden />,
                            disabled: uploading || creating,
                            onClick: () => {
                                setLinkError('');
                                setLinkTitleError('');
                                setLinkDialogOpen(true);
                            },
                        },
                    ]}
                />
            </PopupMenu>
            </span></Tooltip>
            <Modal
                opened={linkDialogOpen}
                title="添加链接"
                type="sm"
                onClose={() => {
                    if (!creating) {
                        setLinkDialogOpen(false);
                        setLinkError('');
                        setLinkTitleError('');
                    }
                }}
                closeOnClickOutside={!creating}
                closeOnEscape={!creating}
                zIndex={embeddedPreview ? 1100 : undefined}
            >
                <div className="flex flex-col gap-4">
                    <label className="flex flex-col gap-1">
                        <span className="text-[14px] text-[var(--color-text-text-primary,var(--app-text))]">
                            {!isLarkDocumentURL(linkURL) && <span className="mr-1 text-[var(--function-error,var(--app-danger))]">*</span>}
                            链接名称{isLarkDocumentURL(linkURL) ? '（飞书链接将自动识别）' : ''}
                        </span>
                        <Input
                            value={linkTitle}
                            maxLength={512}
                            invalid={Boolean(linkTitleError)}
                            error={Boolean(linkTitleError)}
                            aria-invalid={Boolean(linkTitleError)}
                            placeholder={isLarkDocumentURL(linkURL) ? (resolvingLarkTitle ? '正在识别飞书文档名称...' : '飞书链接自动识别名称') : '请输入链接名称'}
                            onChange={(event) => {
                                setLinkTitle(event.currentTarget.value);
                                if (linkTitleError) setLinkTitleError('');
                            }}
                        />
                        {renderLarkRecognitionStatus()}
                        {linkTitleError ? (
                            <span
                                role="alert"
                                className="text-[12px] font-normal leading-[1.3] text-[var(--color-function-error,var(--app-danger))]"
                            >
                                {linkTitleError}
                            </span>
                        ) : null}
                    </label>
                    <label className="flex flex-col gap-1">
                        <span className="text-[14px] text-[var(--color-text-text-primary,var(--app-text))]">
                            <span className="mr-1 text-[var(--function-error,var(--app-danger))]">*</span>
                            链接地址
                        </span>
                        <Input
                            autoFocus
                            value={linkURL}
                            maxLength={2048}
                            invalid={Boolean(linkError)}
                            error={Boolean(linkError)}
                            aria-invalid={Boolean(linkError)}
                            placeholder={projectLarkOnly ? "粘贴飞书或 Lark 文档链接" : "https://example.com/document"}
                            onChange={(event) => {
                                setLinkURL(event.currentTarget.value);
                                if (linkError) setLinkError('');
                            }}
                            onKeyDown={(event) => {
                                if (event.key === 'Enter' && !creating) void handleCreateLink();
                            }}
                        />
                        {linkError ? (
                            <span
                                role="alert"
                                className="text-[12px] font-normal leading-[1.3] text-[var(--color-function-error,var(--app-danger))]"
                            >
                                {linkError}
                            </span>
                        ) : null}
                    </label>
                </div>
                <Modal.Footer>
                    <div className="flex w-full justify-end gap-3">
                        <Button
                            type="secondary"
                            disabled={creating}
                            onClick={() => {
                                setLinkDialogOpen(false);
                                setLinkError('');
                                setLinkTitleError('');
                            }}
                        >
                            取消
                        </Button>
                        <Button
                            type="primary"
                            loading={creating || resolvingLarkTitle}
                            disabled={!linkURL.trim() || resolvingLarkTitle || (!projectLarkOnly && !isLarkDocumentURL(linkURL) && !linkTitle.trim())}
                            onClick={() => void handleCreateLink()}
                        >
                            添加
                        </Button>
                    </div>
                </Modal.Footer>
            </Modal>
        </>
    );
}
