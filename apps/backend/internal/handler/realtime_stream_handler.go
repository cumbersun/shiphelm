package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/pkg/realtimehub"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

// 浏览器能订阅的对象类型。刻意用白名单而不是"什么都能订"：
// 订阅面 = 可见性校验面，多一种类型就要多一份校验，不能靠"反正只推信号"糊过去。
var realtimeSubscribableTypes = map[string]struct{}{
	"requirement": {},
	"work_item":   {},
	"bug":         {},
}

// RealtimeStreamHandler GET /api/realtime/stream?objects=requirement:<id>,work_item:<id>
//
// 页面停着不动时，外部写入（另一个人、或 Agent 经 MCP）改了同一个对象，
// 这条通道负责告诉浏览器"去重新拉一次"（REQ-3774 子需求 C-3）。
//
// 只推信号不推数据：帧里只有"什么对象变了"。推数据要在这条链路上再实现一遍
// 权限投影，等于把授权面复制一份——而这条链路上任何一次投影写错，
// 都是把别人的内容推给了不该看的人。
//
// 本路由必须注册在「无 timeout、无 audit body 缓冲」的路由组里，否则长连会被掐断。
func RealtimeStreamHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !svcCtx.ConfPtr().RealtimeSSEEnabled() {
			// 显式关掉时给 503，前端据此退回 30 秒探针模式——
			// 不是静默返回空流，那样前端会以为自己连上了。
			http.Error(w, "realtime stream disabled", http.StatusServiceUnavailable)
			return
		}
		userID, _ := r.Context().Value(ctxkey.UserIDKey).(string)
		userID = strings.TrimSpace(userID)
		// 入口时间：和 opened 里的 setup= 一起，把"首帧之前的耗时"拆成
		// backend 内部（auth/perm 之后到首帧）与 backend 之外（请求到达之前）。
		// 2026-09-10 test 实测浏览器发起到 opened 相差 7.5s，光看 opened 分不清花在哪。
		acceptedAt := time.Now()
		logx.WithContext(r.Context()).Infof("[realtime] stream accepted user=%s objects=%q", userID, r.URL.Query().Get("objects"))

		requested, invalid := parseRealtimeObjects(r.URL.Query().Get("objects"))
		if len(requested) == 0 {
			http.Error(w, "objects is required", http.StatusBadRequest)
			return
		}
		if max := svcCtx.ConfPtr().RealtimeMaxObjectsPerConnection(); len(requested) > max {
			http.Error(w, fmt.Sprintf("at most %d objects per connection", max), http.StatusBadRequest)
			return
		}
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}

		// 逐个对象做可见性校验。看不见的不订阅，并在首帧里如实说明——
		// 静默丢掉会让前端一直等一个永远不来的信号。
		allowed, denied := filterVisibleRealtimeObjects(r, svcCtx, requested)
		denied = append(denied, invalid...)

		// 名额在所有可能提前返回的检查之后再占：占了又没走到长连，
		// 归还全靠 defer，中间任何一条 return 都是一次泄漏机会。
		if !svcCtx.RealtimeHub.AcquireUserSlot(userID, svcCtx.ConfPtr().RealtimeMaxConnectionsPerUser()) {
			http.Error(w, "too many realtime connections", http.StatusTooManyRequests)
			return
		}
		defer svcCtx.RealtimeHub.ReleaseUserSlot(userID)

		h := w.Header()
		h.Set("Content-Type", "text/event-stream")
		h.Set("Cache-Control", "no-cache")
		h.Set("Connection", "keep-alive")
		h.Set("X-Accel-Buffering", "no") // 关闭 nginx 缓冲
		w.WriteHeader(http.StatusOK)

		sub := svcCtx.RealtimeHub.Subscribe(allowed)
		defer svcCtx.RealtimeHub.Unsubscribe(sub)

		// 首帧前先把中间层的"块"撑满。2026-09-10 test 实测：外层网关攒满一块才往下放，
		// Abee 的高吞吐流被放成"一次多个字"还能用，实时信号流一帧才 ~100 字节、之后沉默，
		// 连首帧都攒不出来——浏览器永远拿不到响应头。注释行（冒号开头）浏览器一律忽略。
		padding := svcCtx.ConfPtr().RealtimePaddingBytes()
		if err := writeSSEPadding(w, padding); err != nil {
			return
		}
		if err := writeSSEFrame(w, flusher, realtimeConnectedFrame(allowed, denied)); err != nil {
			logx.WithContext(r.Context()).Errorf("[realtime] stream first-frame write failed user=%s err=%v", userID, err)
			return
		}
		// 一手证据线：走到这里说明响应头与首帧已经交给了网络层。
		// 排查"浏览器拿不到首帧"时，有 opened 没 closed = backend 已写出、在等，问题在进程之外；
		// 没有 opened = 卡在上面某一步。没有这两行，只能靠读代码推断，2026-09-10 就吃了这个亏。
		openedAt := time.Now()
		logx.WithContext(r.Context()).Infof("[realtime] stream opened user=%s objects=%s denied=%s padding=%d setup=%s",
			userID, strings.Join(allowed, ","), strings.Join(denied, ","), padding,
			time.Since(acceptedAt).Round(time.Millisecond))
		closeReason := "unknown"
		defer func() {
			logx.WithContext(r.Context()).Infof("[realtime] stream closed user=%s reason=%s lived=%s",
				userID, closeReason, time.Since(openedAt).Round(time.Millisecond))
		}()

		ping := time.NewTicker(25 * time.Second)
		defer ping.Stop()

		// 连接有寿命上限，到点主动断开、让浏览器重连。这是名额泄漏的兜底：
		// 网关攥着上游连接不放、或客户端断了而服务端没感知时，ctx.Done 永远不来，
		// handler 永不返回，defer 里的归还永远执行不到——2026-09-10 test 实测
		// 5 次之后该用户永久 429，直到 pod 重启。有了上限，最坏也只占这么久。
		// 断开前发一帧 reconnect 让前端知道这是计划内的，不是故障。
		lifetime := newRealtimeLifetimeTimer(svcCtx.ConfPtr().RealtimeMaxConnectionLifetime())
		defer lifetime.Stop()

		ctx := r.Context()
		for {
			select {
			case <-ctx.Done():
				closeReason = "ctx_done"
				return
			case <-lifetime.C:
				closeReason = "max_lifetime"
				_ = writeSSEFrame(w, flusher, []byte(`{"type":"reconnect","reason":"max_lifetime"}`))
				return
			case frame, ok := <-sub.C():
				if !ok {
					closeReason = "hub_closed"
					return
				}
				// 写失败就是对端已经不在了，立刻归还名额；不能等下一次 ping 再发现。
				// 信号帧后面同样跟填充：信号稀疏，不填就会卡在半块里等下一次心跳。
				if err := writeSSEFrame(w, flusher, frame); err != nil {
					closeReason = "write_error:frame"
					return
				}
				if err := writeSSEPadding(w, padding); err != nil {
					closeReason = "write_error:padding"
					return
				}
				flusher.Flush()
			case <-ping.C:
				if err := writeSSEFrame(w, flusher, []byte(fmt.Sprintf(`{"type":"ping","at":%d}`, time.Now().UnixMilli()))); err != nil {
					closeReason = "write_error:ping"
					return
				}
			}
		}
	}
}

