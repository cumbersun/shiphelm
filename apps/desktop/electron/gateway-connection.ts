/** Shared service ownership: a desktop window never owns the Gateway lifetime. */
export async function connectGateway(deps: {
    probe: () => Promise<boolean>;
    install: () => Promise<string | null>;
    start: (binary: string) => Promise<void>;
}): Promise<void> {
    if (await deps.probe()) return;
    const binary = await deps.install();
    if (!binary) throw new Error('本机连接服务尚未安装，请在本机连接中完成安装');
    // A concurrent Web installer may have started it while we resolved the binary.
    if (await deps.probe()) return;
    await deps.start(binary);
    if (!await deps.probe()) throw new Error('本机服务尚未连接，请检查启动结果');
}
