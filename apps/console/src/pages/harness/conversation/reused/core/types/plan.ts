// 通用 plan_create / plan_update 工具的计划快照类型（thread 级单例）。
// 与后端 limen/agents/thread_state.py 的 Plan / PlanItem 对齐；状态枚举为
// pending/running/done/failed（注意与 deep-research 的 completed 不同，二者是两套）。

export type PlanStatus = "pending" | "running" | "done" | "failed"

export interface PlanItem {
  id: string
  title: string
  status: PlanStatus
  note?: string | null
}

export interface Plan {
  items: PlanItem[]
  created_at: string
  updated_at: string
}
