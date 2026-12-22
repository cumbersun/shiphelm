import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { Avatar } from '@gate/gate-ui';
import { Popover } from '@gate/popover';
import type { LarkChatSearchItem } from '@/api/larkChatApi';
import { EmptyState } from '@/ui/EmptyState';
import { CollabChatCheckIcon, CollabChatSearchIcon } from './collabChatIcons';
import { COLLAB_CHAT_COPY } from './collabChatCopy';

/** 标记浮层自身，供 CollabChatField 的「点外部收起」把 Portal 内的点击排除掉 */
export const COLLAB_CHAT_PANEL_ATTR = 'data-collab-chat-panel';

/** 与确认弹窗同一档，保证盖在详情抽屉之上 */
const COLLAB_CHAT_PANEL_Z_INDEX = 1600;

/**
 * 搜索框 + 可绑定群列表（Figma 6180-5037）。
 * 服务端用 tenant token 搜群，只能搜到机器人已在的群，所以空结果要给引导文案。
 */
export function CollabChatSearchList({
    keyword,
    items,
    loading,
    selectedChatId,
    disabled,
    onKeywordChange,
    onSelect,
}: {
    keyword: string;
    items: LarkChatSearchItem[];
    loading: boolean;
    selectedChatId?: string;
    disabled?: boolean;
    onKeywordChange: (value: string) => void;
    onSelect: (item: LarkChatSearchItem) => void;
}) {
    // 面板是点「绑定现有群」/「换绑群」才出现的，出现即代表用户要搜，直接给焦点
    const inputRef = useRef<HTMLInputElement>(null);
    useEffect(() => {
        inputRef.current?.focus();
    }, []);

    // 浮层渲染在 Portal 里，拿不到搜索框的宽度，得自己测着跟；侧栏可以拖宽，所以要监听
    const anchorRef = useRef<HTMLDivElement>(null);
    const [panelWidth, setPanelWidth] = useState<number>();
    useLayoutEffect(() => {
        const anchor = anchorRef.current;
        if (!anchor) return;
        const sync = () => setPanelWidth(anchor.getBoundingClientRect().width);
        sync();
        const observer = new ResizeObserver(sync);
        observer.observe(anchor);
        return () => observer.disconnect();
    }, []);

    // 等用户真的输入了再展开：飞书搜群接口不传 query 只会返回 0 条，
    // 一上来就铺个「没找到」反而像功能坏了
    const opened = keyword.trim() !== '';

    const panel = (
        <div
            {...{ [COLLAB_CHAT_PANEL_ATTR]: '' }}
            className="flex flex-col overflow-hidden rounded-[8px] border border-solid border-[var(--color-line-divider-strong,#f2f3f4)] bg-[var(--color-layer-1,#fff)] p-1 shadow-[0px_4px_14px_0px_rgba(0,0,0,0.08)]"
            style={{ width: panelWidth }}
        >
            {loading ? (
                <p className="m-0 px-2 py-2.5 text-[13px] text-[var(--color-text-text-tertiary,#a0a3a7)]">搜索中…</p>
            ) : items.length === 0 ? (
                <EmptyState className="px-2 py-4" label={COLLAB_CHAT_COPY.searchEmpty} />
            ) : (
                // 最多露 5 项（每项 40px = 20px 头像 + 上下各 10px 内边距），再多滚动
                <div className="flex max-h-[200px] w-full flex-col overflow-y-auto">
                    {items.map((item) => {
                        const selected = item.chatId === selectedChatId;
                        return (
                            <button
                                key={item.chatId}
                                className={[
                                    'flex w-full min-w-0 items-center gap-2 rounded-[6px] border-0 px-2 py-2.5 text-left transition-colors',
                                    selected
                                        ? 'bg-[var(--color-cmpt-input,#f5f6f7)]'
                                        : 'bg-transparent hover:bg-[var(--color-cmpt-input,#f5f6f7)]',
                                    disabled ? 'cursor-not-allowed opacity-60' : 'cursor-pointer',
                                ].join(' ')}
                                disabled={disabled}
                                type="button"
                                onClick={() => onSelect(item)}
                            >
                                <Avatar autoContrast name={item.name} rounded size={20} src={item.avatar} />
                                <span className="min-w-0 flex-1 truncate text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)]">
                                    {item.name}
                                </span>
                                {selected ? (
                                    <CollabChatCheckIcon className="size-4 shrink-0 text-[var(--color-text-text-primary,#070808)]" />
                                ) : null}
                            </button>
                        );
                    })}
                </div>
            )}
        </div>
    );

    return (
        // 浮层不占文档流：这一栏挂在详情侧栏最底部，面板要能盖在上方内容之上。
        // 默认朝上（top-start），上方也放不下时 flip 会自动翻到下面。
        <Popover
            content={panel}
            mode="controlled"
            offset={8}
            opened={opened}
            position="top-start"
            withinPortal
            zIndex={COLLAB_CHAT_PANEL_Z_INDEX}
        >
            <div
                ref={anchorRef}
                className="flex w-full items-center gap-1.5 rounded-[6px] border border-solid border-[var(--color-cmpt-component-active,#303236)] bg-[var(--color-cmpt-input,#f5f6f7)] px-2 py-[5px] focus-within:border-[var(--color-cmpt-component-active,#303236)]"
            >
                <CollabChatSearchIcon className="size-4 shrink-0 text-[var(--color-text-text-tertiary,#a0a3a7)]" />
                <input
                    ref={inputRef}
                    className="min-w-0 flex-1 border-0 bg-transparent p-0 text-[14px] font-medium leading-[1.3] text-[var(--color-text-text-primary,#070808)] outline-none placeholder:text-[var(--color-text-text-tertiary,#a0a3a7)]"
                    disabled={disabled}
                    placeholder={COLLAB_CHAT_COPY.searchPlaceholder}
                    value={keyword}
                    onChange={(event) => onKeywordChange(event.target.value)}
                />
            </div>
        </Popover>
    );
}
