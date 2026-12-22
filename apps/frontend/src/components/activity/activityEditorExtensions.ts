import {
    CharacterCount,
    Highlight,
    NotionColorPicker,
    Placeholder,
    StarterKit,
    TextColor,
    TextStyle,
    UniqueID,
    type AnyExtension,
} from '@domternal/core';
import {
    BlockContextMenu,
    BlockHandle,
    KeyboardReorder,
    SmartPaste,
} from '@domternal/extension-block-controls';
import { Image } from '@domternal/extension-image';
import { Markdown } from '@domternal/extension-markdown';
import {
    Mention,
    type MentionItem,
} from '@domternal/extension-mention';
import { ActivityMentionSuggestion, createActivityMentionSuggestionRenderer } from './activityMentionSuggestion';
import { Table, TableCell, TableHeader, TableRow } from '@domternal/extension-table';
import type { ActivityAttachmentInput, ActivityMentionUser } from '@/api/activityApi';
import { createActivityMentionMarkdown } from './activityMentionMarkdown';
import { createActivityColorHref, hasActivityColorAttrs, type ActivityColorAttrs } from './activityColorMarkdown';
import { buildActivitySlashItems, createActivitySlashRenderer } from './activitySlashMenu';
import { ActivitySlashCommand } from './activitySlashCommand';
import { ActivityCodeHighlight } from './activityCodeHighlight';
import { ActivityTableView } from './activityTableView';
import { ABEE_AVATAR_URL } from './abeeAvatar';
import { ABEE_MENTION_USER_ID } from './activityAbeeMentionShared';

const defaultPlaceholder = '支持 / 打开菜单，@ 提及他人';

/** 评论 @ 列表置顶的 Abee 虚拟用户（非平台目录账号）。 */
export const ABEE_MENTION_USER: ActivityMentionUser = {
    id: ABEE_MENTION_USER_ID,
    username: 'Abee',
    avatarUrl: ABEE_AVATAR_URL,
};

export type ActivityUploadedFile = {
    url: string;
    attachment: ActivityAttachmentInput;
};

export type ActivityEditorExtensionOptions = {
    placeholder?: string;
    maxCharacters?: number;
    canUploadAttachments?: boolean;
    fetchMentions: (query: string) => Promise<ActivityMentionUser[]>;
    /** Abee 思考/流式期间置灰 @ 列表中的 Abee，仍可选其它协作者。 */
    abeeMentionDisabled?: boolean;
    abeeMentionEnabled?: boolean;
    openAttachmentPicker?: () => void;
    openMediaPicker?: () => void;
    uploadFile?: (file: File) => Promise<ActivityUploadedFile>;
};

function matchesMentionQuery(user: ActivityMentionUser, query: string): boolean {
    const keyword = query.trim().toLocaleLowerCase();
    if (!keyword) return true;
    return (
        user.username.toLocaleLowerCase().includes(keyword)
        || user.id.toLocaleLowerCase().includes(keyword)
    );
}

/** 将 Abee 固定插到候选最前；有关键词时仅在匹配时保留。 */
function withAbeeMentionFirst(users: ActivityMentionUser[], query: string): ActivityMentionUser[] {
    const rest = users.filter((user) => user.id !== ABEE_MENTION_USER.id);
    if (!matchesMentionQuery(ABEE_MENTION_USER, query)) return rest;
    return [ABEE_MENTION_USER, ...rest];
}

function toMentionItems(users: ActivityMentionUser[], abeeMentionDisabled: boolean): MentionItem[] {
    return users.map((user) => ({
        id: user.id,
        label: user.username,
        avatarUrl: user.avatarUrl,
        ...(abeeMentionDisabled && user.id === ABEE_MENTION_USER.id
            ? { disabled: true as const }
            : {}),
    }));
}



/** Notion-style Domternal extensions used by the Moments composer. */
export function createActivityEditorExtensions(options: ActivityEditorExtensionOptions): AnyExtension[] {
    const placeholder = options.placeholder || defaultPlaceholder;

    return [
        StarterKit.configure({
            heading: { levels: [1, 2, 3] },
            listIndent: true,
            link: { openOnClick: false },
        }),
        UniqueID,
        Placeholder.configure({
            placeholder: ({ node }) => (node.type.name === 'paragraph' ? placeholder : ''),
            showOnlyCurrent: true,
        }),
        CharacterCount.configure({
            mode: 'textSize',
        }),
        TextStyle,
        TextColor,
        Highlight,
        NotionColorPicker,
        BlockHandle.configure({ nested: true }),
        BlockContextMenu.configure({
            copyLinkEnabled: false,
        }),
        ActivitySlashCommand.configure({
            items: (defaults) => buildActivitySlashItems(defaults, options.openAttachmentPicker, options.openMediaPicker),
            render: createActivitySlashRenderer(),
        }),
        SmartPaste,
        KeyboardReorder,
        Mention.configure({
            HTMLAttributes: {
                class: 'activity-mention mention',
            },
            renderHTML: ({ node, HTMLAttributes }) => [
                'span',
                {
                    ...HTMLAttributes,
                    'data-type': 'mention',
                    'data-mention-user-id': node.attrs.id,
                    class: 'activity-mention mention',
                },
                `@${String(node.attrs.label ?? '')}`,
            ],
            renderText: ({ node }) => `@${String(node.attrs.label ?? '')}`,
        }),
        ActivityMentionSuggestion.configure({
            char: '@',
            name: 'user',
            items: async ({ query }) => {
                const abeeMentionDisabled = options.abeeMentionDisabled ?? false;
                try {
                    const users = await options.fetchMentions(query);
                    return toMentionItems(options.abeeMentionEnabled === false ? users.filter((user) => user.id !== ABEE_MENTION_USER.id) : withAbeeMentionFirst(users, query), abeeMentionDisabled);
                } catch {
                    return toMentionItems(options.abeeMentionEnabled === false ? [] : withAbeeMentionFirst([], query), abeeMentionDisabled);
                }
            },
            render: createActivityMentionSuggestionRenderer(),
        }),
        Markdown.configure({
            paste: true,
            tightLists: true,
            specs: {
                nodes: {
                    mention(state, node) {
                        const id = typeof node.attrs.id === 'string' ? node.attrs.id : '';
                        const label = typeof node.attrs.label === 'string' ? node.attrs.label : '';
                        state.write(id ? createActivityMentionMarkdown(id, label) : `@${label}`);
                    },
                },
                marks: {
                    textStyle: {
                        open: (_state, mark) => (hasActivityColorAttrs(mark.attrs as ActivityColorAttrs) ? '[' : ''),
                        close: (_state, mark) => {
                            const attrs = mark.attrs as ActivityColorAttrs;
                            if (!hasActivityColorAttrs(attrs)) return '';
                            return `](${createActivityColorHref(attrs)})`;
                        },
                    },
                },
            },
        }),
        Image.configure({
            allowBase64: false,
            uploadHandler: options.uploadFile
                ? async (file) => (await options.uploadFile!(file)).url
                : null,
            onUploadError: () => undefined,
        }),
        Table.configure({ View: ActivityTableView }),
        TableRow,
        TableCell,
        TableHeader,
        ActivityCodeHighlight,
    ];
}

export { defaultPlaceholder };
