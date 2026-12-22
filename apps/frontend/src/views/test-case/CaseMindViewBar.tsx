import { useTranslation } from 'react-i18next';
import { Tooltip } from '@gate/gate-ui';
import { Maximize2, Minimize2, Redo2, Undo2 } from 'lucide-react';
import type { LevelTarget } from './mindLevels';

/** 脑图视图条（照 qc-infra 脑图页工具条）：层级档位 / 回到顶部 / 缩放 / 全屏 / 撤销重做。悬停提示统一走 Gate Tooltip，与需求页一致。 */

const LEVEL_NAMES = ['一级', '二级', '三级', '四级', '五级'];

const BTN = 'inline-flex h-[26px] cursor-pointer items-center justify-center gap-1 rounded-full border border-solid border-[var(--color-line-divider-strong,var(--app-border))] bg-transparent px-2.5 text-[12px] text-[var(--color-text-text-secondary,var(--app-text-secondary))] hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.04))] disabled:cursor-not-allowed disabled:opacity-40';
const PILL = 'inline-flex h-[22px] cursor-pointer items-center rounded-full border border-solid px-2 text-[11px] transition-colors';

export interface CaseMindViewBarProps {
    levels: LevelTarget[];
    currentLevel: LevelTarget | null;
    onLevel: (target: LevelTarget) => void;
    onBackTop: () => void;
    zoomPercent: number;
    onZoomIn: () => void;
    onZoomOut: () => void;
    onZoomReset: () => void;
    fullscreen: boolean;
    onToggleFullscreen: () => void;
    editing: boolean;
    canUndo: boolean;
    canRedo: boolean;
    onUndo: () => void;
    onRedo: () => void;
}

export function CaseMindViewBar(props: CaseMindViewBarProps) {
    const { t } = useTranslation();
    const { levels, currentLevel, onLevel } = props;
    const levelLabel = (target: LevelTarget) => (target === 'case' ? t('caseManagement.mindmap.levelCase') : target === 'all' ? t('caseManagement.mindmap.levelAll') : LEVEL_NAMES[target - 1] ?? `${target}`);
    const levelHint = (target: LevelTarget) => (target === 'case'
        ? t('caseManagement.mindmap.levelHintCase')
        : target === 'all' ? t('caseManagement.mindmap.levelHintAll') : t('caseManagement.mindmap.levelHintN', { n: target }));
    return (
        <div className="flex shrink-0 flex-wrap items-center gap-2 bg-[var(--color-bg-primary,var(--app-surface))] px-4 py-1.5">
            <span className="inline-flex items-center gap-1">
                <span className="text-[11px] text-[var(--color-text-text-tertiary,var(--app-text-muted))]">{t('caseManagement.mindmap.levelLabel')}</span>
                {levels.map((target) => {
                    const on = currentLevel === target;
                    return (
                        <Tooltip key={String(target)} label={levelHint(target)}>
                            <button
                                type="button"
                                aria-pressed={on}
                            className={`${PILL} ${on
                                ? 'border-[var(--color-brand-primary,#2e90fa)] bg-[var(--color-brand-primary,#2e90fa)] text-white'
                                : 'border-[var(--color-line-divider-strong,var(--app-border))] bg-transparent text-[var(--color-text-text-secondary,var(--app-text-secondary))] hover:bg-[var(--color-bg-secondary,rgba(0,0,0,0.04))]'}`}
                            onClick={() => onLevel(target)}
                        >
                                {levelLabel(target)}
                            </button>
                        </Tooltip>
                    );
                })}
            </span>
            <span aria-hidden className="h-4 w-px bg-[var(--color-line-divider-strong,var(--app-border))]" />
            <Tooltip label={t('caseManagement.mindmap.backTopHint')}>
                <button type="button" className={BTN} onClick={props.onBackTop}>
                    {t('caseManagement.mindmap.backTop')}
                </button>
            </Tooltip>
            <span className="inline-flex items-center gap-0.5">
                <Tooltip label={t('caseManagement.mindmap.zoomOut')}>
                    <button type="button" className={BTN} onClick={props.onZoomOut}>－</button>
                </Tooltip>
                <Tooltip label={t('caseManagement.mindmap.zoomReset')}>
                <button
                    type="button"
                    className="min-w-[44px] cursor-pointer border-0 bg-transparent text-center text-[12px] tabular-nums text-[var(--color-text-text-secondary,var(--app-text-secondary))]"
                    onClick={props.onZoomReset}
                >
                    {props.zoomPercent}%
                </button>
                </Tooltip>
                <Tooltip label={t('caseManagement.mindmap.zoomIn')}>
                    <button type="button" className={BTN} onClick={props.onZoomIn}>＋</button>
                </Tooltip>
            </span>
            <Tooltip label={t('caseManagement.mindmap.fullscreenHint')}>
                <button
                    type="button"
                    className={BTN}
                    aria-pressed={props.fullscreen}
                    onClick={props.onToggleFullscreen}
                >
                    {props.fullscreen ? <Minimize2 size={12} aria-hidden /> : <Maximize2 size={12} aria-hidden />}
                    {props.fullscreen ? t('caseManagement.mindmap.exitFullscreen') : t('caseManagement.mindmap.fullscreen')}
                </button>
            </Tooltip>
            {props.editing ? (
                <>
                    <span aria-hidden className="h-4 w-px bg-[var(--color-line-divider-strong,var(--app-border))]" />
                    {/* 禁用态按钮不响应悬停，外包一层 span 让快捷键提示仍能显示 */}
                    <Tooltip label="⌘Z / Ctrl+Z">
                        <span className="inline-flex">
                            <button type="button" className={BTN} disabled={!props.canUndo} onClick={props.onUndo}>
                                <Undo2 size={12} aria-hidden />{t('caseManagement.markdown.undo')}
                            </button>
                        </span>
                    </Tooltip>
                    <Tooltip label="⌘⇧Z / Ctrl+Y">
                        <span className="inline-flex">
                            <button type="button" className={BTN} disabled={!props.canRedo} onClick={props.onRedo}>
                                <Redo2 size={12} aria-hidden />{t('caseManagement.markdown.redo')}
                            </button>
                        </span>
                    </Tooltip>
                </>
            ) : null}
        </div>
    );
}
