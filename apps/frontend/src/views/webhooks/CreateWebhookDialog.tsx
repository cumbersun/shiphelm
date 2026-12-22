import { useEffect, useState } from 'react';
import { Alert, Button, Input } from '@gate/gate-ui';
import { Dialog } from '@/ui';
import { useCreateUserWebhookMutation } from '@/api/userWebhookApi';
import { isLarkBotUrl } from './larkUrl';
import * as copy from './webhookCopy';

export interface CreateWebhookDialogProps {
    open: boolean;
    onClose: () => void;
    /** 平台生成的签名密钥只在这一次出现，交给页面弹一次性展示框。 */
    onCreatedSecret: (secret: string) => void;
}

/**
 * 新建 Webhook：**只要名字和地址**（D22）。
 *
 * 为什么不在这里选事件：对标 GitLab——先把 webhook 建出来，再决定订阅什么。
 * 把事件塞进创建流程会让这一步变长，而"推什么"值得单独认真挑一次。
 * 建出来是 0 个事件的状态，列表上用醒目的 "未订阅事件 0/36" 提醒他还没选。
 */
export function CreateWebhookDialog({ open, onClose, onCreatedSecret }: CreateWebhookDialogProps) {
    const createMutation = useCreateUserWebhookMutation();
    const [name, setName] = useState('');
    const [url, setUrl] = useState('');
    const [nameError, setNameError] = useState('');
    const [urlError, setUrlError] = useState('');
    const [formError, setFormError] = useState('');

    useEffect(() => {
        if (!open) return;
        setName('');
        setUrl('');
        setNameError('');
        setUrlError('');
        setFormError('');
    }, [open]);

    const submit = async () => {
        const trimmedName = name.trim();
        const trimmedUrl = url.trim();
        setNameError('');
        setUrlError('');
        setFormError('');
        if (!trimmedName) {
            setNameError('请填写名称');
            return;
        }
        // 只做形状校验，不探测可达性：接收端可能还没部署，建完再上线是正常顺序。
        if (!/^https?:\/\/.+/i.test(trimmedUrl)) {
            setUrlError('请填写完整的 http(s) 地址');
            return;
        }
        try {
            const created = await createMutation.mutateAsync({ name: trimmedName, url: trimmedUrl });
            if (created.secret) onCreatedSecret(created.secret);
            onClose();
        } catch (error) {
            // 字段级错误留在弹窗里：关掉再弹 toast 用户就得从头填一遍。
            setFormError(error instanceof Error ? error.message : '创建失败，请稍后重试');
        }
    };

    return (
        <Dialog open={open} onOpenChange={(next) => { if (!next && !createMutation.isPending) onClose(); }}>
            <Dialog.Content title={copy.CREATE_DIALOG_TITLE} type="md" withCloseButton closeOnClickOutside={!createMutation.isPending}>
                <Dialog.Body className="flex flex-col gap-4">
                    {formError ? <Alert type="error" title="创建失败">{formError}</Alert> : null}

                    <label className="flex flex-col gap-1.5 text-[13px]">
                        {copy.NAME_LABEL}
                        <Input value={name} placeholder={copy.NAME_PLACEHOLDER} onChange={(e) => setName(e.target.value)} />
                        {nameError ? <span className="text-[12px] text-[var(--color-text-text-error,var(--app-danger))]">{nameError}</span> : null}
                    </label>

                    <label className="flex flex-col gap-1.5 text-[13px]">
                        {copy.URL_LABEL}
                        <Input value={url} placeholder={copy.URL_PLACEHOLDER} onChange={(e) => setUrl(e.target.value)} />
                        <span className="text-[12px] leading-5 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">{copy.URL_HINT}</span>
                        {/*
                          粘上 Lark 群机器人地址的**那一刻**就告诉用户会按 Lark 消息推——
                          等建完再说就晚了。这里只是提示，真正决定格式的是后端同一条规则；
                          建完之后列表行上显示的是服务端返回的真值。
                        */}
                        {isLarkBotUrl(url) ? (
                            <span className="text-[12px] leading-5 text-[var(--color-text-text-success,#2ba471)]">
                                {copy.CREATE_LARK_DETECTED}
                            </span>
                        ) : null}
                        {urlError ? <span className="text-[12px] text-[var(--color-text-text-error,var(--app-danger))]">{urlError}</span> : null}
                    </label>

                    <div className="flex flex-col gap-2 rounded-[8px] bg-[var(--color-bg-secondary,var(--app-surface-alt))] p-4 text-[12px] leading-5 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                        <span>{copy.CREATE_EVENTS_NOTE}</span>
                        <span>{copy.CREATE_SECRET_NOTE}</span>
                    </div>
                </Dialog.Body>
                <Dialog.Footer className="!flex !justify-end !gap-3">
                    <Button type="secondary" size="sm" disabled={createMutation.isPending} onClick={onClose}>取消</Button>
                    <Button type="primary" size="sm" loading={createMutation.isPending} onClick={() => void submit()}>创建</Button>
                </Dialog.Footer>
            </Dialog.Content>
        </Dialog>
    );
}
