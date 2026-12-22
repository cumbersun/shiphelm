import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';

const source = readFileSync(new URL('./LimenAgentOverlay.tsx', import.meta.url), 'utf8');

test('uses the shared Abee pointer-cursor scope', () => {
    assert.match(source, /data-agent-cursor-scope="true"/);
});

test('uses the 56px V5 Header with a circular 32px cropped logo and 16px semibold title', () => {
    assert.match(
        source,
        /className="flex h-14 flex-none select-none items-center gap-2/,
    );
    assert.match(
        source,
        /className="agent-bee-icon relative h-8 w-8 flex-none overflow-hidden rounded-full/,
    );
    assert.match(
        source,
        /className="flex-none font-tag text-\[16px\] font-semibold leading-\[1\.3\] text-\[var\(--app-text\)\]"/,
    );
    assert.match(
        source,
        /className="absolute left-1\/2 top-\[-5px\] h-\[50px\] w-\[50px\]/,
    );
});

test('matches the V5 floating card chrome and personalized empty state', () => {
    assert.match(source, /rounded-\[20px\]/);
    assert.match(
        source,
        /bg-\[var\(--color-bg-primary,var\(--app-surface\)\)\]/,
    );
    assert.match(
        source,
        /shadow-\[0_4px_14px_var\(--app-shadow-pop\)\]/,
    );
    assert.doesNotMatch(
        source,
        /fixed z-\[2000\][^'\n]*border border-solid border-\[var\(--app-border\)\]/,
    );
    assert.match(
        source,
        /<AgentEmptyConversation displayName=\{displayName\} variant="v5" \/>/,
    );
    assert.match(source, /displayName=\{user\?\.username\}/);
    assert.doesNotMatch(source, /有什么可以帮你的？/);
});

test('keeps all four header actions and removes the header divider', () => {
    assert.match(source, /title="更多操作"/);
    assert.match(source, /<PopupMenu>[\s\S]*?title="更多操作"/);
    assert.doesNotMatch(source, /import \{ Dropdown \} from 'antd'/);
    assert.match(source, /title=\{isHalf \? '收起为浮窗' : '展开半屏'\}/);
    assert.match(source, /title="新建会话"/);
    assert.match(source, /title="关闭"/);
    assert.doesNotMatch(
        source,
        /flex h-14 flex-none select-none items-center gap-2[^\"]*border-b/,
    );
});

test('switches the Header action between expand and collapse icons', () => {
    const actionStart = source.indexOf(
        'onClick={isHalf ? collapseToDrawer : expandToHalf}',
    );
    const actionEnd = source.indexOf('</button>', actionStart);
    const action = source.slice(actionStart, actionEnd);

    assert.match(
        source,
        /isHalf \? \([\s\S]*?<AgentHeaderActionIcon name="reduce"/,
    );
    assert.match(
        source,
        /:\s*\([\s\S]*?<AgentHeaderActionIcon name="enlarge"/,
    );
    assert.doesNotMatch(source, /ArrowsAltOutlined/);
    assert.doesNotMatch(source, /ColumnWidthOutlined/);
    assert.doesNotMatch(source, /ExpandOutlined/);
    assert.doesNotMatch(source, /FullscreenExitOutlined/);
    assert.doesNotMatch(source, /ShrinkOutlined/);
    assert.match(action, /<AgentHeaderActionIcon name="reduce"/);
    assert.match(action, /<AgentHeaderActionIcon name="enlarge"/);
    assert.doesNotMatch(
        action,
        /text-\[var\(--app-text-muted\)\]/,
    );
});

test('uses five inline 20px design SVGs with theme-aware header action color', () => {
    const actionsStart = source.indexOf(
        'className="ml-auto flex flex-none items-center gap-5"',
    );
    const actionsEnd = source.indexOf('</div>', actionsStart);
    const actions = source.slice(actionsStart, actionsEnd);

    assert.match(source, /className="block h-5 w-5 flex-none"/);
    assert.match(source, /viewBox="0 0 20 20"/);
    assert.match(source, /fill="currentColor"/);
    assert.match(source, /<AgentHeaderActionIcon name="more"/);
    assert.match(source, /<AgentHeaderActionIcon name="add"/);
    assert.match(source, /<AgentHeaderActionIcon name="close"/);
    assert.doesNotMatch(source, /WebkitMask|mask: `url\(/);
    assert.doesNotMatch(source, /agent(?:Add|Close|Enlarge|More|Reduce)IconSrc/);
    assert.match(source, /className="ml-auto flex flex-none items-center gap-5"/);
    assert.doesNotMatch(actions, /hover:bg-/);
    assert.match(actions, /hover:text-\[var\(--agent-header-action-hover-color\)\]/);
});

test('hides the expand action while a right-side detail drawer is open', () => {
    assert.match(
        source,
        /const detailOpen = useAgentOverlayStore\(\(s\) => s\.detailOpen\)/,
    );
    assert.match(
        source,
        /\{!detailOpen && \(\s*<button[\s\S]*?onClick=\{isHalf \? collapseToDrawer : expandToHalf\}/,
    );
    assert.doesNotMatch(
        source,
        /const setDetailOpen = useAgentOverlayStore\(\(s\) => s\.setDetailOpen\)/,
    );
    assert.doesNotMatch(source, /setDetailOpen\(/);
});

test('restores a dismissed context when the collected page context changes', () => {
    assert.match(
        source,
        /const pageContextKey = JSON\.stringify\(\[selectedSpaceId, location\.pathname, location\.search\]\)/,
    );
    assert.match(
        source,
        /setContextDetached\(false\);\s*\}, \[pageContextKey\]\);/,
    );
    assert.doesNotMatch(
        source,
        /setContextDetached\(false\);\s*\}, \[location\.pathname\]\);/,
    );
});

test('shows the BUG number and title in the context bar and sends the same summary', () => {
    assert.match(source, /import \{ useBugDetailQuery \} from '@\/api\/bugApi'/);
    assert.match(
        source,
        /const boundBugId = pageType === 'bug_detail'/,
    );
    assert.match(source, /const \{ data: boundBug \} = useBugDetailQuery\(boundBugId\)/);
    assert.match(
        source,
        /\{ no: boundBug\.bugNo \?\? null, title: boundBug\.title \?\? null \}/,
    );
    assert.match(source, /const boundEntitySummary = boundRequirementSummary \?\? boundBugSummary/);
    assert.match(source, /entitySummary: boundEntitySummary/);
});

// ---- T48（BUG-1769）：草稿曾是每实例本地 useState，浮窗↔半屏切换即换实例，草稿必丢。----

test('draft state comes from the shared scoped session store, not a per-instance local state', () => {
    assert.match(source, /const draft = useScopedLimenStore\(\(s\) => s\.draft\)/);
    assert.match(source, /const draftMentions = useScopedLimenStore\(\(s\) => s\.draftMentions\)/);
    assert.match(source, /const setDraft = useScopedLimenStore\(\(s\) => s\.setDraft\)/);
    assert.match(source, /const setDraftState = useScopedLimenStore\(\(s\) => s\.setDraftState\)/);
    assert.doesNotMatch(source, /const \[draft, setDraft\] = useState/);
    assert.doesNotMatch(source, /const \[draftMentions, setDraftMentions\] = useState/);
});

test('composer wires draft changes straight into the shared store setter', () => {
    assert.match(
        source,
        /<AgentComposerWithUserLookup[\s\S]*?draft=\{draft\}[\s\S]*?mentions=\{draftMentions\}[\s\S]*?onDraftChange=\{setDraftState\}/,
    );
});

test('renders pending attachments in a dedicated row above the Composer input', () => {
    const composerStart = source.indexOf('<AgentComposerWithUserLookup');
    const composerEnd = source.indexOf('\n            />', composerStart);
    const composer = source.slice(composerStart, composerEnd);
    const attachmentPreviewStart = composer.indexOf('attachmentPreview={');
    const leadingActionStart = composer.indexOf('leadingAction={');
    const attachmentPreview = composer.slice(
        attachmentPreviewStart,
        leadingActionStart,
    );
    const leadingAction = composer.slice(leadingActionStart);

    assert.match(composer, /attachmentPreview=\{/);
    assert.match(attachmentPreview, /fileUpload\.pendingFiles\.map/);
    assert.match(attachmentPreview, /<LimenFileChip/);
    assert.match(composer, /leadingAction=\{\(/);
    assert.match(leadingAction, /ref=\{fileUpload\.fileInputRef\}/);
    assert.match(leadingAction, /onClick=\{fileUpload\.openFilePicker\}/);
    assert.match(leadingAction, /<span>上传附件<\/span>/);
    assert.match(leadingAction, /h-4 flex-none items-center gap-1/);
    assert.match(
        leadingAction,
        /text-\[var\(--agent-composer-secondary-text\)\]/,
    );
    assert.doesNotMatch(leadingAction, /fileUpload\.pendingFiles\.map/);
    assert.doesNotMatch(
        source.slice(source.indexOf('<div className={AGENT_CHIP_BAR_CLASS}>'), composerStart),
        /aria-label="添加附件"/,
    );
});

// T48 (BUG-1756) layering is exercised against the real portalled RightDrawer in AgentOverlayLayer.test.tsx.

// ---- T50.5（BUG-1783 体验兜底）：run 意外崩溃后重连会收到裸 HTTP 404，不能直接把这个 ----
// ---- 错误文案糊脸上——换成友好提示。isDeadRunNotFound 的判定逻辑 T55.7 起移到了 ----
// ---- useLimenThreadStream.ts（限次自动重试也要用它），这里只断言本文件从那边导入复用， ----
// ---- 不再自己重新定义一份（避免两处判定逻辑各写一份、后续改动漏改一处）。 ----
// ---- floating/docked 共享消息状态改造后，useLimenThreadStream 本身不再由 ----
// ---- LimenAgentOverlay 直接调用（改用 LimenThreadStreamContext 里的共享实例），----
// ---- 但 isDeadRunNotFound/MAX_AUTO_RETRY_ON_DEAD_RUN 仍然从同一处导入复用。 ----

// ---- T72.1：ClarificationCard/WriteConfirmCard 此前直接挂在列表根节点上，缺一层 ----
// ---- px-2 包装，左边距比正式回复气泡（949/962 行同款 px-2 外层）少 8px。 ----

test('wraps ClarificationCard and WriteConfirmCard in the same px-2 outer padding as reply bubbles', () => {
    const clarificationIndex = source.indexOf('{pendingCard && (');
    const confirmIndex = source.indexOf('{pendingWriteConfirmation && (');
    assert.ok(clarificationIndex >= 0 && confirmIndex >= 0);

    const clarificationBlock = source.slice(clarificationIndex, source.indexOf('<ClarificationCard', clarificationIndex));
    const confirmBlock = source.slice(confirmIndex, source.indexOf('<WriteConfirmCard', confirmIndex));
    // T89：容器改用逐项 spacing class（不再靠父级 gap-2.5），这两张卡片的外层现在多带
    // 一个 mt-2.5 保持原有垂直间距——只要求 px-2 仍在（不要求是唯一 class），断言本身
    // 的意图（对齐回复气泡左边距）不变。
    assert.match(clarificationBlock, /className="[^"]*\bpx-2\b[^"]*"/);
    assert.match(confirmBlock, /className="[^"]*\bpx-2\b[^"]*"/);
});

// ---- T117：isDeadRunNotFound 的消费方（getErrorMessage）连同 getErrorDetail 一起挪去了
// ---- limenErrorPresentation.ts（改名 getLimenErrorMessage/getLimenErrorDetail），那两个
// ---- 函数的分类边界值测试也一并搬到 limenErrorPresentation.test.ts 做真正的行为断言，不再
// ---- 用这种对 .tsx 源码字符串做正则的间接测法。这里只需要确认：本文件不再自己 import/
// ---- 重新定义 isDeadRunNotFound（真正需要它的逻辑已经不在这个文件里了）。 ----

test('does not import or redefine isDeadRunNotFound locally (its only consumer moved to limenErrorPresentation.ts)', () => {
    assert.doesNotMatch(
        source,
        /import \{ isDeadRunNotFound/,
        'isDeadRunNotFound consumer (getErrorMessage) moved out — this file should not import it anymore',
    );
    assert.doesNotMatch(source, /function isDeadRunNotFound/, 'must not redefine isDeadRunNotFound locally');
    assert.doesNotMatch(source, /function getErrorMessage/, 'must not redefine getErrorMessage locally — import getLimenErrorMessage instead');
});

test('imports getLimenErrorMessage/getLimenErrorDetail from limenErrorPresentation instead of defining its own', () => {
    assert.match(source, /getLimenErrorDetail/);
    assert.match(source, /getLimenErrorMessage/);
    assert.match(source, /from '\.\/limenErrorPresentation'/);
});

// ---- T55.7（T54 压测：27/30 次崩溃都是 dead-run 404）：改成限次自动重试，交给 ----
// ---- useLimenThreadStream 内部处理；这里只断言 UI 层正确接住 hook 暴露的 autoRetryAttempt/ ----
// ---- stalled 两个信号，具体的重试上限/停滞判定边界值测试在 useLimenThreadStream.test.ts。 ----

test('surfaces the hook\'s autoRetryAttempt and stalled signals instead of only Boolean(error)', () => {
    assert.match(
        source,
        /autoRetryAttempt,(?: subagentRecoverAttempt,)? stalled, justStopped(?:, guidance, prolonged)? \} = useSharedLimenThreadStream\(\);/,
    );
    // T64：展示条件从内联的 (Boolean(error) || stalled) 收敛进 limenErrorPresentation 的
    // 纯函数——原因是 dead-run 404 在自动重试额度内要抑制错误块（QC："报错后又自动重试
    // 成功，期望不要展示临时的报错"）。这里仍然断言"stalled 必须能触发错误块"这个原始
    // 意图（边界值测试在 limenErrorPresentation.test.ts）。
    assert.match(
        source,
        // F25：签名新增了 subagentRecoverAttempt/subagentDispatchPending（自动恢复期间抑制
        // 错误块 + 表象3「静默终止」的兜底出口）。这里只钉"error 和 stalled 仍在入参里"这个
        // 原始意图，不把整串参数写死——否则每加一个可选参数都要来改这条断言。
        /shouldShowLimenErrorBlock\(\{ error, stalled, autoRetryAttempt[^}]*\}\)/,
        'the retry block must still react to the stalled watchdog trip, not only a real SDK error',
    );
    assert.match(source, /error \? getLimenErrorMessage\(error\) : STALLED_MESSAGE/);
});

// ---- T117（BUG："AI回答中断后会话窗口什么都不显示，连报错都没有"）----

test('the error block also passes a collapsible detail (raw error text) to AgentErrorBlock', () => {
    assert.match(
        source,
        /detail=\{error \? getLimenErrorDetail\(error\) : undefined\}/,
        'A3 验收：折叠"查看详情"必须能看到原始错误——stalled-only（没有真实 error 对象）时如实不给 detail，不伪造',
    );
});

test('manual stop shows a light, non-error "已停止本次回答" hint that is mutually exclusive with the error block', () => {
    assert.match(source, /justStopped && !shouldShowLimenErrorBlock\(\{ error, stalled, autoRetryAttempt[^}]*\}\)/);
    assert.match(source, /已停止本次回答/);
});

// ---- T51（P0：批量建需求建到错误空间且无报错）：Abee 在同一 thread 里读操作正确带了 ----
// ---- space_id，写操作却没带——根因是前端只在"位置变化"时才带 page_context。改成每条 ----
// ---- 消息都带，不再依赖模型把 space_id 从早前的上下文记到写调用里。 ----

test('every message carries the page_context envelope — no longer gated on whether the location changed', () => {
    const sendStart = source.indexOf('const send = useCallback(');
    const sendEnd = source.indexOf('\n    );', sendStart);
    const body = source.slice(sendStart, sendEnd);
    assert.match(body, /buildLimenAgentSubmitText\(/);
    assert.match(body, /detached: contextDetached/);
    assert.doesNotMatch(body, /shouldSendContext\(/, 'must not reintroduce the incremental "only when location changed" gate');
});

// ---- T62.4（消息可复制）：user/assistant 气泡都挂 MessageCopyButton，流式中不挂。 ----

test('the user bubble wraps its copy button in a group/message container', () => {
    const userBranchStart = source.indexOf("if (item.type === 'user')");
    const userBranchEnd = source.indexOf("if (item.type === 'thinking')", userBranchStart);
    const body = source.slice(userBranchStart, userBranchEnd);
    assert.match(body, /group\/message relative flex max-w-\[92%\] items-start gap-1\.5 pl-7/);
    assert.match(body, /<MessageCopyButton text=\{item\.text\} className="left-0 top-1\/2 -translate-y-1\/2" \/>/);
    assert.match(
        body,
        /w-fit max-w-full rounded-bl-\[10px\] rounded-br-\[10px\] rounded-tl-\[10px\] rounded-tr-none bg-\[var\(--agent-user-message-bg\)\] px-4 py-3/,
    );
    assert.match(body, /text-\[14px\] leading-\[1\.3\] text-\[var\(--agent-user-message-text\)\]/);
});

test('the assistant text row uses the plain V5 layout and only renders copy after streaming', () => {
    const assistantBranchStart = source.indexOf("if (item.type === 'thinking')");
    const body = source.slice(assistantBranchStart);
    assert.match(body, /flex w-full flex-col gap-2\.5/);
    assert.doesNotMatch(body, /flex w-full flex-col gap-2\.5 px-1/);
    assert.match(body, /group\/message relative w-full max-w-full text-\[var\(--agent-message-primary-text\)\]/);
    assert.doesNotMatch(body, /group\/message[^\n]*pl-10/);
    assert.match(body, /flex min-w-0 items-start/);
    assert.match(body, /min-w-0 flex-1/);
    assert.match(body, /relative w-5 flex-none self-stretch/);
    assert.match(body, /<AgentMessageText text=\{item\.text\} streaming=\{item\.streaming\} variant="limenPlain" \/>/);
    assert.doesNotMatch(body, /rounded-xl bg-\[var\(--app-surface-alt\)\]/);
    assert.match(
        body,
        /\{!item\.streaming && \(\s*<MessageCopyButton text=\{item\.text\} className="right-0 top-0" \/>\s*\)\}/,
    );
});

test('Limen thinking rows share the 16px content inset and use the V5 status presentation', () => {
    const thinkingBranchStart = source.indexOf("if (item.type === 'thinking')");
    const body = source.slice(thinkingBranchStart, thinkingBranchStart + 700);

    assert.match(body, /<div key=\{item\.key\} className=\{spacingClass\}>/);
    assert.match(body, /<AgentThinkingBlock thinking=\{item\.thinking\} variant="limenV5" \/>/);
    assert.match(source, /<AgentThinkingBlock pending variant="limenV5" \/>/);
});

test('does not render the fallback pending row while a real progress row is running', () => {
    const messageListStart = source.indexOf('function LimenMessageList(');
    const overlayStart = source.indexOf('export function LimenAgentOverlay', messageListStart);
    const body = source.slice(messageListStart, overlayStart);

    assert.match(body, /const hasRunningThinking = timeline\.some\(/);
    assert.match(body, /item\.type === 'thinking' && item\.thinking\.status === 'running'/);
    assert.match(body, /isLoading && !stalled && !hasRunningThinking/);
});

test('the Limen message list uses the dedicated V5 padding class', () => {
    assert.match(source, /className=\{LIMEN_AGENT_MESSAGE_LIST_CLASS\}/);
    assert.doesNotMatch(source, /className=\{AGENT_MESSAGE_LIST_CLASS\}/);
});

/**
 * F25 事故复盘（2026-09-01，Jory 现场发现「悬浮球点击就报错」）：
 * useLimenEntityResolution 被加在了 `if (!open || !active) return null` **之后**，
 * 导致关窗时少跑一个 hook、开窗时多跑一个，React 抛 error #310
 * （Rendered more hooks than during the previous render）——点悬浮球必现「页面出错了」。
 *
 * 单测和 tsc 都抓不到这类错误（它只在运行时按渲染路径爆），所以在这里用源码守卫钉死：
 * 提前 return 之后不允许再出现 `const x = useXxx(` 形式的 hook 调用。
 */
test('no hook call may appear after the early `return null` guard (React #310)', () => {
    const guardIndex = source.indexOf('if (!open || !active) return null;');
    assert.notEqual(guardIndex, -1, '提前 return 守卫不存在了？先确认组件结构是否被重构');
    const afterGuard = source.slice(guardIndex);
    const hookCalls = afterGuard.match(/\bconst\s+\w+\s*=\s*use[A-Z]\w*\(/g) ?? [];
    assert.deepEqual(
        hookCalls,
        [],
        `提前 return 之后不得调用 hook（React #310）。发现：${hookCalls.join(', ')}。新增 hook 请加在守卫上方。`,
    );
});
