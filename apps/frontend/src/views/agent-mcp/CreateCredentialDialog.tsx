import { useEffect, useState } from 'react';
import { Alert, Button, Input, Radio, RadioGroup } from '@/ui/compat';
import { Dialog } from '@/ui';
import { getApiErrorCode } from '@/utils/request';
import {
    AGENT_MCP_CREDENTIAL_DEFAULT_EXPIRY_DAYS,
    AGENT_MCP_CREDENTIAL_EXPIRY_OPTIONS,
    AGENT_MCP_CREDENTIAL_LIMIT,
    MCP_PERSONAL_TOKEN_MAX_NAME_LENGTH,
    redactMcpTokenText,
    useCreateAgentMcpCredentialMutation,
    type AgentMcpCredentialExpiryDays,
    type AgentMcpCredentialSecretResponse,
} from '@/api/agentMcpCredentialApi';

export interface CreateCredentialDialogProps {
    open: boolean;
    onClose: () => void;
    onCreated: (result: AgentMcpCredentialSecretResponse) => void;
}

export function CreateCredentialDialog({ open, onClose, onCreated }: CreateCredentialDialogProps) {
    const [name, setName] = useState('');
    const [spaceScopeText, setSpaceScopeText] = useState('');
    const [expiresInDays, setExpiresInDays] = useState<AgentMcpCredentialExpiryDays>(AGENT_MCP_CREDENTIAL_DEFAULT_EXPIRY_DAYS);
    const [nameError, setNameError] = useState('');
    const [formError, setFormError] = useState('');
    const createMutation = useCreateAgentMcpCredentialMutation();

    useEffect(() => {
        if (open) {
            setName('');
            setSpaceScopeText('');
            setExpiresInDays(AGENT_MCP_CREDENTIAL_DEFAULT_EXPIRY_DAYS);
            setNameError('');
            setFormError('');
        }
    }, [open]);

    const submit = async () => {
        const trimmed = name.trim();
        if (!trimmed) {
            setNameError('请输入 Token 名称');
            return;
        }
        if (trimmed.length > MCP_PERSONAL_TOKEN_MAX_NAME_LENGTH) {
            setNameError(`名称不超过 ${MCP_PERSONAL_TOKEN_MAX_NAME_LENGTH} 个字符`);
            return;
        }

        const spaceIDs = spaceScopeText
            .split(/[,，\s]+/)
            .map((part) => part.trim())
            .filter(Boolean);

        try {
            setNameError('');
            setFormError('');
            const result = await createMutation.mutateAsync({
                name: trimmed,
                space_ids: spaceIDs.length > 0 ? spaceIDs : undefined,
                expires_in_days: expiresInDays,
            });
            onCreated(result);
        } catch (error) {
            const code = getApiErrorCode(error);
            if (code === 'TOKEN_LIMIT_REACHED') {
                setFormError(`活跃个人 Token 已达 ${AGENT_MCP_CREDENTIAL_LIMIT} 个上限，请先撤销不再使用的 Token。`);
                return;
            }
            if (code === 'SPACE_ACCESS_DENIED') {
                setFormError('指定的空间 ID 超出当前账号授权范围，请核对后重试。');
                return;
            }
            const rawMessage = error instanceof Error ? error.message : '创建失败，请稍后重试';
            setFormError(redactMcpTokenText(rawMessage));
        }
    };

    return (
        <Dialog open={open} onOpenChange={(next) => { if (!next && !createMutation.isPending) onClose(); }}>
            <Dialog.Content
                title="创建 MCP 个人 Token"
                type="md"
                withCloseButton
                closeOnClickOutside={!createMutation.isPending}
                closeOnEscape={!createMutation.isPending}
                styles={{ overlay: { background: 'var(--color-bg-mask,rgba(0,0,0,0.5))' } }}
            >
                <Dialog.Body className="flex flex-col gap-5">
                    <p className="m-0 text-[12px] leading-5 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                        个人 Token 专用于 <code className="font-mono">shiphelm-mcp-server</code> 鉴权，明文仅在创建成功时展示一次。
                        每人最多保留 {AGENT_MCP_CREDENTIAL_LIMIT} 个活跃 Token。
                    </p>
                    {formError ? <Alert type="error" title="创建失败">{formError}</Alert> : null}

                    <label className="flex flex-col gap-2" htmlFor="agent-mcp-credential-name">
                        <span className="text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">
                            <span className="text-[var(--color-function-error,var(--app-danger))]">*</span> 名称
                        </span>
                        <Input
                            id="agent-mcp-credential-name"
                            autoFocus
                            value={name}
                            placeholder="例如：My Cursor / Work Laptop"
                            maxLength={MCP_PERSONAL_TOKEN_MAX_NAME_LENGTH}
                            aria-invalid={Boolean(nameError)}
                            onChange={(event) => {
                                setName(event.currentTarget.value);
                                if (nameError) setNameError('');
                            }}
                        />
                        {nameError ? (
                            <span role="alert" className="text-[12px] text-[var(--color-function-error,var(--app-danger))]">{nameError}</span>
                        ) : null}
                    </label>

                    <label className="flex flex-col gap-2" htmlFor="agent-mcp-space-ids">
                        <span className="text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">
                            限定空间 ID（可选）
                        </span>
                        <Input
                            id="agent-mcp-space-ids"
                            value={spaceScopeText}
                            placeholder="留空表示继承当前账号全部授权空间；多个 ID 用逗号分隔"
                            onChange={(event) => setSpaceScopeText(event.currentTarget.value)}
                        />
                    </label>

                    <fieldset className="m-0 flex flex-col gap-2 border-0 p-0">
                        <legend className="mb-2 text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">有效期</legend>
                        <RadioGroup value={String(expiresInDays)} onChange={(value) => setExpiresInDays(Number(value) as AgentMcpCredentialExpiryDays)}>
                            <div className="flex flex-wrap gap-2">
                                {AGENT_MCP_CREDENTIAL_EXPIRY_OPTIONS.map((days) => (
                                    <label key={days} className={`flex cursor-pointer items-center gap-2 rounded-[8px] border border-solid px-3 py-2 text-[13px] transition-colors ${expiresInDays === days ? 'border-[var(--color-text-text-primary,var(--app-text))] bg-[var(--color-cmpt-input,var(--app-surface-alt))]' : 'border-[var(--color-line-divider-strong,var(--app-border))] bg-[var(--color-bg-primary,var(--app-surface))]'}`}>
                                        <Radio value={String(days)} />
                                        {days} 天
                                    </label>
                                ))}
                            </div>
                        </RadioGroup>
                    </fieldset>
                </Dialog.Body>
                <Dialog.Footer className="!flex !justify-end !gap-3">
                    <Button type="secondary" size="sm" disabled={createMutation.isPending} onClick={onClose}>取消</Button>
                    <Button type="primary" size="sm" loading={createMutation.isPending} onClick={() => void submit()}>创建</Button>
                </Dialog.Footer>
            </Dialog.Content>
        </Dialog>
    );
}
