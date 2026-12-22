package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/feedback"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Agent 路由不一定经过页面列表的 scope 注入器。空授权与未注入必须区别处理。
func CaseAgentManagementContext(ctx context.Context, service *svc.ServiceContext) (context.Context, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return ctx, cerr
	}
	data, _ := ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{})
	if _, ok := data["authorized_business_ids"].([]string); ok {
		return ctx, nil
	}
	var ids []string
	var err error
	if service.BusinessScopeRepo == nil {
		return ctx, casePermissionDenied("无法确定当前用户的业务线")
	}
	if caseIsSystemAdmin(ctx) {
		ids, err = service.BusinessScopeRepo.GetAllBusinessIDs(ctx)
	} else {
		ids, err = service.BusinessScopeRepo.GetBusinessIDsByUserID(ctx, uid)
	}
	if err != nil {
		return ctx, caseSetErr(err)
	}
	scoped := map[string]interface{}{}
	maps.Copy(scoped, data)
	scoped["authorized_business_ids"] = ids
	return context.WithValue(ctx, ctxkey.PermissionDataKey, scoped), nil
}

type CaseAgentCommand struct {
	RequestID string          `json:"request_id"`
	Fields    json.RawMessage `json:"fields"`
}

func RunCaseAgentCommand(ctx context.Context, service *svc.ServiceContext, tool, id, userID string, cmd CaseAgentCommand) (json.RawMessage, *CaseError) {
	uid, cerr := caseOperator(ctx)
	if cerr != nil {
		return nil, cerr
	}
	if strings.TrimSpace(cmd.RequestID) == "" || len(cmd.RequestID) > 128 {
		return nil, caseInvalidParam("request_id 必填且最多 128 字符", "重试同一次写入请沿用原值")
	}
	fingerprint, err := feedback.RequestFingerprint("POST", tool+"/"+id+"/"+userID, cmd.Fields)
	if err != nil {
		return nil, caseInvalidParam("写入参数无效", err.Error())
	}
	caller, _ := json.Marshal(map[string]string{"user_id": uid})
	target, _ := json.Marshal(map[string]string{"tool": tool, "fingerprint": fingerprint})
	var result json.RawMessage
	err = service.DefaultDB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 所有业务写入（含模块创建、归档）与幂等回执使用同一事务。
		s := svc.ServiceContext{
			Config: *service.Conf(), DefaultDB: tx, ModelStores: service.ModelStores,
			CaseSetRepo: repo.NewCaseSetRepository(tx), CaseModuleRepo: repo.NewCaseModuleRepository(tx),
			CaseRepo: repo.NewCaseRepository(tx), SpaceRepo: service.SpaceRepo,
			BusinessScopeRepo: service.BusinessScopeRepo, RoleAssignmentsModel: service.RoleAssignmentsModel,
			StorageClient: service.StorageClient,
		}
		if s.StorageObjectsModel != nil {
			sqlTx, ok := tx.Statement.ConnPool.(*sql.Tx)
			if !ok {
				return errors.New("transaction-bound storage model unavailable")
			}
			s.StorageObjectsModel = model.NewStorageObjectsModel(sqladapter.ModelConnFromTransaction(sqlTx))
		}
		row := repo.CaseMcpRequestRow{RequestID: cmd.RequestID, Caller: caller, Target: target, Status: "PENDING"}
		insert := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "request_id"}}, DoNothing: true}).Create(&row)
		if insert.Error != nil {
			return insert.Error
		}
		if insert.RowsAffected == 0 {
			var old repo.CaseMcpRequestRow
			if err := tx.Where("request_id = ?", cmd.RequestID).First(&old).Error; err != nil {
				return err
			}
			var owner, receipt map[string]string
			if json.Unmarshal(old.Caller, &owner) != nil || owner["user_id"] != uid {
				return caseNotFound()
			}
			if json.Unmarshal(old.Target, &receipt) != nil || receipt["fingerprint"] != fingerprint || old.Status != "DONE" {
				return caseStateInvalid("request_id 已用于其他操作或参数", "CONFLICT")
			}
			if cerr := caseReceiptAccessible(ctx, &s, tool, receipt["set_id"]); cerr != nil {
				return cerr
			}
			result = old.Result
			return nil
		}
		value, setID, cerr := executeCaseAgentCommand(ctx, &s, tool, id, userID, cmd.Fields)
		if cerr != nil {
			return cerr
		}
		encoded, err := json.Marshal(value)
		result = encoded
		if err != nil {
			return err
		}
		finalTarget, _ := json.Marshal(map[string]string{"tool": tool, "set_id": setID, "fingerprint": fingerprint})
		return tx.Model(&row).Updates(map[string]any{"status": "DONE", "target": string(finalTarget), "result": string(result)}).Error
	})
	if err != nil {
		var ce *CaseError
		if errors.As(err, &ce) {
			return nil, ce
		}
		return nil, caseSetErr(err)
	}
	return result, nil
}

