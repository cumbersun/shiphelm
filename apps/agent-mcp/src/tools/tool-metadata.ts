import type { ToolAnnotations } from '@modelcontextprotocol/sdk/types.js';
import { isAgentMcpWriteTool } from './tool-catalog';

const SEGMENT_TITLES: Readonly<Record<string, string>> = {
    abee: 'Abee',
    bitable: '多维表格',
    case_markdown: 'Markdown 用例',
    case_review: '用例评审',
    daily: '群日报',
    enum: '枚举',
    image: '图片',
    lark_chat: '飞书群',
    review: '评审',
    schedule: '排期',
    spreadsheet: '电子表格',
    task: '任务',
    upload: '上传',
    view: '视图',
    wiki: '知识库',
    workbench: '工作台',
    action: '动作',
    activity: '动态区',
    attachment: '附件',
    artifact: '业务文档',
    audit: '审计',
    bug: 'Bug',
    business: '业务线',
    case_field_rule: '用例字段规则',
    case_set: '用例集',
    case_write_request: '用例写请求',
    comment: '评论',
    context: '上下文',
    entity: '实体',
    gate: '闸口',
    iteration: '迭代',topic:'议题',discussion:'讨论',knowledge:'知识',material:'材料',
    calendar:'日历',
    lark: '飞书',
    document: '文档',
    node: '节点',
    mission: '独立任务',
    feedback: '反馈单',
    release: '发布看板',
    workload: '统一工作量',
    project: '项目',
    requirement: '需求',
    requirement_node: '需求节点',
    requirements: '需求',
    space: '空间',
    stage: '阶段',
    template: '模板',
    user: '用户',
    work_item: '工作项',
};

const ACTION_TITLES: Readonly<Record<string, string>> = {
    batch_get: '批量查询',
    batch_grant: '批量授权',
    complete: '完成上传',
    daily_summaries: '查询群总结',
    import: '导入',
    node: '读取节点',
    prepare: '准备上传',
    records: '查询记录',
    sheets: '查询工作表',
    submit: '提交',
    todos: '查询待办',
    upload: '上传',
    artifacts: '查询产物',
    assign: '分配成员',
    blocks: '查询块',
    browse: '浏览',
    context: '读取上下文',
    create: '创建',
    delete: '删除',
    enums: '查询枚举',
    get: '读取详情',
    query: '查询',
    preview:'预览',act:'流转',
    link: '关联',
    list: '查询列表',
    me: '读取当前用户',
    pass: '通过',
    remind: '催办',
    remind_candidates: '查询可催办对象',
    read: '读取',
    resolve: '解析',
    save: '保存',
    result: '查询结果',
    search: '搜索',
    transition: '完成节点',
    update: '更新',
    advance: '推进',
};

export type AgentMcpToolKind = 'read' | 'write';

/** 从稳定工具名生成供人阅读的标题，避免管理端另建一份易漂移目录。 */
export function agentMcpToolTitle(name: string): string {
    const segments = name.replace(/^codrive\./, '').split('.');
    const action = segments.pop() ?? name;
    const subject = segments
        .map((segment) => SEGMENT_TITLES[segment] ?? segment)
        .join(' · ');
    const actionTitle = ACTION_TITLES[action] ?? action;
    return subject ? `${subject} · ${actionTitle}` : actionTitle;
}

export function agentMcpToolKind(name: string): AgentMcpToolKind {
    return isAgentMcpWriteTool(name) ? 'write' : 'read';
}

/** 描述 Agent 对话到平台业务的真实执行边界，不暴露内部接口路径。 */
export function agentMcpToolLogic(name: string): string {
    if (isAgentMcpWriteTool(name)) {
        return '默认生成确认快照并等待用户确认；用户明确预授权当前动作/自动化范围时，经用户确认一次授权范围后，可在该范围、有效期和次数内免除重复确认。始终以当前登录用户身份调用，agent-mcp 校验参数，平台后端再次校验权限、对象状态和业务规则并审计写入。';
    }
    return 'Agent 以当前登录用户身份调用；agent-mcp 校验参数和可见范围后读取平台数据，并返回结构化结果，不改变业务状态。';
}

export function agentMcpToolAnnotations(name: string): ToolAnnotations {
    const write = isAgentMcpWriteTool(name);
    return {
        title: agentMcpToolTitle(name),
        readOnlyHint: !write,
        destructiveHint: name === 'codrive.work_item.delete' || name === 'codrive.mission.delete',
        idempotentHint: !write,
        openWorldHint: false,
    };
}
