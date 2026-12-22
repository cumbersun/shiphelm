/**
 * App-level overlay bands.
 *
 * Cross-shell overlays are portalled to document.body by different component
 * libraries, so their order must be explicit instead of relying on defaults.
 */
export const APP_OVERLAY_Z_INDEX = {
    /** Abee ball fallback when a property sheet leaves no room beside it. */
    agentBehindPropertyPanel: 999,
    /** T48: keep the half-panel above ordinary detail surfaces (up to 1003). */
    agentDocked: 1005,
    /** Full-page execution drawer, above regular form/detail drawers. */
    executionDrawer: 1020,
    /** Confirm dialogs over requirement preview drawer (overlay/content 1000/1001). */
    requirementDetailModal: 1100,
    /** Gate UI toasts / inline validation above drawers and page-local modals. */
    notification: 1200,
    /** Rich content preview, above drawers and page-local popovers. */
    contentPreview: 2000,
    /** Floating Abee chrome stays available alongside non-modal detail and document views. */
    agentFloating: 2000,
    /** Abee's portalled menu and own confirmation are above its floating shell. */
    agentPopup: 2100,
    /** Sidebar selectors, menus, and gateway controls stay usable over drawers. */
    globalNavigation: 3000,
    /** Gateway install / upgrade dialogs, above drawers and local-tools menus. */
    gatewayModal: 3100,
    /** Global command palette remains available above every page-local overlay. */
    commandPalette: 3200,
} as const;

/** Abee shells and their interactive menu yield while an app modal owns the foreground. */
export function agentChromeZIndex(regularZIndex: number): string {
    return `var(--agent-modal-z-index, ${regularZIndex})`;
}
