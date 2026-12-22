import { useState } from 'react';
import { Alert, Button } from '@gate/gate-ui';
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
 * 一次性 Secret 弹窗。刻意做成不可误关：遮罩点击、Esc、右上角关闭全部关闭，
 * 唯一出口是「我已保存」；用户什么都没复制过时再确认一次。
 * 关闭后父组件立刻清空内存里的 Secret，刷新页面也找不回来。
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

    return (
        <Dialog open={Boolean(result)} onOpenChange={() => {}}>
            <Dialog.Content
                title="保存你的 Secret"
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
                                title="Secret 仅展示一次"
                            >
                                关闭后无法再次查看或恢复。需要更换时请删除该凭证并重新创建。
                            </Alert>
                            <div className="flex flex-wrap items-center gap-3 rounded-[8px] border border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-[var(--color-cmpt-input,var(--app-surface-alt))] px-4 py-3">
                                <code className="min-w-0 flex-1 overflow-x-auto whitespace-nowrap font-mono text-[13px] text-[var(--color-text-text-primary,var(--app-text))]">
                                    {result.secret}
                                </code>
                                <Button
                                    type="secondary"
                                    size="sm"
                                    leftSection={<Copy size={14} stroke={1.5} />}
                                    onClick={() => void copyText(result.secret, '已复制 Secret').then((ok) => {
                                        if (ok) {
                                            setCopiedAnything(true);
                                            setConfirming(false);
                                        }
                                    })}
                                >
                                    复制 Secret
                                </Button>
                            </div>
                            <div
                                onCopyCapture={() => setCopiedAnything(true)}
                                onClickCapture={(event) => {
                                    // 面板里的「复制配置」也算已保存：配置片段里已经带上了真实 Secret。
                                    if ((event.target as HTMLElement).closest('button')) setCopiedAnything(true);
                                }}
                            >
                                <ClientConfigPanel
                                    connection={connection}
                                    selected={client}
                                    onSelect={onClientChange}
                                    secret={result.secret}
                                />
                            </div>
                        </div>
                    ) : null}
                </Dialog.Body>
                <Dialog.Footer className="!flex !items-center !justify-end !gap-3">
                    {confirming ? (
                        <span role="alert" className="text-[12px] text-[var(--color-function-error,var(--app-danger))]">
                            你还没有复制 Secret 或配置，关闭后将无法再次查看。确定关闭？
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
