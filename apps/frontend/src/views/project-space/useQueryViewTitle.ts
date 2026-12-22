/**
 * @file src/views/project-space/useQueryViewTitle.ts
 * @module query-views
 * @description 详情与重命名后同步浏览器标题，离开后恢复管理页标题。
 * @owner hankin
 */
import { useEffect } from 'react';
import { setDocumentTitle } from '../../utils/documentTitle';
export function useQueryViewTitle(name?: string) {
    useEffect(() => {
        if (name) setDocumentTitle(name);
        return () => { setDocumentTitle('视图管理'); };
    }, [name]);
}
