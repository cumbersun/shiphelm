package logic

import "gateai_aicp/apps/backend/internal/productacceptance"

func acceptanceAlertEnvironment(environment string) string {
	switch environment {
	case "prod":
		return "生产"
	case "pre":
		return "预发"
	case "test":
		return "测试"
	case "dev":
		return "开发"
	default:
		return "其他"
	}
}

func acceptanceAlertDetail(detail productacceptance.AlertNoticeDetail) (string, string) {
	stage := map[string]string{"eligibility": "入池资格校验", "assignment": "复核人分配", "generation": "任务创建", "notification": "通知发送", "schedule": "定时调度", "reconciliation": "需求或人员信息同步"}[detail.Stage]
	if stage == "" {
		stage = "复核流程"
	}
	reason, advice := "处理发生异常", "请按通知编号核查后台记录，修复异常原因"
	switch detail.ReasonCode {
	case "requirement_pmo_unavailable":
		reason, advice = "需求 PMO 缺失或不唯一", "请为需求配置唯一有效的 PMO，修复后由原批次继续建单"
	case "leader_mapping_missing":
		reason, advice = "未找到一级业务线的 Leader 配置", "请检查 Nacos LeaderBusinesses；已由 PMO 代指派的任务需转派实际复核人"
	case "leader_user_missing_inactive_or_ambiguous", "reviewer_unavailable":
		reason, advice = "复核人账号或资格无效", "请检查账号、在职、角色、业务线及空间配置，必要时显式改派实际复核人"
	case "no_non_self_owner":
		reason, advice = "没有符合条件且非执行 PD 本人的 Owner", "请检查二级及一级业务线的有效 PD Owner；PMO 代指派任务需转派实际复核人"
	case "leader_is_execution_pd", "leader_unresolved":
		reason, advice = "Leader 无法确定或与执行 PD 为同一人", "请由需求 PMO 将任务转派给有效且非执行 PD 的实际复核人"
	case "primary_pd_missing", "primary_pd_ambiguous", "primary_pd_invalid":
		reason, advice = "主执行 PD 缺失、不唯一或资格无效", "请核对需求主执行 PD 及其有效角色、在职和同步范围"
	case "business_missing", "business_scope_invalid":
		reason, advice = "业务线或所属空间配置无效", "请检查主导业务线、空间状态及业务线与空间关联"
	case "business_hierarchy_invalid":
		reason, advice = "业务线层级异常，无法确认一级归属", "请检查业务线父子关系、有效状态及 Leader 映射是否配置在一级业务线"
	case "grade_invalid":
		reason, advice = "需求等级无效", "请核对需求等级是否为 L2、L3 或 L4"
	case "report_evidence_missing":
		reason, advice = "缺少有效的 PD 验收报告快照", "请核查 PD 验收完成记录及对应报告快照"
	case "notification_failed":
		reason, advice = "任务已创建，但飞书通知发送失败", "请检查 Lark 通知配置和收件人飞书身份；修复后通知会单独重试，无需重建任务"
	case "worker_busy":
		reason, advice = "到点时后台执行器仍忙，未建立新批次", "请按计划执行时间核查后台执行日志，确认本次是否需要人工安排"
	case "timer_late", "unobserved_plan":
		reason, advice = "错过计划触发时刻，未建立新批次", "请核查服务运行和配置生效时间，人工处理本次漏跑"
	case "establishment_failed":
		reason, advice = "定时批次建立失败", "请按计划执行时间核查后台日志、数据库及配置，确认本次是否需要人工安排"
	case "generation_failed":
		reason, advice = "复核任务创建失败", "请按通知编号核查后台原始错误；修复后恢复原批次，不重新抽选"
	case "source_reconciliation_failed":
		reason, advice = "需求信息重核失败", "请检查需求和验收报告源数据，修复后由后台重新核验"
	case "identity_reconciliation_failed":
		reason, advice = "人员信息重核失败", "请检查人员账号、角色、业务线与同步数据，修复后由后台重新核验"
	}
	status := "待处理"
	if detail.Resolved {
		status = "已恢复"
		advice = ""
	}
	return status + " · " + stage + "：" + reason, advice
}
