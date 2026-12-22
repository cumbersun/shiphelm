package larkabee

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// ISH 的 error 事件除失败码外还带脱敏后的异常摘要（detail）。这里只保留能被白名单
// 正则校验的类型、错误码与 HTTP 状态，上游报错原文一律不进后端日志；原文在 ISH
// worker-run-failed 日志里，按 trace_id / run_id 对得上。
var upstreamTokenPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.:-]{0,63}$`)

const maxUpstreamCauseDepth = 3

type upstreamCause struct {
	name, code string
	status     int
}

// abeeStreamUpstreamError 是带已校验诊断字段的上游错误，errors.Is 仍判定为 errAbeeStreamUpstream。
type abeeStreamUpstreamError struct {
	code      string
	causes    []upstreamCause
	elapsedMs int64
	guidance  upstreamGuidance
}

func (e *abeeStreamUpstreamError) Error() string {
	if summary := e.summary(); summary != "" {
		return errAbeeStreamUpstream.Error() + ": " + summary
	}
	return errAbeeStreamUpstream.Error()
}

func (e *abeeStreamUpstreamError) Unwrap() error { return errAbeeStreamUpstream }

func (e *abeeStreamUpstreamError) summary() string {
	var parts []string
	if e.code != "" {
		parts = append(parts, "code="+e.code)
	}
	if len(e.causes) > 0 {
		chain := make([]string, 0, len(e.causes))
		for _, cause := range e.causes {
			item := cause.name
			if cause.code != "" {
				item += "/" + cause.code
			}
			if cause.status > 0 {
				item += "/" + strconv.Itoa(cause.status)
			}
			chain = append(chain, item)
		}
		parts = append(parts, "cause="+strings.Join(chain, ">"))
	}
	if e.elapsedMs > 0 {
		parts = append(parts, "elapsed_ms="+strconv.FormatInt(e.elapsedMs, 10))
	}
	return strings.Join(parts, " ")
}

type upstreamErrorEvent struct {
	Error  string `json:"error"`
	Reason string `json:"reason"`
	Action string `json:"action"`
	Detail *struct {
		ElapsedMs int64               `json:"elapsedMs"`
		Error     *upstreamErrorChain `json:"error"`
	} `json:"detail"`
}

type upstreamErrorChain struct {
	Name   string              `json:"name"`
	Code   any                 `json:"code"`
	Status int                 `json:"status"`
	Cause  *upstreamErrorChain `json:"cause"`
}

// newAbeeStreamUpstreamError 解析 error 事件的 data；解析失败或字段不合法时只丢弃该字段，错误本身照常返回。
func newAbeeStreamUpstreamError(data string) error {
	var event upstreamErrorEvent
	if json.Unmarshal([]byte(data), &event) != nil {
		return errAbeeStreamUpstream
	}
	out := &abeeStreamUpstreamError{}
	if limenErrorCodePattern.MatchString(event.Error) {
		out.code = event.Error
		out.guidance = checkedGuidance(event.Reason, event.Action)
	}
	if event.Detail != nil {
		if event.Detail.ElapsedMs > 0 {
			out.elapsedMs = event.Detail.ElapsedMs
		}
		for chain, depth := event.Detail.Error, 0; chain != nil && depth < maxUpstreamCauseDepth; chain, depth = chain.Cause, depth+1 {
			if !upstreamTokenPattern.MatchString(chain.Name) {
				break
			}
			cause := upstreamCause{name: chain.Name}
			if code, ok := chain.Code.(string); ok && upstreamTokenPattern.MatchString(code) {
				cause.code = code
			}
			if chain.Status >= 100 && chain.Status <= 599 {
				cause.status = chain.Status
			}
			out.causes = append(out.causes, cause)
		}
	}
	return out
}

// FailureSummary 返回可直接写日志的失败摘要：错误分类，加上 ISH error 事件里经校验的
// 失败码、异常链与耗时。不包含任何上游原文、URL 或凭据。
func FailureSummary(err error) string {
	if err == nil {
		return ""
	}
	summary := "class=" + dependencyErrorClass(err)
	var upstream *abeeStreamUpstreamError
	if errors.As(err, &upstream) {
		if detail := upstream.summary(); detail != "" {
			summary += " " + detail
		}
	}
	return summary
}
