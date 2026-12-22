import { useEffect, useState } from 'react';
import { Button } from 'antd';
import { request } from '@/utils/request';
import { researchAppConfigURL, validateResearchAppConfig, type ResearchAppConfig } from './researchAppConfig';

export default function OpenCosignalPage() {
    const [config, setConfig] = useState<ResearchAppConfig>();
    const [configError, setConfigError] = useState(false);
    const downloadURL = (import.meta.env.VITE_API_BASE_URL ?? '').replace(/\/$/, '') + '/api/cosignal/releases/download';

    useEffect(() => {
        let active = true;

        void request.get<ResearchAppConfig>(researchAppConfigURL, { skipErrorToast: true })
            .then(({ data }) => {
                const app = validateResearchAppConfig(data);
                if (!active) return;
                setConfig(app);
                window.location.assign(app.scheme + '://');
            })
            .catch(() => {
                if (active) setConfigError(true);
            });

        return () => { active = false; };
    }, []);

    const name = config?.name ?? 'CoSignal';
    return (
        <main className="mx-auto max-w-lg px-6 py-16">
            <h1 className="mb-4 text-xl font-semibold">打开 {name}</h1>
            {configError ? <p role="alert">无法加载调研应用配置，请刷新重试。</p> : null}
            {!config && !configError ? <p role="status">正在加载调研应用配置…</p> : null}
            {config ? (
                <>
                    <p className="mb-4">如果应用没有打开，请点击下方按钮。在 Lark 内仍无法唤起时，请在系统浏览器中打开此页。</p>
                    <Button type="primary" onClick={() => window.location.assign(config.scheme + '://')}>
                        打开 {name}
                    </Button>
                </>
            ) : null}
            <Button type="link" href={downloadURL} target="_blank" rel="noopener noreferrer">下载安装包</Button>
        </main>
    );
}
