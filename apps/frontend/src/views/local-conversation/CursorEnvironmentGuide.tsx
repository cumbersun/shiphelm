import type { Capability } from './api';

export function CursorEnvironmentGuide({ capability }: { capability?: Capability }) {
    return <details open={!capability?.installed} className="cli-gateway-startup">
        <summary>如何准备或恢复 Cursor</summary>
        <ol>
            <li>打开这台 Mac 的“终端”，执行 <code>cursor-agent --version</code>。若找不到命令，请安装 Cursor CLI；仅安装 Cursor 编辑器还不够。</li>
            <li>安装后即可发送消息。如果执行返回登录错误，再执行 <code>cursor-agent login</code> 完成授权。</li>
            <li>如果 macOS 弹出 Codriver Gateway 的文件访问提示，请核对应用和项目目录后允许。也可在“系统设置 → 隐私与安全性 → 文件与文件夹”检查已有授权。更新 Gateway 后可能再次询问。</li>
            <li>若检测超时或连接失败，请检查系统授权窗口、网络及代理；终端能用不代表 Gateway 已获得相同权限。处理后点击下方“检查 Cursor”，无需重新绑定账号。</li>
        </ol>
        <p>这里只检测 CLI 是否安装，不检测登录或服务连接。新版 Cursor CLI 与 Gateway 支持“请求批准”“帮我批准”和“完全访问”，可选模式以本机检测结果为准。</p>
    </details>;
}
