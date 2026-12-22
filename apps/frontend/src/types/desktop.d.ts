// Typing for the Electron preload bridge (window.aicpDesktop).
// Present only when running inside the desktop client; undefined in plain web.
export {};

export interface AicpDesktopBallBounds {
    x: number;
    y: number;
    width: number;
    height: number;
}

export interface AicpDesktopFloatingConfig {
    enabled: boolean;
    hotkey: string;
    hideOnFullscreen: boolean;
}

export interface AicpDesktopFloating {
    toggle: () => void;
    dock: () => void;
    focusMain: (path?: string) => void;
    moveBall: (x: number, y: number) => void;
    commitBallPosition: () => void;
    getBallBounds: () => Promise<AicpDesktopBallBounds>;
    getConfig: () => Promise<AicpDesktopFloatingConfig>;
    setEnabled: (v: boolean) => void;
    setHotkey: (accel: string) => void;
}

export interface AicpDesktopReleaseMetadata {
    version?: string;
    env?: string;
    platform?: string;
    fileName?: string;
    url?: string;
    sha256?: string;
    commit?: string;
    force?: boolean;
    releaseNotes?: string;
    releaseNotesFormat?: 'markdown' | 'text';
    releasedAt?: string;
}

export interface AicpDesktopUpdateStatus {
    updateAvailable: boolean;
    required: boolean;
    currentVersion: string;
    latest?: AicpDesktopReleaseMetadata;
}

export interface AicpDesktopGatewayInstallResult {
    ok: boolean;
    code?: number | null;
    message?: string;
    stderr?: string;
}

export interface AicpDesktopNexusCliLoginResult {
    ok: boolean;
    code?: number | null;
    message?: string;
    stdout?: string;
    stderr?: string;
}

export interface AicpDesktopNexusMcpAgentStatus {
    installed: boolean;
    configured: boolean;
}

export interface AicpDesktopNexusMcpStatus {
    codex: AicpDesktopNexusMcpAgentStatus;
    /** ChatGPT desktop shares Codex's Nexus plugin and MCP configuration. */
    chatgpt: AicpDesktopNexusMcpAgentStatus;
    claude: AicpDesktopNexusMcpAgentStatus;
    claudeDotMcp: AicpDesktopNexusMcpAgentStatus;
    /** Anthropic Claude Desktop (`claude_desktop_config.json`, 1p and/or 3p). */
    claudeDesktop: AicpDesktopNexusMcpAgentStatus;
    /** Claude Desktop Local Agent / Cowork skills under skills-plugin (incl. 3p). */
    claudeDesktopSkills: AicpDesktopNexusMcpAgentStatus;
    cursor: AicpDesktopNexusMcpAgentStatus;
}

export interface AicpDesktop {
    isDesktop: true;
    /** Desktop client version from package.json, available synchronously. */
    version: string;
    /** Base URL of the locally-managed gateway, e.g. http://127.0.0.1:18082 */
    gatewayBaseUrl: string;
    /** Bearer secret for gateway /api/vibe/* + WS auth */
    gatewayToken: string;
    /** Current desktop update status, if the main process has checked it. */
    getUpdateStatus?: () => Promise<AicpDesktopUpdateStatus | null>;
    /** Trigger a manual desktop update check. */
    checkUpdate?: () => Promise<AicpDesktopUpdateStatus | null>;
    /** Open the latest update download URL in the OS browser. */
    openUpdateDownload?: () => Promise<{ ok: boolean }>;
    /** Refresh backend auth cookie with Electron's persisted SSO session. */
    refreshSsoAuth?: () => Promise<{ ok: boolean; status?: number; message?: string }>;
    /** Clear desktop app and company SSO cookies from Electron's isolated session. */
    clearAuthSession?: () => Promise<{ removed: number }>;
    /** Ask the desktop main process to install the local gateway using backend-owned config. */
    installGateway?: () => Promise<AicpDesktopGatewayInstallResult>;
    /** Ask the desktop main process to start the CoDrive (gateway) server via ensureGateway. */
    startCoDriveServer?: () => Promise<{ ok: boolean; baseUrl?: string; running?: boolean; message?: string }>;
    /** Ask the desktop main process to install Nexus MCP config with a backend-signed token. */
    installMCP?: (loginToken: string) => Promise<AicpDesktopNexusCliLoginResult>;
    /** Get the current Nexus MCP installation status for Codex / ChatGPT / Claude Code / Claude Desktop / Cursor. */
    getNexusMcpStatus?: () => Promise<AicpDesktopNexusMcpStatus>;
    /** Switch the test environment request-header swim and reload desktop windows. */
    switchSwim?: (profile: 'default' | 'lane1' | 'lane2' | 'lane3' | 'lane4') => Promise<{ ok: boolean }>;
    /** Async fetch of current gateway status {baseUrl, token, running}. */
    getGatewayStatus?: () => Promise<{ baseUrl: string; token: string; running: boolean }>;
    /** Subscribe to desktop update status changes. Returns an unsubscribe function. */
    onUpdateStatus?: (cb: (status: AicpDesktopUpdateStatus) => void) => () => void;
    /** Native directory picker — returns the chosen absolute path (Topic 工作目录). */
    pickDir?: (title?: string) => Promise<{ ok: boolean; path?: string; canceled?: boolean }>;
    /** Open a path/url in the OS default handler. */
    openExternal?: (target: string) => Promise<{ ok: boolean }>;
    /** Report auth state to main and persist the authenticated username for SSO autofill. */
    setAuthState?: (authenticated: boolean, username?: string) => void;
    floating: AicpDesktopFloating;
    /** Subscribe to main→renderer navigation (from floating panel "focus main"). Returns an unsubscribe fn. */
    onMainNavigate: (cb: (path: string) => void) => (() => void) | void;
    /** Ask the main process to bring the source terminal/IDE forward (by pid). */
    vibeRaiseSource: (pid: number) => void;
}

declare global {
    interface Window {
        aicpDesktop?: AicpDesktop;
    }
}
