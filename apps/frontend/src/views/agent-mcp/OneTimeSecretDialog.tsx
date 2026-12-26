import { useState } from 'react';
import { Alert, Button } from '@/ui/compat';
import { IconCopy as Copy } from '@/ui/icons';
import { Dialog } from '@/ui';
import type { AgentMcpConnection } from '@/api/agentMcpCatalogApi';
import type { AgentMcpCredentialSecretResponse } from '@/api/agentMcpCredentialApi';
import { ClientConfigPanel } from './ClientConfigPanel';
import type { McpClientId } from './clientPresets';
import { copyText } from './copyText';

export interface OneTimeSecretDialogProps {
    result: AgentMcpCredentialSecretResponse | null;
    connection?: AgentMcpConnection | null;
    client: McpClientId;
    onClientChange: (id: McpClientId) => void;
    onClose: () => void;
}

/**
 * 一次性 Token 明文弹窗。刻意做成不可误关：遮罩点击、Esc、右上角关闭全部关闭，
 * 唯一出口是「我已保存」；用户什么都没复制过时再确认一次。
 * 关闭后父组件立刻清空内存里的 Token，刷新页面也无法再次获取。
 */
export function OneTimeSecretDialog({ result, connection, client, onClientChange, onClose }: OneTimeSecretDialogProps) {
    const [copiedAnything, setCopiedAnything] = useState(false);
    const [confirming, setConfirming] = useState(false);

    const close = () => {
        setCopiedAnything(false);
        setConfirming(false);
        onClose();
    };

    const handleSaved = () => {
        if (!copiedAnything && !confirming) {
            setConfirming(true);
            return;
        }
        close();
    };

    const isRotation = Boolean(result?.revoked_token_id);

    return (
        <Dialog open={Boolean(result)} onOpenChange={() => {}}>
            <Dialog.Content
                title={isRotation ? '保存轮换后的新 MCP Token' : '保存你的 MCP 个人 Token'}
                type="lg"
                withCloseButton={false}
                closeOnClickOutside={false}
                closeOnEscape={false}
                styles={{ overlay: { background: 'var(--color-bg-mask,rgba(0,0,0,0.5))' } }}
            >
                <Dialog.Body>
                    {result ? (
                        <div className="flex flex-col gap-4">
                            <Alert
                                type="warning"
                                title="Token 明文仅展示这一次"
                            >
                                {isRotation
                                    ? '旧 Token 已立即撤销。关闭本弹窗后无法再次查看或恢复新 Token 明文，请立即复制到你的 IDE 配置中。'
                                    : '关闭本弹窗后无法再次查看或恢复明文，列表中只会保留脱敏前缀。如需更换请使用轮换或撤销后重建。'}
                            </Alert>
                            <div className="flex flex-wrap items-center gap-3 rounded-[8px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-[var(--color-cmpt-input,var(--app-surface-alt))] px-4 py-3">
                                <code
                                    data-testid="mcp-one-time-token"
                                    className="min-w-0 flex-1 overflow-x-auto whitespace-nowrap font-mono text-[13px] text-[var(--color-text-text-primary,var(--app-text))]"
                                >
                                    {result.token}
                                </code>
                                <Button
                                    type="secondary"
                                    size="sm"
                                    leftSection={<Copy size={14} stroke={1.5} />}
                                    onClick={() => void copyText(result.token, '已复制 MCP Token').then((ok) => {
                                        if (ok) {
                                            setCopiedAnything(true);
                                            setConfirming(false);
                                        }
                                    })}
                                >
                                    复制 Token
                                </Button>
                            </div>
                            <div
                                onCopyCapture={() => setCopiedAnything(true)}
                                onClickCapture={(event) => {
                                    if ((event.target as HTMLElement).closest('button')) setCopiedAnything(true);
                                }}
                            >
                                <ClientConfigPanel
                                    connection={connection}
                                    selected={client}
                                    onSelect={onClientChange}
                                    secret={result.token}
                                />
                            </div>
                        </div>
                    ) : null}
                </Dialog.Body>
                <Dialog.Footer className="!flex !items-center !justify-end !gap-3">
                    {confirming ? (
                        <span role="alert" className="text-[12px] text-[var(--color-function-error,var(--app-danger))]">
                            你还没有复制 Token 或配置片段，关闭后将无法再次查看。确定关闭？
                        </span>
                    ) : null}
                    <Button type="primary" size="sm" onClick={handleSaved}>
                        {confirming ? '确认已保存' : '我已保存'}
                    </Button>
                </Dialog.Footer>
            </Dialog.Content>
        </Dialog>
    );
}
