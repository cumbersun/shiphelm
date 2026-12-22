import {
    IconMessage2Ai,
    IconAiGateway,
    IconBell,
    IconBook,
    IconChartLine,
    IconMessage,
    IconRocket,
    IconUsers,
    IconHistory,
} from '@/components/ui/icons';
import type { Me } from '@/lib/types';
const plannedModules = [
    {
        key: 'announcements',
        title: '通知公告',
        group: '信息内容',
        icon: IconBell,
        description: '人工发布维护、故障说明和上线通知，面向全体或指定用户。',
    },
    {
        key: 'releases',
        title: '版本更新',
        group: '信息内容',
        icon: IconRocket,
        description: '维护面向 Codrive 用户的功能更新说明。',
    },
    {
        key: 'help',
        title: '帮助中心',
        group: '信息内容',
        icon: IconBook,
        description: '整理 Codrive 使用指引与帮助内容。',
    },
    { key: 'mcp-statistics', title: 'MCP 统计', group: '反馈分析', icon: IconChartLine, description: '查看 MCP 工具使用、业务变更与运行状态。' },
    {
        key: 'feedback',
        title: '产品反馈',
        group: '反馈分析',
        icon: IconMessage,
        description: '收集和跟进 Codrive 本身的使用反馈。',
    },
    {
        key: 'analytics',
        title: '数据分析',
        group: '反馈分析',
        icon: IconChartLine,
        description: '查看 Codrive 使用情况与运营效果数据。',
    },
].map((module) => ({
    ...module,
    path: `/${module.key}`,
    planned: !['announcements','mcp-statistics'].includes(module.key),
    admin: false,
}));
export const businessModules = [...plannedModules, {
    key: 'harness', title: 'Abee Harness', group: 'AI能力',
    icon: IconMessage2Ai, description: '授权成员编辑、提交和回退专家配置；普通试用无需授予此模块。',
    path: '/harness', planned: false, admin: false,
}];
export const adminModules = [
    {
        key: 'access',
        title: '人员权限',
        group: '后台管理',
        icon: IconUsers,
        description: '管理后台成员、访问状态与业务模块授权。',
        path: '/access',
        planned: false,
        admin: true,
    },
    {
        key: 'audit',
        title: '操作记录',
        group: '后台管理',
        icon: IconHistory,
        description: '查看后台管理变更及完整的前后记录。',
        path: '/audit',
        planned: false,
        admin: true,
    },
    {
        key: 'storage',
        title: '代理工具',
        group: '内部工具',
        icon: IconAiGateway,
        description: '上传和管理 test / prod 环境的本地网关程序包与安装文件。',
        path: '/storage',
        planned: false,
        admin: true,
    },
];
export const allModules = [...businessModules, ...adminModules];
export function visibleModules(me: Me) {
    return allModules.filter(
        (module) =>
            me.role === 'admin' ||
            (!module.admin && me.moduleKeys.includes(module.key)),
    );
}
