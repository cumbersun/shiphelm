package logic

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
)

// 线上问题复盘（REQ-4550）。
//
// bugs.retrospective 是可空 JSONB：老数据没有这一列的值、脏数据也可能混进来，
// 读路径一律"解析失败当没有"，绝不让详情接口因此报错；写路径逐字段校验类型与枚举，
// 拒绝未知键，避免 JSONB 变成随便塞的口袋。

var bugRetrospectiveHTMLTag = regexp.MustCompile(`<[^>]*>`)

// parseBugRetrospective 把 JSONB 列解析成结构体；NULL / 空 / 非法 / 类型不符 / 全空都返回 nil。
func parseBugRetrospective(raw sql.NullString) *types.BugRetrospective {
	if !raw.Valid {
		return nil
	}
	text := strings.TrimSpace(raw.String)
	if text == "" || text == "{}" {
		return nil
	}
	var retro types.BugRetrospective
	if err := json.Unmarshal([]byte(text), &retro); err != nil {
		return nil
	}
	if isBugRetrospectiveEmpty(&retro) {
		return nil
	}
	return &retro
}

// serializeBugRetrospective 写回 JSONB；空结构体存 NULL 而不是 "{}"。
func serializeBugRetrospective(retro *types.BugRetrospective) sql.NullString {
	if retro == nil || isBugRetrospectiveEmpty(retro) {
		return sql.NullString{}
	}
	// 复盘正文是富文本 HTML，关闭 HTML 转义，落库保持 <p> 原样可读
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(retro); err != nil {
		return sql.NullString{}
	}
	return sql.NullString{String: strings.TrimSpace(buf.String()), Valid: true}
}

func isBugRetrospectiveEmpty(r *types.BugRetrospective) bool {
	return r.MissedReport == nil && r.MissedTest == nil &&
		r.NotMissedTestReason == "" && r.ImpactScope == "" && r.CodeImages == "" &&
		len(r.CodeReviewerIds) == 0 && r.Occurrence == "" && r.Solution == "" && r.Improvement == ""
}

func isValidBugNotMissedTestReason(key string) bool {
	for _, option := range types.BugNotMissedTestReasonOptions {
		if option.Key == key {
			return true
		}
	}
	return false
}

// mergeBugRetrospective 把逐字段 patch 合并到现有复盘上：缺省不动、null 清空、其余校验后覆盖。
// 漏测为「是」时「不属于漏测的原因」无意义，服务端强制清空，不依赖前端。
func mergeBugRetrospective(current *types.BugRetrospective, patch map[string]json.RawMessage) (*types.BugRetrospective, error) {
	next := types.BugRetrospective{}
	if current != nil {
		next = *current
		next.CodeReviewerIds = append([]string(nil), current.CodeReviewerIds...)
	}

	isNull := func(raw json.RawMessage) bool {
		return len(raw) == 0 || strings.TrimSpace(string(raw)) == "null"
	}
	setBool := func(key string, raw json.RawMessage, dst **bool) error {
		if isNull(raw) {
			*dst = nil
			return nil
		}
		var v bool
		if err := json.Unmarshal(raw, &v); err != nil {
			return fmt.Errorf("复盘字段 %s 必须是布尔值", key)
		}
		*dst = &v
		return nil
	}
	setString := func(key string, raw json.RawMessage, dst *string) error {
		if isNull(raw) {
			*dst = ""
			return nil
		}
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			return fmt.Errorf("复盘字段 %s 必须是字符串", key)
		}
		*dst = strings.TrimSpace(v)
		return nil
	}

	for key, raw := range patch {
		var err error
		switch key {
		case "missedReport":
			err = setBool(key, raw, &next.MissedReport)
		case "missedTest":
			err = setBool(key, raw, &next.MissedTest)
		case "notMissedTestReason":
			err = setString(key, raw, &next.NotMissedTestReason)
			if err == nil && next.NotMissedTestReason != "" && !isValidBugNotMissedTestReason(next.NotMissedTestReason) {
				err = fmt.Errorf("不属于漏测的原因 %q 不在可选项内", next.NotMissedTestReason)
			}
		case "impactScope":
			err = setString(key, raw, &next.ImpactScope)
		case "codeImages":
			err = setString(key, raw, &next.CodeImages)
		case "occurrence":
			err = setString(key, raw, &next.Occurrence)
		case "solution":
			err = setString(key, raw, &next.Solution)
		case "improvement":
			err = setString(key, raw, &next.Improvement)
		case "codeReviewerIds":
			if isNull(raw) {
				next.CodeReviewerIds = nil
				break
			}
			var ids []string
			if e := json.Unmarshal(raw, &ids); e != nil {
				err = fmt.Errorf("复盘字段 codeReviewerIds 必须是字符串数组")
				break
			}
			next.CodeReviewerIds = normalizeActivityUserIDList(ids)
		default:
			err = fmt.Errorf("未知的复盘字段 %s", key)
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %s", ErrAgentBusinessRule, err.Error())
		}
	}

	if next.MissedTest != nil && *next.MissedTest {
		next.NotMissedTestReason = ""
	}
	return &next, nil
}

func bugRetrospectivePlainText(html string) string {
	text := bugRetrospectiveHTMLTag.ReplaceAllString(html, " ")
	text = strings.ReplaceAll(text, "&nbsp;", " ")
	return strings.TrimSpace(text)
}

// ensureRetrospectiveBeforeClose 生产阶段的 Bug 从「已解决」关闭前，缺陷根因与影响范围必须已填。
// 其他阶段、其他流转不受限制（PRD：阶段 ≠ 生产 不展示、不校验）。
func (l *BugLogic) ensureRetrospectiveBeforeClose(bug *model.Bugs, target string) error {
	if bug == nil || bug.DiscoveryPhase != "prod" {
		return nil
	}
	if bug.Status != types.BugStatusResolved || target != types.BugStatusClosed {
		return nil
	}
	missing := make([]string, 0, 2)
	if !bug.Note.Valid || strings.TrimSpace(bug.Note.String) == "" {
		missing = append(missing, "缺陷根因")
	}
	retro := parseBugRetrospective(bug.Retrospective)
	if retro == nil || bugRetrospectivePlainText(retro.ImpactScope) == "" {
		missing = append(missing, "影响范围")
	}
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf(
		"%w: 线上问题关闭前需要先完成复盘，请在 Bug 详情「复盘」区填写：%s",
		ErrAgentBusinessRule, strings.Join(missing, "、"))
}
