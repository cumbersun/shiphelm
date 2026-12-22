import type {
  CardDetailDocument,
  RequirementDocumentFile,
} from '@/types/requirementWorkflow';

/** 单个上下文徽章：扁平化的上游文档入口 */
export interface ContextChip {
  key: string;
  label: string;
  /** 当前节点的"任务默认"标识用，禁用入口 */
  cardId: string;
  phaseName: string;
  file: RequirementDocumentFile | null;
  /** 暂无产出（无 file）则禁用 */
  disabled: boolean;
}

/** 历史产出卡片项：一个 task 对应一张卡片 */
export interface HistoryDocItem {
  /** 优先使用 task id，无 task 时回退 file 主键 */
  key: string;
  taskId: string | null;
  /** v1 / v2 / v3 ... 版本号文本 */
  version: string;
  createdAt: number | null;
  files: CardDetailDocument[];
  /** 任务级状态：success / failed / running 等 */
  taskStatus?: string;
  /** 是否被推导为"最终稿" */
  isFinal: boolean;
  /** 产出者名 */
  producerName: string;
}

/** 底部坞工具下拉项 */
export interface ToolChoice {
  /** launchPlatform：用于发起 launch 时的 platform 字段 */
  platform: string;
  displayName: string;
}
