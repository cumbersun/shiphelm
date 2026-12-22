// 助手悬浮球图标 —— 一颗干净的圆形球体（orb），呼应悬浮球本体。
// 实心圆 + 顶部高光，用 currentColor 着色（外部用 var(--app-accent) 设 color 即可跟随主题）。
export function AssistantBallIcon({ size = 16 }: { size?: number }) {
    return (
        <svg width={size} height={size} viewBox="0 0 24 24" fill="none" aria-hidden style={{ display: 'block' }}>
            {/* 球体：currentColor 低饱和填充 + 描边 */}
            <circle cx="12" cy="12" r="8.5" fill="currentColor" opacity="0.22" />
            <circle cx="12" cy="12" r="8.5" stroke="currentColor" strokeWidth="1.6" />
            {/* 顶部高光 */}
            <circle cx="9.2" cy="8.8" r="2.6" fill="currentColor" opacity="0.55" />
        </svg>
    );
}
