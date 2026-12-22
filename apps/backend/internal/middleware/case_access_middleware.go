package middleware

import (
	"context"
	"net/http"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/lifecyclehttp"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

// NewCaseAccessMiddleware 用例域访问中间件（§4.0；灰度开关已下线，无放量门禁）：
//  1. 对象级 extractor：按路径对象单次点查（含软删行）解析 {setId, businessId, spaceId}，
//     未知对象 404；
//  2. 解析结果注入 ctx（ctxkey.CaseObjectRefKey），logic 层复用不再重复解析。
//
// 创建/列表类路由（无路径对象）直接放行：目标业务线校验在 logic 层
// （创建→CASE_BUSINESS_NOT_ENABLED；列表→ScopeAuthorizedBusiness 按授权业务线收敛）。
// 权限键校验不在本中间件：由权限链 APIPermissionValidator 的用例域映射承担。
func NewCaseAccessMiddleware(svcCtx *svc.ServiceContext) func(next http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			objType, objID, ok := caseObjectFromPath(r.URL.Path)
			if !ok {
				next(w, r)
				return
			}
			// case-sets / case-docs 的路径段既可 uuid 也可 doc_key（md 真源集合，§21），由解析按列分流；
			// 其余集合仍做 uuid 预校验。
			if objType != "case-sets" && objType != "case-docs" && uuid.Validate(objID) != nil {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusNotFound, "CASE_NOT_FOUND", "对象不存在")
				return
			}
			ref, found, err := resolveCaseObjectRef(svcCtx, r, objType, objID)
			if err != nil {
				lifecyclehttp.WriteErrorCause(w, r, http.StatusInternalServerError, err)
				return
			}
			if !found {
				lifecyclehttp.WriteErrorWithStringCode(w, r, http.StatusNotFound, "CASE_NOT_FOUND", "对象不存在")
				return
			}
			if objType == "case-sets" && objID != ref.SetID {
				// doc_key 路径段：把路径变量 id 改写成集合 uuid，下游 logic 一律按 uuid 取集合。
				vars := pathvar.Vars(r)
				if vars == nil {
					vars = map[string]string{}
				}
				vars["id"] = ref.SetID
				r = pathvar.WithVars(r, vars)
			}
			next(w, r.WithContext(context.WithValue(r.Context(), ctxkey.CaseObjectRefKey, ref)))
		}
	}
}

// caseObjectFromPath 识别路径对象：/api/<collection>/<id>[/...]；
// 非对象路由（集合级 GET/POST、case-recycle、case-sync、case-converts 等）返回 false。
func caseObjectFromPath(path string) (string, string, bool) {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) < 3 || parts[0] != "api" {
		return "", "", false
	}
	switch parts[1] {
	case "case-sets", "cases", "case-groups", "case-modules",
		"case-imports", "case-exports", "case-proposals", "case-reviews",
		"case-tags", "case-field-defs", "case-business-settings", "case-docs":
		return parts[1], parts[2], true
	default:
		return "", "", false
	}
}

// resolveCaseObjectRef 单次索引点查解析对象归属（含软删行，§4 软删解析口径：
// 恢复类路由也要先知道对象在哪条业务线）。从属对象经 set 推导。
func resolveCaseObjectRef(svcCtx *svc.ServiceContext, r *http.Request, objType, objID string) (ctxkey.CaseObjectRef, bool, error) {
	db := svcCtx.DefaultDB.WithContext(r.Context())
	var ref ctxkey.CaseObjectRef
	var query string
	args := []any{objID}
	switch objType {
	case "case-sets", "case-docs":
		// 路径段 uuid 按 id；否则按 doc_key（md 真源集合，§21）。两列各有索引，不做 id::text 比较。
		if uuid.Validate(objID) == nil {
			query = `select id as set_id, business_id, space_id from case_sets where id = ?`
		} else {
			query = `select id as set_id, business_id, space_id from case_sets where doc_key = ?`
		}
	case "cases":
		query = `select s.id as set_id, s.business_id, s.space_id from cases c join case_sets s on s.id = c.set_id where c.id = ?`
	case "case-groups":
		query = `select s.id as set_id, s.business_id, s.space_id from case_groups g join case_sets s on s.id = g.set_id where g.id = ?`
	case "case-modules":
		query = `select '' as set_id, business_id, space_id from case_modules where id = ?`
	case "case-imports":
		query = `select s.id as set_id, s.business_id, s.space_id from case_import_batches b join case_sets s on s.id = b.set_id where b.id = ?`
	case "case-exports":
		query = `select s.id as set_id, s.business_id, s.space_id from case_export_tasks t join case_sets s on s.id = t.set_id where t.id = ?`
	case "case-proposals":
		query = `select s.id as set_id, s.business_id, s.space_id from case_change_proposals p join case_sets s on s.id = p.set_id where p.id = ?`
	case "case-reviews":
		query = `select s.id as set_id, s.business_id, s.space_id from case_reviews v join case_sets s on s.id = v.set_id where v.id = ?`
	case "case-tags":
		query = `select '' as set_id, business_id, '' as space_id from case_tags where id = ?`
	case "case-field-defs":
		query = `select '' as set_id, business_id, '' as space_id from case_field_defs where id = ?`
	case "case-business-settings":
		// 路径参数即业务线 id；对象行可能尚未创建（首次 PUT），按业务线存在性判定。
		query = `select '' as set_id, id as business_id, '' as space_id from business where id = ?`
	default:
		return ref, false, nil
	}
	type row struct {
		SetID      string `gorm:"column:set_id"`
		BusinessID string `gorm:"column:business_id"`
		SpaceID    string `gorm:"column:space_id"`
	}
	var out row
	res := db.Raw(query, args...).Scan(&out)
	if res.Error != nil {
		return ref, false, res.Error
	}
	if out.BusinessID == "" {
		return ref, false, nil
	}
	ref = ctxkey.CaseObjectRef{SetID: out.SetID, BusinessID: out.BusinessID, SpaceID: out.SpaceID}
	return ref, true, nil
}
