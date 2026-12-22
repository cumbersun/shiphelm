/** 协作群文案（PRD 2.5 / 2.7 / 2.8）。 */
export const COLLAB_CHAT_COPY = {
    title: '协作群',
    modeAuto: '自动拉群',
    modeBind: '绑定现有群',
    searchPlaceholder: '搜索群名称',
    // 服务端用 tenant token 只能搜到机器人已在的群，所以空结果直接给操作指引，
    // 不说「换个关键词」——换关键词也搜不到没加机器人的群
    searchEmpty: '没找到？请先在 Lark 群添加 Codriver 机器人',
    openChat: '打开群',
    rebind: '换绑群',
    unbind: '解绑',
    retry: '重试',
    abeeMissing: 'Abee 未入群',
    tabMissing: 'Codrive 链接未写入标签页',
    skippedTip: (count: number) => `${count} 人未加入群`,
    skippedReason(reason: string) {
        if (reason === 'no_lark_id') return '未绑定飞书账号';
        if (reason === 'rejected_by_lark') return '飞书未识别该账号';
        return reason;
    },
    // 群名放在正文完整展示，避免确认标题的行数限制截断关键信息。
    confirmBind: () => ({
        title: '群绑定',
        confirmationPrefix: '确认绑定',
        description: '需保证机器人「Codriver」在群内才能生效。',
        confirmText: '绑定',
    }),
    confirmRebind: () => ({
        title: '群绑定',
        confirmationPrefix: '确认换绑为',
        description: '需保证机器人「Codriver」在群内才能生效。',
        confirmText: '绑定',
    }),
    confirmRecreate: (name: string) => ({
        title: '确认重新拉群?',
        description: `将解除与「${name}」的关联并新建群，原群不会解散。`,
        confirmText: '确定',
    }),
    confirmUnbind: (name: string) => ({
        title: `确认解绑「${name}」?`,
        description: `解绑后，本页将不再关联「${name}」。`,
        confirmText: '解绑',
    }),
    cancel: '取消',
    // 写操作的成功提示：群名可能很长，统一交给 notifySuccess 截断
    successCreate: '协作群已创建',
    successRecreate: '已重新拉群',
    successBind: (name: string) => `已绑定「${name}」`,
    successRebind: (name: string) => `已换绑至「${name}」`,
    successUnbind: '已解绑',
    successRepair: '已重试成功',
    repairStillFailed: '重试仍未成功，请稍后再试',
} as const;