// writeSSEFrame 写一帧并立刻刷出去；任一步失败都返回错误，调用方据此结束连接。
// 与 topic_stream_handler 的 writeFrame 不同：那边刻意忽略写错误（关键帧靠别的机制必达），
// 这里写失败本身就是"对端不在了"的唯一信号，必须当回事。
func writeSSEFrame(w http.ResponseWriter, flusher http.Flusher, frame []byte) error {
	if _, err := w.Write([]byte("data: ")); err != nil {
		return err
	}
	if _, err := w.Write(frame); err != nil {
		return err
	}
	if _, err := w.Write([]byte("\n\n")); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}

// writeSSEPadding 写 n 字节的 SSE 注释填充（冒号开头的行，浏览器忽略）。n<=0 不写。
// 不在这里 Flush：调用方决定和哪一帧一起刷出去，避免多一次半空的 flush。
func writeSSEPadding(w http.ResponseWriter, n int) error {
	if n <= 0 {
		return nil
	}
	// 一行注释就够：": " + 填充 + "\n"。不用空行结尾——空行会派发一个空事件，虽无害但多余。
	line := make([]byte, 0, n+3)
	line = append(line, ':', ' ')
	line = append(line, strings.Repeat("p", n)...)
	line = append(line, '\n')
	_, err := w.Write(line)
	return err
}

