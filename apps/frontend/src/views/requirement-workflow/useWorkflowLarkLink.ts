import { useEffect, useState } from 'react';
import { resolveLarkDocumentTitle } from '@/api/requirementApi';

function canLookUpTitle(link: string): boolean {
    try {
        const url = new URL(link);
        return url.protocol === 'https:' && !url.username && !url.password && !url.port
            && /(^|\.)(larksuite\.com|feishu\.(cn|com))$/.test(url.hostname)
            && /^\/[^/]+\/[^/]+/.test(url.pathname);
    } catch {
        return false;
    }
}

export function useWorkflowLarkLink(active: boolean) {
    const [link, setLink] = useState('');
    const [manualTitle, setTitle] = useState<string>();
    const [lookup, setLookup] = useState<{ url: string; title: string }>();
    const url = link.trim();
    const shouldLookUp = active && canLookUpTitle(url);

    useEffect(() => {
        if (!shouldLookUp) return;
        const controller = new AbortController();
        const timer = window.setTimeout(async () => {
            let title = '';
            try {
                const result = await resolveLarkDocumentTitle(url, controller.signal);
                title = result.title.trim();
            } catch {
                // An unreadable title can still be supplied by the user.
            }
            if (!controller.signal.aborted) setLookup({ url, title });
        }, 350);
        return () => {
            window.clearTimeout(timer);
            controller.abort();
        };
    }, [shouldLookUp, url]);

    // Keep automatic titles tied to their URL even when a previous request finishes late.
    const result = lookup?.url === url ? lookup : undefined;
    const title = manualTitle ?? result?.title ?? '';
    let hint = '';
    if (manualTitle === undefined && !title && shouldLookUp) {
        hint = result ? '未能识别文档名称，可手动填写后添加。' : '正在识别文档名称…';
    }
    const reset = () => {
        setLink('');
        setTitle(undefined);
        setLookup(undefined);
    };
    return { link, setLink, title, setTitle, hint, reset };
}