func executeCaseAgentCommand(ctx context.Context, s *svc.ServiceContext, tool, id, userID string, fields json.RawMessage) (any, string, *CaseError) {
	parse := func(v any) *CaseError {
		if err := decodeAgentArguments(fields, v); err != nil {
			return caseInvalidParam("参数无效", err.Error())
		}
		return nil
	}
	switch tool {
	case "case_markdown.import":
		var req types.CaseMarkdownImportReq
		if cerr := parse(&req); cerr != nil {
			return nil, "", cerr
		}
		if strings.TrimSpace(req.MD) == "" || req.SourceRef != "" || req.Operator != "" {
			return nil, "", caseInvalidParam("请提供 Markdown 原文，操作人取当前身份", "")
		}
		if req.SpaceID == "" || req.BusinessID == "" {
			return nil, "", caseInvalidParam("需要指定导入的目标空间与业务线", "")
		}
		var bound int64
		if err := s.DefaultDB.WithContext(ctx).Table("space_business").Where("space_id = ? and business_id = ?", req.SpaceID, req.BusinessID).Count(&bound).Error; err != nil {
			return nil, "", caseSetErr(err)
		}
		if bound == 0 {
			return nil, "", caseInvalidParam("业务线未关联到指定空间", "")
		}
		// MCP 也认导入向导认得的格式（ai-test-kit 新版、Multica，2026-12-02 决议）：改建普通用例集，并在本次调用的事务里导完，
		// 不再悄悄存成 0 条用例的纯文档。要按纯文档保存时显式传 case_format=plain。
		req.StructuredFallback = true
		value, cerr := caseMarkdownImport(ctx, s, &req, true)
		if cerr != nil {
			return nil, "", cerr
		}
		set, cerr := CaseSetGet(ctx, s, value.ID)
		if cerr != nil {
			return nil, "", cerr
		}
		if set.SpaceID != req.SpaceID || set.BusinessID != req.BusinessID || req.RequirementID != "" && req.RequirementID != set.RequirementID {
			return nil, "", caseInvalidParam("doc_key 与目标空间、业务线或需求不一致", "")
		}
		return value, value.ID, nil
	case "case_review.create":
		var req types.CaseReviewCreateReq
		if cerr := parse(&req); cerr != nil {
			return nil, "", cerr
		}
		value, cerr := CaseReviewCreate(ctx, s, &req)
		return value, req.SetID, cerr
	case "case_set.delete":
		var req struct {
			BaseVersion int64 `json:"base_version"`
		}
		if cerr := parse(&req); cerr != nil {
			return nil, "", cerr
		}
		if req.BaseVersion < 1 {
			return nil, "", caseInvalidParam("需要当前集合版本", "")
		}
		if _, cerr := CaseSetGet(ctx, s, id); cerr != nil {
			return nil, "", cerr
		}
		var row repo.CaseSetRow
		if err := s.DefaultDB.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND deleted_at IS NULL", id).Take(&row).Error; err != nil {
			return nil, "", caseSetErr(err)
		}
		if row.Version != req.BaseVersion {
			return nil, "", caseSetErr(repo.ErrCaseSetVersionConflict)
		}
		if cerr := CaseSetDelete(ctx, s, id); cerr != nil {
			return nil, "", cerr
		}
		return map[string]any{"id": id, "deleted": true}, id, nil
	case "case_set.move":
		var req types.CaseSetMoveReq
		if cerr := parse(&req); cerr != nil {
			return nil, "", cerr
		}
		current, cerr := CaseSetGet(ctx, s, id)
		if cerr != nil {
			return nil, "", cerr
		}
		operator, cerr := caseOperator(ctx)
		if cerr != nil {
			return nil, "", cerr
		}
		if !caseObjectManageAllowed(ctx, s, &current.CreatedBy, current.SpaceID) && current.OwnerID != operator {
			return nil, "", casePermissionDenied("仅创建人、负责人或空间管理员可移动")
		}
		req.ID = id
		if cerr := CaseSetMove(ctx, s, &req); cerr != nil {
			return nil, "", cerr
		}
		value, cerr := CaseSetGet(ctx, s, id)
		return value, id, cerr
	case "case_set.publish":
		var req types.CasePublishReq
		if cerr := parse(&req); cerr != nil {
			return nil, "", cerr
		}
		req.ID = id
		value, cerr := CaseSetPublish(ctx, s, &req)
		return value, id, cerr
	case "case_set.archive", "case_set.unarchive":
		if cerr := parse(&struct{}{}); cerr != nil {
			return nil, "", cerr
		}
		if _, cerr := CaseSetGet(ctx, s, id); cerr != nil {
			return nil, "", cerr
		}
		if cerr := CaseSetArchive(ctx, s, id, tool == "case_set.archive"); cerr != nil {
			return nil, "", cerr
		}
		value, cerr := CaseSetGet(ctx, s, id)
		return value, id, cerr
	}
	review, _, cerr := caseReviewGetRow(ctx, s, id)
	if cerr != nil {
		return nil, "", cerr
	}
	switch tool {
	case "case_review.mark":
		var req types.CaseReviewMarkReq
		if cerr := parse(&req); cerr != nil {
			return nil, "", cerr
		}
		req.ID = id
		if cerr := CaseReviewMark(ctx, s, &req); cerr != nil {
			return nil, "", cerr
		}
		return map[string]string{"review_id": id, "case_id": req.CaseID, "mark": req.Mark}, review.SetID, nil
	case "case_review.comment":
		var req types.CaseReviewCommentReq
		if cerr := parse(&req); cerr != nil {
			return nil, "", cerr
		}
		req.ID = id
		value, cerr := CaseReviewComment(ctx, s, &req)
		return value, review.SetID, cerr
	case "case_review.done":
		if cerr := parse(&struct{}{}); cerr != nil {
			return nil, "", cerr
		}
		if cerr := CaseReviewParticipantDone(ctx, s, id, userID); cerr != nil {
			return nil, "", cerr
		}
		return map[string]string{"review_id": id, "user_id": userID, "progress": "DONE"}, review.SetID, nil
	case "case_review.close":
		var req types.CaseReviewCloseReq
		if cerr := parse(&req); cerr != nil {
			return nil, "", cerr
		}
		req.ID = id
		value, cerr := CaseReviewClose(ctx, s, &req)
		return value, review.SetID, cerr
	}
	return nil, "", caseInvalidParam("未知用例操作", tool)
}

// Deleted sets remain visible only through a caller-bound receipt and the current business scope.
func caseReceiptAccessible(ctx context.Context, s *svc.ServiceContext, operation, setID string) *CaseError {
	if operation == "case_set.delete" {
		row, err := s.CaseSetRepo.GetIncludingDeleted(ctx, setID)
		if err != nil {
			return caseSetErr(err)
		}
		if caseBusinessAccessible(ctx, s, row.BusinessID) != nil {
			return caseNotFound()
		}
		return nil
	}
	_, cerr := CaseSetGet(ctx, s, setID)
	return cerr
}
