import type { ReactNode } from 'react';
import { useDetailPropertiesResize } from '@/ui/useDetailPropertiesResize';
import './TaskCreateLayout.css';

/** Creation keeps its draft; only panel geometry is shared with requirement details. */
export function TaskCreateLayout({ children, sidebar }: { children: ReactNode; sidebar: ReactNode }) {
    const resize = useDetailPropertiesResize('task-create-properties', true, false);
    return <div className="task-create-layout">
        <div ref={resize.bodyRef} className="task-create-columns">
            {children}
            <aside ref={resize.propertiesRef} aria-label="新建任务属性" className="task-create-properties" style={{ width: resize.width }}>
                {sidebar}
            </aside>
            <div className="task-create-resize">{resize.handle}</div>
        </div>
    </div>;
}
