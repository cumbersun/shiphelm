import type { ReactNode } from 'react';
import { Tooltip } from '@gate/gate-ui';

/** 编辑器内图标按钮的悬停提示；外包一层 span，禁用按钮也能显示原因。 */
export function EditorTip({ label, disabled = false, children }: { label: ReactNode; disabled?: boolean; children: ReactNode }) {
    // 下拉展开等场景直接不挂提示，避免提示与面板叠在一起。
    if (disabled) return <span className="crte-tip">{children}</span>;
    return <Tooltip label={label} position="top" withArrow withinPortal zIndex={3000} enterDelay={150} events={{ hover: true, focus: true, touch: false }}>
        <span className="crte-tip">{children}</span>
    </Tooltip>;
}
