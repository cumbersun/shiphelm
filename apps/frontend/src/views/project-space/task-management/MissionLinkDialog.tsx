import { useRef, useState } from 'react';
import { Button, Input, Modal } from '@gate/gate-ui';
import { validateArtifactLinkURL } from '@/views/requirement-lifecycle/work-item-execution-v5/artifactLinkValidation';

/** 与 Work Item 使用同款弹窗，任务接口由调用方提供。关闭时卸载以清理草稿。 */
export function MissionLinkDialog({ onClose, onSubmit }: { onClose: () => void; onSubmit: (name: string, url: string) => Promise<void> }) {
    const [linkTitle, setLinkTitle] = useState('');
    const [linkURL, setLinkURL] = useState('');
    const [linkTitleError, setLinkTitleError] = useState('');
    const [linkError, setLinkError] = useState('');
    const [pending, setPending] = useState(false);
    const lock = useRef(false);
    const handleCreateLink = async () => {
        if (lock.current) return;
        const title = linkTitle.trim();
        if (!title) { setLinkTitleError('请输入链接名称'); return; }
        const validation = validateArtifactLinkURL(linkURL);
        if (!validation.ok) { setLinkError(validation.message); return; }
        lock.current = true;
        setPending(true);
        setLinkError('');
        try {
            await onSubmit(title, validation.url);
            onClose();
        } catch (error) {
            setLinkError(error instanceof Error ? error.message : '添加链接失败');
        } finally {
            lock.current = false;
            setPending(false);
        }
    };
    return (
            <Modal
                opened={true}
                title="添加链接"
                type="sm"
                onClose={() => {
                    if (!pending) {
                        onClose();
                        setLinkError('');
                        setLinkTitleError('');
                    }
                }}
                closeOnClickOutside={!pending}
                closeOnEscape={!pending}
                zIndex={1300}
            >
                <div className="flex flex-col gap-4">
                    <label className="flex flex-col gap-1">
                        <span className="text-[14px] text-[var(--color-text-text-primary,var(--app-text))]">
                            <span className="mr-1 text-[var(--function-error,var(--app-danger))]">*</span>
                            链接名称
                        </span>
                        <Input
                            aria-label="链接名称"
                            value={linkTitle}
                            maxLength={512}
                            invalid={Boolean(linkTitleError)}
                            error={Boolean(linkTitleError)}
                            aria-invalid={Boolean(linkTitleError)}
                            placeholder="请输入链接名称"
                            onChange={(event) => {
                                setLinkTitle(event.currentTarget.value);
                                if (linkTitleError) setLinkTitleError('');
                            }}
                        />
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
                            aria-label="链接地址"
                            value={linkURL}
                            maxLength={2048}
                            invalid={Boolean(linkError)}
                            error={Boolean(linkError)}
                            aria-invalid={Boolean(linkError)}
                            placeholder="https://example.com/document"
                            onChange={(event) => {
                                setLinkURL(event.currentTarget.value);
                                if (linkError) setLinkError('');
                            }}
                            onKeyDown={(event) => {
                                if (event.key === 'Enter' && !pending) void handleCreateLink();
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
                            disabled={pending}
                            onClick={() => {
                                onClose();
                                setLinkError('');
                                setLinkTitleError('');
                            }}
                        >
                            取消
                        </Button>
                        <Button
                            type="primary"
                            loading={pending}
                            disabled={pending || !linkURL.trim() || !linkTitle.trim()}
                            onClick={() => void handleCreateLink()}
                        >
                            添加
                        </Button>
                    </div>
                </Modal.Footer>
            </Modal>
    );
}