// newRealtimeLifetimeTimer 按配置起寿命计时；0 表示不限，给一个永远不响的计时器，
// 让 select 分支不必特判。
func newRealtimeLifetimeTimer(lifetime time.Duration) *time.Timer {
	if lifetime <= 0 {
		timer := time.NewTimer(time.Hour)
		timer.Stop()
		return timer
	}
	return time.NewTimer(lifetime)
}

// parseRealtimeObjects 解析 objects 参数，返回合法项与不合法项。
// 不合法的不静默丢：它们会出现在首帧的 denied 里，前端能看见自己传错了什么。
func parseRealtimeObjects(raw string) (valid, invalid []string) {
	seen := make(map[string]struct{})
	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		objectType, objectID, found := strings.Cut(item, ":")
		objectType, objectID = strings.TrimSpace(objectType), strings.TrimSpace(objectID)
		if !found || objectType == "" || objectID == "" {
			invalid = append(invalid, item)
			continue
		}
		if _, ok := realtimeSubscribableTypes[objectType]; !ok {
			invalid = append(invalid, item)
			continue
		}
		key := realtimehub.ObjectKey(objectType, objectID)
		if _, duplicated := seen[key]; duplicated {
			continue
		}
		seen[key] = struct{}{}
		valid = append(valid, key)
	}
	return valid, invalid
}

// filterVisibleRealtimeObjects 复用人工路径那份可见性校验，一个对象都不另写一套。
func filterVisibleRealtimeObjects(r *http.Request, svcCtx *svc.ServiceContext, objects []string) (allowed, denied []string) {
	lifecycle := logic.NewLifecycleAPILogic(r.Context(), svcCtx)
	for _, key := range objects {
		objectType, objectID, _ := strings.Cut(key, ":")
		var err error
		switch objectType {
		case "requirement":
			err = lifecycle.EnsureRequirementReadable(objectID)
		case "bug":
			err = lifecycle.EnsureBugReadable(objectID)
		case "work_item":
			err = ensureRealtimeWorkItemReadable(r, svcCtx, lifecycle, objectID)
		default:
			err = fmt.Errorf("unsupported object type")
		}
		if err != nil {
			denied = append(denied, key)
			continue
		}
		allowed = append(allowed, key)
	}
	return allowed, denied
}

// ensureRealtimeWorkItemReadable 把工作项的可见性判据落回它归属的对象上：
// 普通工作项归需求，Bug 工作项归 Bug——与 codrive.work_item.get 同一口径。
func ensureRealtimeWorkItemReadable(r *http.Request, svcCtx *svc.ServiceContext, lifecycle *logic.LifecycleAPILogic, workItemID string) error {
	if svcCtx == nil || svcCtx.WorkItemsModel == nil {
		return fmt.Errorf("work item store is not configured")
	}
	row, err := svcCtx.WorkItemsModel.FindOne(r.Context(), workItemID)
	if err != nil || row == nil {
		return fmt.Errorf("work item not found")
	}
	if requirementID := strings.TrimSpace(row.RequirementId); requirementID != "" {
		return lifecycle.EnsureRequirementReadable(requirementID)
	}
	var bugID string
	if err := svcCtx.DefaultDB.WithContext(r.Context()).Table("bug_work_items").
		Select("bug_id").Where("work_item_id = ?", workItemID).Limit(1).Scan(&bugID).Error; err != nil {
		return err
	}
	if strings.TrimSpace(bugID) == "" {
		return fmt.Errorf("work item has no readable owner")
	}
	return lifecycle.EnsureBugReadable(strings.TrimSpace(bugID))
}

func realtimeConnectedFrame(allowed, denied []string) []byte {
	if allowed == nil {
		allowed = []string{}
	}
	if denied == nil {
		denied = []string{}
	}
	frame, err := json.Marshal(map[string]any{
		"type":    "connected",
		"objects": allowed,
		"denied":  denied,
		"at":      time.Now().UnixMilli(),
	})
	if err != nil {
		return []byte(`{"type":"connected"}`)
	}
	return frame
}
