import { type ReactNode, type Ref } from 'react';
import type { ActivityMentionUser } from '@/api/activityApi';
import { useAllUsersQuery } from '@/api/requirementApi';
import { useCurrentUserStore } from '@/store/useCurrentUserStore';

// Figma 4431-153474：提及就是一段品牌蓝文字，没有头像也没有胶囊底色。
// 提及自己时靠字重加粗区分——稿子没给这一档，去掉底色后总得留个可分辨的差别。
const mentionChipClassName = 'activity-mention text-[14px] leading-[1.5]';
const mentionDefaultClassName = `${mentionChipClassName} text-[var(--color-link-default,var(--app-accent))]`;
const mentionSelfClassName = `${mentionChipClassName} font-normal text-[var(--color-link-default,var(--app-accent))]`;

function mentionNameFromChildren(children: ReactNode) {
    const text = String(children ?? '').replace(/^@/, '').trim();
    return text || '用户';
}

function MentionChipView({
    contentEditable,
    contentRef,
    isSelf,
    name,
    userId,
}: {
    contentEditable: boolean;
    contentRef?: Ref<HTMLSpanElement>;
    isSelf: boolean;
    name: string;
    userId: string;
}) {
    return (
        <span
            ref={contentRef}
            aria-label={isSelf ? `提及你 ${name}` : `提及 ${name}`}
            className={isSelf ? mentionSelfClassName : mentionDefaultClassName}
            contentEditable={contentEditable ? undefined : false}
            data-mention-self={isSelf ? 'true' : undefined}
            data-mention-user-id={userId}
        >
            {/* @ 是提及的一部分，name 本身不带，这里补上 */}
            @{name}
        </span>
    );
}

function DirectoryActivityMentionChip({
    children,
    contentEditable,
    contentRef,
    currentUserId,
    userId,
}: {
    children?: ReactNode;
    contentEditable: boolean;
    contentRef?: Ref<HTMLSpanElement>;
    currentUserId: string;
    userId: string;
}) {
    const directoryUsers = useAllUsersQuery({ status: 'ACTIVE', pageSize: 100 });
    const directoryUser = directoryUsers.data?.find((user) => user.id === userId || user.userId === userId);
    const name = directoryUser?.username || mentionNameFromChildren(children);
    const isSelf = Boolean(currentUserId) && (currentUserId === userId || currentUserId === directoryUser?.userId || currentUserId === directoryUser?.id);
    return (
        <MentionChipView
            contentEditable={contentEditable}
            contentRef={contentRef}
            isSelf={isSelf}
            name={name}
            userId={userId}
        />
    );
}

export function ActivityMentionChip({
    userId,
    children,
    mentionedUsers,
    contentRef,
    contentEditable = false,
}: {
    userId: string;
    children?: ReactNode;
    mentionedUsers?: ActivityMentionUser[];
    contentRef?: Ref<HTMLSpanElement>;
    contentEditable?: boolean;
}) {
    const currentUserId = useCurrentUserStore((state) => state.user?.userId?.trim() || '');
    const mentioned = mentionedUsers?.find((user) => user.id === userId);
    if (!mentioned) {
        return (
            <DirectoryActivityMentionChip
                contentEditable={contentEditable}
                contentRef={contentRef}
                currentUserId={currentUserId}
                userId={userId}
            >
                {children}
            </DirectoryActivityMentionChip>
        );
    }
    const name = mentioned.username || mentionNameFromChildren(children);
    return (
        <MentionChipView
            contentEditable={contentEditable}
            contentRef={contentRef}
            isSelf={Boolean(currentUserId) && currentUserId === userId}
            name={name}
            userId={userId}
        />
    );
}
