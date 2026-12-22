import type { QueryClient } from '@tanstack/react-query';
import { invalidateBugCollectionQueries } from '@/api/bugApi';
import {
    invalidateProjectCollectionQueries,
    invalidateRequirementCollectionQueries,
} from '@/api/requirementApi';
import type { LimenWriteInvalidationTarget } from './limenActionResultInvalidation';

/**
 * T77：把「域」落到真实 query key 上。
 *
 * 拆成独立文件而不是塞进 LimenThreadStreamContext 的 effect 里，是为了能单测——
 * T68/BUG-1881 两轮修复都是单测绿、线上死，教训就是这类"到底刷没刷对 key"的逻辑
 * 必须能被断言，而不是埋在组件 effect 里靠肉眼复核。
 * limenActionResultInvalidation.ts 保持纯函数（只认消息、不碰 queryClient），
 * 真正的副作用集中在这里一处。
 */
export function applyLimenWriteInvalidation(
    queryClient: QueryClient,
    targets: ReadonlySet<LimenWriteInvalidationTarget>,
): void {
    if (targets.has('bugs')) {
        // 列表/计数/汇总复用手动路径同一份逻辑，不另抄一份 key 列表。
        invalidateBugCollectionQueries(queryClient);
        // 手动路径改完 Bug 是拿接口返回体 setQueryData(['bug-detail', id]) 精确更新的，
        // AI 这条路径拿不到返回体，只能整前缀失效让详情页自己重拉。
        void queryClient.invalidateQueries({ queryKey: ['bug-detail'] });
    }

    if (targets.has('work-items')) {
        void queryClient.invalidateQueries({ queryKey: ['work-items'] });
        // 工作项执行页/详情抽屉用的是单数 key，跟列表不是同一前缀，会漏。
        void queryClient.invalidateQueries({ queryKey: ['work-item'] });
    }

    if (targets.has('requirement-detail')) {
        // 不带 id 的整前缀：codrive.work_item.save 更新已有工作项时不传 requirement_id，
        // 从工具参数根本拿不到需求 id（master 的旧链路同样不看参数，它看当前页面上下文）。
        // 这一个 key 覆盖 ['requirement', id, 'card', cardId]（节点/卡片状态）、documents、
        // artifacts、task-management、成员进度等全部需求详情数据。
        // 对 inactive 查询只标脏不重拉，开销可控。
        void queryClient.invalidateQueries({ queryKey: ['requirement'] });
    }

    if (targets.has('requirements')) invalidateRequirementCollectionQueries(queryClient);

    if (targets.has('projects')) {
        invalidateProjectCollectionQueries(queryClient);
        // 项目详情抽屉里的基本信息/成员/关联需求/风险各有各的 key，列表刷新覆盖不到。
        void queryClient.invalidateQueries({ queryKey: ['project-detail'] });
        void queryClient.invalidateQueries({ queryKey: ['project-members'] });
        void queryClient.invalidateQueries({ queryKey: ['project-related-requirements'] });
        void queryClient.invalidateQueries({ queryKey: ['project-related-requirements-count'] });
        void queryClient.invalidateQueries({ queryKey: ['project-risks'] });
    }

    if (targets.has('workbench')) {
        // 工作台是 ['workbench', 'work-items', …] / ['workbench', 'views', …]，
        // 跟 ['work-items'] 前缀对不上，只刷工作项列表的话工作台永远是旧的。
        void queryClient.invalidateQueries({ queryKey: ['workbench'] });
        void queryClient.invalidateQueries({ queryKey: ['workbench-my-requirements'] });
    }
}
