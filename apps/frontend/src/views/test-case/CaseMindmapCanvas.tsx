import { useEffect, useRef } from 'react';
import MindElixir, {
    type MindElixirData,
    type MindElixirInstance,
    type NodeObj,
    type Operation,
    type Options,
} from 'mind-elixir';
import type { CaseMindmapModel } from './caseGraph';

/** 集合脑图工作区与用例文档脑图页共用的 mind-elixir 画布（从 TestCaseMindmapPage 抽出，逻辑不变）。 */

export function getAppThemeIsDark(): boolean {
    if (typeof document === 'undefined') return false;
    return document.documentElement.dataset.theme === 'dark';
}

/** 画布回调集合：经 ref 透传，避免编辑过程中重建 mind-elixir 实例。 */
export interface CanvasHooks {
    newTopicName: string;
    onSelectNode: (nodeId: string, byClick: boolean) => void;
    onOperation: (operation: Operation, instance: MindElixirInstance) => void;
    makeBefore: () => NonNullable<Options['before']>;
    /** 实例 init 完成（每次模型/模式变化重建后）：页面据此恢复选中、同步缩放标签 */
    onReady?: (instance: MindElixirInstance) => void;
    /** 节点右键：nodeId 为空表示点在空白处 */
    onContextMenu?: (nodeId: string, x: number, y: number) => void;
    /** 节点展开/折叠变化（层级档位高亮据此重算） */
    onExpandChange?: () => void;
}

/** 脑图画布：mind-elixir v4。readOnly 决定编辑/拖拽/快捷键；模型或模式变化时重建实例。 */
export function CaseMindmapCanvas({
    model,
    readOnly,
    hooksRef,
    instanceRef,
}: {
    model: CaseMindmapModel;
    readOnly: boolean;
    hooksRef: React.MutableRefObject<CanvasHooks>;
    instanceRef: React.MutableRefObject<MindElixirInstance | null>;
}) {
    const containerRef = useRef<HTMLDivElement | null>(null);

    useEffect(() => {
        const el = containerRef.current;
        if (!el) return;
        const instance: MindElixirInstance = new MindElixir({
            el,
            direction: MindElixir.RIGHT,
            editable: !readOnly,
            draggable: !readOnly,
            contextMenu: false,
            toolBar: true,
            keypress: !readOnly,
            allowUndo: false,
            newTopicName: hooksRef.current.newTopicName,
            theme: getAppThemeIsDark() ? MindElixir.DARK_THEME : MindElixir.THEME,
            before: readOnly ? undefined : hooksRef.current.makeBefore(),
        });
        const data: MindElixirData = { nodeData: model.nodeData as unknown as NodeObj };
        instance.init(data);
        instanceRef.current = instance;
        hooksRef.current.onReady?.(instance);
        instance.bus.addListener('expandNode', () => {
            hooksRef.current.onExpandChange?.();
        });
        const onContextMenu = (event: MouseEvent) => {
            const hook = hooksRef.current.onContextMenu;
            if (!hook) return;
            const target = event.target as HTMLElement | null;
            const topic = target?.closest?.('me-tpc') as (HTMLElement & { nodeObj?: NodeObj }) | null;
            event.preventDefault();
            hook(topic?.nodeObj?.id ?? '', event.clientX, event.clientY);
        };
        el.addEventListener('contextmenu', onContextMenu);
        instance.bus.addListener('selectNode', (nodeObj: NodeObj, event?: MouseEvent) => {
            hooksRef.current.onSelectNode(nodeObj.id, Boolean(event));
        });
        if (!readOnly) {
            // 新建节点走 selectNewNode（不带鼠标事件）：仅跟踪选中，不自动弹抽屉
            instance.bus.addListener('selectNewNode', (nodeObj: NodeObj) => {
                hooksRef.current.onSelectNode(nodeObj.id, false);
            });
            instance.bus.addListener('operation', (operation: Operation) => {
                hooksRef.current.onOperation(operation, instance);
            });
        }
        const themeObserver = new MutationObserver(() => {
            instance.changeTheme(getAppThemeIsDark() ? MindElixir.DARK_THEME : MindElixir.THEME);
        });
        themeObserver.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });
        return () => {
            themeObserver.disconnect();
            el.removeEventListener('contextmenu', onContextMenu);
            if (instanceRef.current === instance) instanceRef.current = null;
            instance.destroy();
        };
    }, [model, readOnly, hooksRef, instanceRef]);

    return <div ref={containerRef} className="h-full w-full" />;
}
