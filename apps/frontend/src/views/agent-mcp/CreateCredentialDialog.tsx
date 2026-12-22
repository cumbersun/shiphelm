import { useEffect, useState } from 'react';
import { Alert, Button, Input, Radio, RadioGroup } from '@gate/gate-ui';
import { Dialog } from '@/ui';
import { getApiErrorCode } from '@/utils/request';
import {
    AGENT_MCP_CREDENTIAL_DEFAULT_EXPIRY_DAYS,
    AGENT_MCP_CREDENTIAL_EXPIRY_OPTIONS,
    AGENT_MCP_CREDENTIAL_LIMIT,
    useCreateAgentMcpCredentialMutation,
    type AgentMcpCredentialExpiryDays,
    type AgentMcpCredentialScope,
    type AgentMcpCredentialSecretResponse,
} from '@/api/agentMcpCredentialApi';

type CredentialAccess = 'read' | 'write';

export interface CreateCredentialDialogProps {
    open: boolean;
    onClose: () => void;
    onCreated: (result: AgentMcpCredentialSecretResponse) => void;
}

/** 创建后权限与有效期都不可修改，也没有续期，所以这里的默认值要保守：只读 + 90 天。 */
export function CreateCredentialDialog({ open, onClose, onCreated }: CreateCredentialDialogProps) {
    const [name, setName] = useState('');
    const [access, setAccess] = useState<CredentialAccess>('read');
    const [expiresInDays, setExpiresInDays] = useState<AgentMcpCredentialExpiryDays>(AGENT_MCP_CREDENTIAL_DEFAULT_EXPIRY_DAYS);
    const [nameError, setNameError] = useState('');
    const [formError, setFormError] = useState('');
    const createMutation = useCreateAgentMcpCredentialMutation();

    useEffect(() => {
        if (open) {
            setName('');
            setAccess('read');
            setExpiresInDays(AGENT_MCP_CREDENTIAL_DEFAULT_EXPIRY_DAYS);
            setNameError('');
            setFormError('');
        }
    }, [open]);

    const submit = async () => {
        const trimmed = name.trim();
        if (!trimmed) {
            setNameError('请输入名称');
            return;
        }
        if (trimmed.length > 50) {
            setNameError('名称不超过 50 个字符');
            return;
        }
        if (!/^[\p{L}\p{N} _-]+$/u.test(trimmed)) {
            setNameError('只能使用中英文、数字、空格、- 和 _');
            return;
        }

        const scopes: AgentMcpCredentialScope[] = access === 'write'
            ? ['codrive:read', 'codrive:write']
            : ['codrive:read'];
        try {
            setNameError('');
            setFormError('');
            const result = await createMutation.mutateAsync({
                name: trimmed,
                scopes,
                expires_in_days: expiresInDays,
            });
            onCreated(result);
        } catch (error) {
            // 字段级错误必须留在弹窗里：关掉弹窗再弹 toast，用户就得从头填一遍。
            const code = getApiErrorCode(error);
            if (code === 'CREDENTIAL_NAME_DUPLICATED') {
                setNameError('该名称已被使用，换一个名字');
                return;
            }
            if (code === 'CREDENTIAL_LIMIT_REACHED') {
                setFormError(`最多只能保留 ${AGENT_MCP_CREDENTIAL_LIMIT} 个访问凭证，请先删除不再使用的凭证。`);
                return;
            }
            setFormError(error instanceof Error ? error.message : '创建失败，请稍后重试');
        }
    };

    return (
        <Dialog open={open} onOpenChange={(next) => { if (!next && !createMutation.isPending) onClose(); }}>
            <Dialog.Content
                title="创建访问凭证"
                type="md"
                withCloseButton
                closeOnClickOutside={!createMutation.isPending}
                closeOnEscape={!createMutation.isPending}
                styles={{ overlay: { background: 'var(--color-bg-mask,rgba(0,0,0,0.5))' } }}
            >
                <Dialog.Body className="flex flex-col gap-5">
                    <p className="m-0 text-[12px] leading-5 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">
                        创建后权限和有效期不可修改；Secret 只在创建成功时展示一次。
                        每人最多 {AGENT_MCP_CREDENTIAL_LIMIT} 个有到期时间的凭证，升级前创建的永久凭证不计入。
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
                            placeholder="例如：My Codex"
                            maxLength={50}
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

                    <fieldset className="m-0 flex flex-col gap-2 border-0 p-0">
                        <legend className="mb-2 text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">权限</legend>
                        <RadioGroup value={access} onChange={(value) => setAccess(value as CredentialAccess)}>
                            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                                <label className={`flex cursor-pointer items-start gap-3 rounded-[8px] border border-solid p-3 transition-colors ${access === 'read' ? 'border-[var(--color-text-text-primary,var(--app-text))] bg-[var(--color-cmpt-input,var(--app-surface-alt))]' : 'border-transparent bg-[var(--color-cmpt-input,var(--app-surface-alt))]'}`}>
                                    <Radio value="read" />
                                    <span className="flex flex-col gap-1">
                                        <span className="text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">只读</span>
                                        <span className="text-[12px] leading-5 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">查询需求、项目和上下文</span>
                                    </span>
                                </label>
                                <label className={`flex cursor-pointer items-start gap-3 rounded-[8px] border border-solid p-3 transition-colors ${access === 'write' ? 'border-[var(--color-text-text-primary,var(--app-text))] bg-[var(--color-cmpt-input,var(--app-surface-alt))]' : 'border-transparent bg-[var(--color-cmpt-input,var(--app-surface-alt))]'}`}>
                                    <Radio value="write" />
                                    <span className="flex flex-col gap-1">
                                        <span className="text-[13px] font-medium text-[var(--color-text-text-primary,var(--app-text))]">读写</span>
                                        <span className="text-[12px] leading-5 text-[var(--color-text-text-secondary,var(--app-text-secondary))]">包含需要确认的写操作</span>
                                    </span>
                                </label>
                            </div>
                        </RadioGroup>
                    </fieldset>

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
