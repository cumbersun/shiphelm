import { useEffect, useRef, useState, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import * as Popover from '@radix-ui/react-popover';
import { APP_OVERLAY_Z_INDEX } from '@/ui/overlayZIndex';
import { IconX } from '@/ui/icons';
import { Tabs } from '@gate/gate-ui';
import { GatewayCommand, InstallationSnippet } from './GatewayCommand';

const providers = {
    codex: { name: 'Codex', guide: 'https://developers.openai.com/codex/cli/', install: 'curl -fsSL https://chatgpt.com/codex/install.sh | sh', login: 'codex login', status: 'codex login status', command: 'codex' },
    cursor: { name: 'Cursor', guide: 'https://cursor.com/docs/cli/installation', install: 'curl https://cursor.com/install -fsS | bash', login: 'agent login', status: 'agent status', command: 'agent' },
    claude: { name: 'Claude Code', guide: 'https://code.claude.com/docs/en/setup', install: 'curl -fsSL https://claude.ai/install.sh | bash', login: 'claude auth login', status: 'claude auth status', command: 'claude' },
};

export function ProviderSetupGuide({ provider, inline = false }: { provider?: string; inline?: boolean }) {
    const [open, setOpen] = useState(false);
    const initialProvider = provider && Object.prototype.hasOwnProperty.call(providers, provider) ? provider : 'codex';
    const content = <Tabs className="gateway-tool-list gateway-cli-guide" key={initialProvider} defaultValue={initialProvider} type="primary" size="sm">
            {!inline && <Tabs.List className="gateway-install-tabs" aria-label="CLI 工具">
                {Object.entries(providers).map(([key, tool]) => <Tabs.Tab key={key} value={key}>{tool.name}</Tabs.Tab>)}
            </Tabs.List>}
            {Object.entries(providers).filter(([key]) => !inline || key === initialProvider).map(([key, tool]) => {
                const prompt = `请直接帮我在当前电脑执行 ${tool.name} CLI 的安装和登录命令，浏览器账号授权由我自行完成。不要只提供操作步骤或让我手动执行命令。

1. 确认你能执行本机命令，检查操作系统、CPU 架构和已有安装。不要在云端、远程主机或容器中安装；已有可用版本就跳过安装，保留配置与登录状态。
2. 未安装时，请直接在本机终端执行以下官方独立安装命令，并等待安装结束。命令适用于兼容的 macOS / Linux，不额外安装 Node.js、npm 或其他 CLI。系统不兼容时停止并说明原因；需要执行授权时，说明用途并让我在客户端授权。

${tool.install}

3. 安装后执行 ${tool.command} --version 确认命令可用；找不到命令时检查安装路径和 PATH。不要仅凭安装脚本退出就宣称成功。
4. 请执行 ${tool.status} 检查登录状态，已有有效登录则保留。未登录时，请直接执行 ${tool.login} 发起登录；需要交互终端时使用 PTY，需要执行授权时说明用途并让我在客户端授权。保持登录进程，提示我在浏览器官方页面自行完成授权；等待我完成后，再执行 ${tool.status} 验证。不要把登录命令交给我手动运行，也不要把“登录流程已启动”当作“已登录”。若无法执行或继续等待，明确说明阻碍和待完成步骤。不要读取、输出或传递密码、API Key、令牌等凭据，也不要改动 Gateway。
5. 告诉我实际版本、安装结果及登录是否已验证；失败时说明具体步骤和解决办法。最后提醒我返回 Codrive 点击「重新检测」。

官方文档：${tool.guide}`;
                return <Tabs.Panel key={key} value={key} className="gateway-install-panel">
                    <InstallationSnippet prompt={prompt} manualSteps={<ol className="gateway-manual-steps">
                        <li><strong>安装 {tool.name}</strong><p>在 macOS 或 Linux 终端执行下方命令。</p>
                            <GatewayCommand command={tool.install} copyLabel={`复制 ${tool.name} 安装命令`} />
                            <a className="gateway-install-help" href={tool.guide} target="_blank" rel="noopener noreferrer">官方文档</a></li>
                        <li><strong>登录账号</strong><p>执行命令，按提示在浏览器完成登录。</p>
                            <GatewayCommand command={tool.login} copyLabel={`复制 ${tool.name} 登录命令`} /></li>
                        <li><strong>确认连接</strong><p>返回 Codrive，点击「重新检测」。</p></li>
                    </ol>} />
                </Tabs.Panel>;
            })}
        </Tabs>;
    return inline ? content : <details className="gateway-details" onToggle={event => setOpen(event.currentTarget.open)}>
        <summary>CLI 安装与登录</summary>{open && content}
    </details>;
}

export function ProviderInstallHelp({ provider, onOpenChange, children }: { children?: ReactNode; provider: keyof typeof providers; onOpenChange?: (open: boolean) => void }) {
    const [open, setOpen] = useState(false);
    const cliName = providers[provider].name + ' CLI';
    const title = '如何安装 ' + cliName;
    const trigger = useRef<HTMLButtonElement>(null);
    const modal = open ? trigger.current?.closest('.gateway-connection-modal') : null;
    useEffect(() => () => onOpenChange?.(false), [onOpenChange]);
    return <Popover.Root open={open} onOpenChange={value => { setOpen(value); onOpenChange?.(value); }}>
        <Popover.Trigger asChild><button ref={trigger} type="button" className="gateway-install-help" aria-label={`${providers[provider].name} 如何安装`}>如何安装</button></Popover.Trigger>
        {modal && createPortal(<Popover.Anchor className="gateway-install-help-anchor" data-guide={!children} aria-hidden="true" />, modal)}
        <Popover.Portal><Popover.Content className="gateway-install-help-card" side="right" align={modal && !children ? "start" : "center"} collisionPadding={16} avoidCollisions={false}
            style={{ zIndex: APP_OVERLAY_Z_INDEX.gatewayModal + 1 }} aria-label={title}
            onEscapeKeyDown={event => { event.stopPropagation(); setOpen(false); onOpenChange?.(false); }}>
            <div className="gateway-install-help-heading"><strong>{title}</strong><Popover.Close asChild><button type="button" aria-label="关闭安装帮助"><IconX size={16} /></button></Popover.Close></div>
            {!children && <p className="gateway-install-help-description">请使用以下两种方式安装 {cliName}</p>}
            {children || <ProviderSetupGuide provider={provider} inline />}
        </Popover.Content></Popover.Portal>
    </Popover.Root>;
}
