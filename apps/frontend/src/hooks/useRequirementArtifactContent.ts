import { useCallback, useEffect, useState } from 'react';
import {
    fetchRequirementArtifactContent,
    type RequirementArtifactContent,
} from '@/api/requirementApi';

export interface RequirementArtifactFileLike {
    artifactId?: string;
    name: string;
    fileName?: string;
    body?: string;
    format?: string;
    mimeType?: string;
    mime_type?: string;
}

export interface ResolvedRequirementArtifactFile {
    fileName: string;
    body: string;
    format?: string;
    mimeType?: string;
}

export interface ResolveRequirementArtifactFileOptions {
    forceRefresh?: boolean;
    preferRemoteContent?: boolean;
}

function getFileMimeType(file: RequirementArtifactFileLike) {
    return file.mimeType || file.mime_type;
}

function mergeArtifactContent(
    file: RequirementArtifactFileLike,
    content?: RequirementArtifactContent,
    options?: ResolveRequirementArtifactFileOptions,
): ResolvedRequirementArtifactFile {
    return {
        fileName: content?.fileName || file.fileName || file.name,
        body: content?.content ?? (options?.preferRemoteContent ? '' : file.body ?? ''),
        format: content?.format || file.format,
        mimeType: content?.mimeType || getFileMimeType(file),
    };
}

export function getRequirementArtifactFileName(file: RequirementArtifactFileLike) {
    return file.fileName || file.name;
}

export function getRequirementArtifactMimeType(file: RequirementArtifactFileLike) {
    return getFileMimeType(file);
}

export function useRequirementArtifactContent(requirementId: string) {
    const [contentCache, setContentCache] = useState<Record<string, RequirementArtifactContent>>({});
    const [loadingArtifactIds, setLoadingArtifactIds] = useState<Set<string>>(() => new Set());

    useEffect(() => {
        setContentCache({});
        setLoadingArtifactIds(new Set());
    }, [requirementId]);

    const setArtifactLoading = useCallback((artifactId: string, loading: boolean) => {
        setLoadingArtifactIds((current) => {
            const next = new Set(current);
            if (loading) {
                next.add(artifactId);
            } else {
                next.delete(artifactId);
            }
            return next;
        });
    }, []);

    const getCachedArtifactFile = useCallback(
        (file: RequirementArtifactFileLike) => {
            const artifactId = file.artifactId?.trim();
            return mergeArtifactContent(file, artifactId ? contentCache[artifactId] : undefined);
        },
        [contentCache],
    );

    const putArtifactContent = useCallback((artifactId: string, content: RequirementArtifactContent) => {
        const key = artifactId.trim();
        if (!key) return;
        setContentCache((current) => ({
            ...current,
            [key]: content,
        }));
    }, []);

    const resolveArtifactFile = useCallback(
        async (file: RequirementArtifactFileLike, options?: ResolveRequirementArtifactFileOptions) => {
            const artifactId = file.artifactId?.trim();
            if (!artifactId) return mergeArtifactContent(file);

            const cached = contentCache[artifactId];
            if (cached && !options?.forceRefresh) return mergeArtifactContent(file, cached);

            if ((file.body ?? '').length > 0 && !options?.preferRemoteContent && !options?.forceRefresh) {
                return mergeArtifactContent(file);
            }

            setArtifactLoading(artifactId, true);
            try {
                const content = await fetchRequirementArtifactContent(requirementId, artifactId);
                if (!options?.forceRefresh) {
                    setContentCache((current) => ({
                        ...current,
                        [artifactId]: content,
                    }));
                }
                return mergeArtifactContent(file, content, options);
            } finally {
                setArtifactLoading(artifactId, false);
            }
        },
        [contentCache, requirementId, setArtifactLoading],
    );

    const isArtifactContentLoading = useCallback(
        (artifactId?: string) => Boolean(artifactId && loadingArtifactIds.has(artifactId)),
        [loadingArtifactIds],
    );

    return {
        getCachedArtifactFile,
        putArtifactContent,
        resolveArtifactFile,
        isArtifactContentLoading,
    };
}
