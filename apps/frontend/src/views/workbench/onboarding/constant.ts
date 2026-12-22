export const WORKBENCH_TOUR_STEPS = [
    { target: '[data-workbench-tour="entry"]', title: '打开工作台', description: '点击左侧「工作台」或「下一步」，进入工作台。' },
    { target: '.workbench-view-toolbar [role="tab"]:nth-child(1)', title: '看板', description: '按待处理、处理中、待完成、已完成查看工作项。' },
    { target: '.workbench-view-toolbar [role="tab"]:nth-child(2)', title: '列表', description: '在列表中集中查看工作项。' },
    { target: '.workbench-view-toolbar [role="tab"]:nth-child(3)', title: '日历', description: '按日期查看工作项排期。' },
    { target: '.workbench-filter-trigger', title: '筛选', description: '按条件缩小工作项的展示范围。' },
    { target: '[data-workbench-tour="more"], [data-workbench-tour="settings"]', title: '更多', description: '「查看所有任务」控制看板和列表的展示范围。「隐藏已完成任务」可在当前范围内隐藏已完成项。' },
    { target: '.sidebar-notifications', title: '打开消息中心', description: '点击左侧铃铛或「下一步」，打开消息中心。' },
    { target: '.notification-tabs [role="tablist"]', title: '查看消息分类', description: '在「全部」「协作」「Abee」「公告」之间切换，查看对应的消息。' },
] as const;
