import { useEffect, useRef, useState, type ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { getArtifactPreviewKind } from '@/utils/artifactMarkdown';
import { readWorkflowFile } from './localDocuments';
import type { DocumentMaterial } from './runtimeApi';

export function WorkflowImageThumbnail({ material, url, fallback }: { material: DocumentMaterial; url: string; fallback: ReactNode }) {
    const file = material.externalResearch;
    if (!file || material.url || getArtifactPreviewKind(file.relativePath, { mimeType: file.mime }) !== 'image') return <>{fallback}</>;
    return <ImageThumbnail key={`${material.materialId}:${material.contentVersion}`} material={material} url={url} fallback={fallback} />;
}

function ImageThumbnail({ material, url, fallback }: { material: DocumentMaterial; url: string; fallback: ReactNode }) {
    const element = useRef<HTMLSpanElement>(null);
    const [visible, setVisible] = useState(false);
    const [image, setImage] = useState<{ blob: Blob; href: string }>();
    const [failed, setFailed] = useState<string>();
    useEffect(() => {
        if (!element.current) return;
        if (typeof IntersectionObserver === 'undefined') { setVisible(true); return; }
        const observer = new IntersectionObserver(entries => {
            if (entries.some(entry => entry.isIntersecting)) { setVisible(true); observer.disconnect(); }
        });
        observer.observe(element.current);
        return () => observer.disconnect();
    }, []);
    const query = useQuery({
        queryKey: ['workflow-document', url, material.materialId, material.contentVersion],
        queryFn: async () => (await readWorkflowFile(material)).blob,
        enabled: visible,
        retry: false,
        staleTime: 60_000,
    });
    useEffect(() => {
        if (!(query.data instanceof Blob)) return;
        const href = URL.createObjectURL(query.data);
        setImage({ blob: query.data, href });
        return () => URL.revokeObjectURL(href);
    }, [query.data]);
    const href = image?.blob === query.data && image?.href !== failed ? image?.href : undefined;
    return <span ref={element} className="wf-image-thumbnail" aria-hidden="true">
        {href ? <span className="wf-document-icon"><img src={href} alt="" onError={() => setFailed(href)} style={{ width: '100%', height: '100%', objectFit: 'contain', borderRadius: 'inherit' }} /></span> : fallback}
    </span>;
}
