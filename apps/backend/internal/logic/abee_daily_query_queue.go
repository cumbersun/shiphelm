package logic

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

type dailyDirectoryRequest struct {
	MessageID, ChatID, Actor, Question string
	Response, Claim                    string
	Outcome, ReplyMessageID            string
	AcceptedBy, ProcessedBy            string
	AcceptedAt, ExpiresAt, SendingAt   time.Time
}

type dailyDirectorySpec struct {
	Limit      int
	Processing bool
}

// Whole-question matching deliberately leaves full-text replay, time selectors,
// mixed writes and ambiguous requests on the existing assistant path.
var dailyDirectoryPattern = regexp.MustCompile(`^最近([1-9]|1[0-9]|20|几)(条|张)(群内|本群|群)?(总结|群总结|日报|讨论总结)(记录)?(列出来给我|列出来|列出|列表|目录|呢)?(发了还是没发(啥原因没有|原因是什么|为什么没发)?)?$`)
var dailyDirectoryMention = regexp.MustCompile(`^(@_user_[0-9]+\s*)+`)

func parseDailyDirectoryQuestion(text string) (dailyDirectorySpec, bool) {
	text = dailyDirectoryMention.ReplaceAllString(strings.TrimSpace(text), "")
	text = strings.Map(func(r rune) rune {
		if strings.ContainsRune(" \t\r\n，。！？?,!", r) {
			return -1
		}
		return r
	}, text)
	m := dailyDirectoryPattern.FindStringSubmatch(text)
	if m == nil {
		return dailyDirectorySpec{}, false
	}
	processing := strings.Contains(text, "发了还是没发")
	if !processing && (m[6] == "" || m[6] == "呢") {
		return dailyDirectorySpec{}, false
	}
	n := 5
	if m[1] != "几" {
		n, _ = strconv.Atoi(m[1])
	}
	return dailyDirectorySpec{Limit: n, Processing: processing}, true
}

type dailyDirectoryStore interface {
	Accept(context.Context, dailyDirectoryRequest) (bool, error)
	Claim(context.Context, time.Time) ([]dailyDirectoryRequest, error)
	Save(context.Context, dailyDirectoryRequest, time.Time, bool) error
}
type dailyDirectoryAPI interface {
	dailyObjectSources
	ListChatMessages(context.Context, string, time.Time, time.Time) ([]larkopenapi.ChatMessage, error)
	ListThreadMessages(context.Context, string) ([]larkopenapi.ChatMessage, error)
	ReplyMessageWithUUID(context.Context, string, string, string, string) (string, error)
}
type dailyDirectoryCards interface {
	RecentPublishedCards(context.Context, string, string, string, int) ([]repo.AbeeDailyPublishedCard, error)
	ProcessingOutcomes(context.Context, string, string, string, string, string, time.Time, *repo.AbeeDailyTimeRange) ([]repo.AbeeDailyProcessingOutcome, error)
}
type dailyDirectoryQueue struct {
	store    dailyDirectoryStore
	api      dailyDirectoryAPI
	resolver larkabee.UserIdentityResolver
	cards    dailyDirectoryCards
	env, app string
	instance string
	now      func() time.Time
}

func (q *dailyDirectoryQueue) Accept(ctx context.Context, message, chat, actor, text string) (bool, error) {
	if _, ok := parseDailyDirectoryQuestion(text); !ok {
		return false, nil
	}
	if message == "" || chat == "" || actor == "" {
		return true, fmt.Errorf("daily query identity missing")
	}
	at := q.now()
	_, err := q.store.Accept(ctx, dailyDirectoryRequest{MessageID: message, ChatID: chat, Actor: actor, Question: text, AcceptedAt: at, ExpiresAt: at.Add(20 * time.Minute), AcceptedBy: q.instance})
	return true, err
}

func (q *dailyDirectoryQueue) Run(ctx context.Context) {
	for ctx.Err() == nil {
		rows, err := q.store.Claim(ctx, q.now())
		if err == nil {
			var jobs sync.WaitGroup
			for _, row := range rows {
				jobs.Add(1)
				go func(r dailyDirectoryRequest) { defer jobs.Done(); q.process(ctx, r) }(row)
			}
			jobs.Wait()
		} else if ctx.Err() == nil {
			logx.Error("[abee-daily-query] durable claim unavailable")
		}
		t := time.NewTimer(2 * time.Second)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

var errDailyDirectoryRevoked = errors.New("daily directory request no longer authorized")
var errDailyDirectoryUnmapped = errors.New("daily directory actor is not mapped")

const dailyDirectoryUnmappedReply = "未找到与你的 Lark 身份对应的 Codrive 用户，本次未读取总结。请确认账号绑定后重新查询。"

func (q *dailyDirectoryQueue) authorize(ctx context.Context, r dailyDirectoryRequest) (larkopenapi.ChatMessage, error) {
	rows, err := q.api.GetMessageContents(ctx, r.MessageID)
	if err != nil {
		return larkopenapi.ChatMessage{}, err
	}
	if len(rows) != 1 {
		return larkopenapi.ChatMessage{}, errDailyDirectoryRevoked
	}
	m := rows[0]
	at, e := strconv.ParseInt(m.CreateTime, 10, 64)
	if e != nil || m.MessageID != r.MessageID || m.ChatID != r.ChatID || m.Deleted || m.Sender.SenderType != "user" || m.Sender.ID != r.Actor || q.now().Sub(time.UnixMilli(at)) > 30*time.Minute || time.UnixMilli(at).After(q.now().Add(2*time.Minute)) {
		return m, errDailyDirectoryRevoked
	}
	a, ok := parseDailyDirectoryQuestion(r.Question)
	b, valid := parseDailyDirectoryQuestion(dailyDirectorySourceText(m))
	if !ok || !valid || a != b {
		return m, errDailyDirectoryRevoked
	}
	members, err := q.api.ListChatMemberOpenIDs(ctx, r.ChatID)
	if err != nil {
		return m, err
	}
	for _, id := range members {
		if id == r.Actor {
			identity, err := q.resolver.Resolve(ctx, r.Actor)
			if errors.Is(err, larkabee.ErrLarkUserNotMapped) || (err == nil && identity.UserID == "") {
				return m, errDailyDirectoryUnmapped
			}
			if err != nil {
				return m, err
			}
			return m, nil
		}
	}
	return m, errDailyDirectoryRevoked
}

func (q *dailyDirectoryQueue) process(parent context.Context, r dailyDirectoryRequest) {
	r.ProcessedBy = q.instance
	defer func() {
		if recover() != nil {
			logx.Error("[abee-daily-query] one request panicked; durable retry retained")
		}
	}()
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	finish := false
	defer func() {
		// Persist the retry even after transport cancellation; the next lease can
		// resume, while claim CAS prevents an old process overwriting its successor.
		saveCtx, stop := context.WithTimeout(context.Background(), 2*time.Second)
		defer stop()
		if err := q.store.Save(saveCtx, r, q.now().Add(5*time.Second), finish); err != nil {
			logx.Error("[abee-daily-query] durable receipt update unavailable")
		}
	}()
	if !q.now().Before(r.ExpiresAt) {
		r.Outcome = "EXPIRED_UNCONFIRMED"
		finish = true
		return
	}
	source, err := q.authorize(ctx, r)
	if errors.Is(err, errDailyDirectoryUnmapped) {
		if r.Response != "" && r.Response != dailyDirectoryUnmappedReply {
			r.Outcome = "SCOPE_REVOKED"
			finish = true
			return
		}
		r.Response = dailyDirectoryUnmappedReply
	} else if err != nil {
		if errors.Is(err, errDailyDirectoryRevoked) {
			r.Outcome = "SCOPE_REVOKED"
			finish = true
		}
		return
	}
	if r.Response == "" {
		spec, _ := parseDailyDirectoryQuestion(r.Question)
		cards, err := q.cards.RecentPublishedCards(ctx, q.env, q.app, r.ChatID, spec.Limit)
		if err != nil {
			return
		}
		var outcomes []repo.AbeeDailyProcessingOutcome
		if spec.Processing {
			day := q.now().In(abeeDailyZone).Format(time.DateOnly)
			outcomes, err = q.cards.ProcessingOutcomes(ctx, q.env, q.app, r.ChatID, day, day, q.now(), nil)
			if err != nil {
				return
			}
		}
		r.Response = renderDailyDirectory(cards, outcomes, q.now(), spec)
	}
	if !r.SendingAt.IsZero() {
		// A prior response might have been accepted remotely. First obtain a
		// complete same-group/thread receipt; never turn a failed history read
		// into permission to resend.
		found, err := q.findReceipt(ctx, r, source)
		if err != nil {
			return
		}
		if found {
			r.Outcome = "RECONCILED"
			finish = true
			return
		}
	}
	if r.SendingAt.IsZero() {
		r.SendingAt = q.now()
	}
	if err = q.store.Save(ctx, r, q.now().Add(30*time.Second), false); err != nil {
		return
	}
	if ctx.Err() != nil {
		return
	}
	body, _ := json.Marshal(map[string]string{"text": r.Response + "\n<at user_id=\"" + r.Actor + "\"></at>"})
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(q.env+"\x00"+q.app+"\x00"+r.MessageID)))[:48]
	// The body and UUID are frozen before the first call. A reconciled retry
	// remains inside the API's one-hour UUID horizon (ticket lifetime 20 min).
	id, err := q.api.ReplyMessageWithUUID(ctx, r.MessageID, "text", string(body), key)
	if err == nil && id != "" {
		r.Outcome = "REPLIED"
		r.ReplyMessageID = id
		finish = true
	}
}

// Directory acceptance is text-only. Strip structural mentions, but reject
// links, media, unknown elements and rich titles instead of guessing intent.
func dailyDirectorySourceText(m larkopenapi.ChatMessage) string {
	if m.MsgType == "text" {
		var b struct {
			Text string `json:"text"`
		}
		if json.Unmarshal([]byte(m.Body.Content), &b) == nil {
			return b.Text
		}
		return ""
	}
	if m.MsgType != "post" {
		return ""
	}
	var root map[string]json.RawMessage
	if json.Unmarshal([]byte(m.Body.Content), &root) != nil {
		return ""
	}
	if v, ok := root["zh_cn"]; ok {
		if json.Unmarshal(v, &root) != nil {
			return ""
		}
	}
	var title string
	_ = json.Unmarshal(root["title"], &title)
	if strings.TrimSpace(title) != "" {
		return ""
	}
	var lines [][]map[string]json.RawMessage
	if json.Unmarshal(root["content"], &lines) != nil {
		return ""
	}
	var b strings.Builder
	for _, line := range lines {
		for _, node := range line {
			var tag, text string
			_ = json.Unmarshal(node["tag"], &tag)
			_ = json.Unmarshal(node["text"], &text)
			switch tag {
			case "text":
				b.WriteString(text)
			case "at":
				continue
			default:
				return ""
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func (q *dailyDirectoryQueue) findReceipt(ctx context.Context, r dailyDirectoryRequest, source larkopenapi.ChatMessage) (bool, error) {
	var rows []larkopenapi.ChatMessage
	var err error
	if source.ThreadID != "" {
		rows, err = q.api.ListThreadMessages(ctx, source.ThreadID)
	} else {
		rows, err = q.api.ListChatMessages(ctx, r.ChatID, r.SendingAt.Add(-time.Minute), q.now().Add(time.Second))
	}
	if err != nil {
		return false, err
	}
	expected := r.Response + "\n<at user_id=\"" + r.Actor + "\"></at>"
	count := 0
	seen := map[string]bool{}
	for _, m := range rows {
		if m.MessageID == "" || m.ChatID != r.ChatID || m.ParentID != r.MessageID || m.Sender.SenderType != "app" || m.Sender.ID != q.app || m.MsgType != "text" {
			continue
		}
		stamp, e := strconv.ParseInt(m.CreateTime, 10, 64)
		if e != nil || time.UnixMilli(stamp).Before(r.SendingAt.Truncate(time.Millisecond)) || time.UnixMilli(stamp).After(q.now().Add(2*time.Minute)) {
			continue
		}
		if m.Deleted {
			return false, fmt.Errorf("changed daily query receipt")
		}
		var b struct {
			Text string `json:"text"`
		}
		if json.Unmarshal([]byte(m.Body.Content), &b) != nil {
			return false, fmt.Errorf("unreadable daily query receipt")
		}
		mentions := map[string]string{}
		for _, raw := range m.Mentions {
			var mention abeeDailyHistoryMention
			if json.Unmarshal(raw, &mention) != nil || mention.Key == "" || mention.ID != r.Actor || mentions[mention.Key] != "" {
				return false, fmt.Errorf("daily query mention identity unavailable")
			}
			mentions[mention.Key] = mention.ID
		}
		for key, id := range mentions {
			b.Text = strings.ReplaceAll(b.Text, key, "<at user_id=\""+id+"\"></at>")
		}
		// Real Lark text replies can carry updated=true while their complete
		// text and exact mention identities are unchanged. Match that frozen
		// projection, never infer a content mutation from this flag alone.
		if b.Text == expected && !seen[m.MessageID] {
			seen[m.MessageID] = true
			count++
		} else if b.Text != expected && m.Updated {
			return false, fmt.Errorf("changed daily query receipt")
		}
	}
	if count > 1 {
		return false, fmt.Errorf("ambiguous daily query receipt")
	}
	return count == 1, nil
}

func renderDailyDirectory(cards []repo.AbeeDailyPublishedCard, outcomes []repo.AbeeDailyProcessingOutcome, at time.Time, spec dailyDirectorySpec) string {
	var b strings.Builder
	fmt.Fprintf(&b, "本群最近%d条已发送总结目录（按实际发送时间倒序；查询于%s；目录不代替全文）：\n", spec.Limit, at.In(abeeDailyZone).Format("01-02 15:04:05"))
	if len(cards) == 0 {
		b.WriteString("未查到已发送卡片。\n")
	}
	for i, c := range cards {
		title := strings.SplitN(larkabee.VisibleCardText(c.Content), "\n", 2)[0]
		if runes := []rune(title); len(runes) > 180 {
			title = string(runes[:180]) + "…"
		}
		sent := "发送时间未记录"
		if c.SentAt != nil {
			sent = c.SentAt.In(abeeDailyZone).Format("01-02 15:04:05")
		}
		fmt.Fprintf(&b, "%d. %s｜%s｜消息ID %s\n", i+1, title, sent, c.MessageID)
	}
	if spec.Processing {
		b.WriteString("\n今日尚未发卡的处理记录（处理状态不等于已发卡，也不保证补发）：\n")
		if len(outcomes) == 0 {
			b.WriteString("未查到尚未发卡的记录。\n")
		}
		for _, o := range outcomes {
			fmt.Fprintf(&b, "%s–%s：%s，共%d窗", o.WindowStart.In(abeeDailyZone).Format("15:04"), o.WindowEnd.In(abeeDailyZone).Format("15:04"), dailyDirectoryStatus(o.Status), o.Count)
			if o.Reason != "" {
				reason := map[string]string{repo.AbeeDailyNoMessages: "窗口内没有可处理的新消息", repo.AbeeDailyAgentSkipped: "内容审查判定本窗不发布", repo.AbeeDailyNoVisibleChange: "与已发结论相比没有新变化"}[o.Reason]
				if reason == "" {
					reason = "未取得可进一步解释的发布依据"
				}
				fmt.Fprintf(&b, "；%s", reason)
			}
			b.WriteByte('\n')
		}
	}
	return strings.TrimSpace(b.String())
}
func dailyDirectoryStatus(status string) string {
	for k, v := range map[string]string{"READY": "待领取", "CLAIMED": "处理中", "READY_TO_SEND": "等待发送门禁", "RETRYABLE": "处理未成功，等待重试", "SEND_UNKNOWN": "发送结果未知，待对账", "FAILED_FINAL": "本轮尝试已终止", "NO_CHANGE": "未发布（无变化或过滤）", "CANCELLED": "已取消"} {
		if status == k {
			return v
		}
	}
	return "状态 " + status
}

func newAbeeDailyDirectoryQueue(s *svc.ServiceContext) larkabee.DailyQueryQueue {
	if s == nil || s.Redis == nil || s.DefaultDB == nil || s.UsersModel == nil || s.LarkAbeeOpenAPIClient == nil {
		return nil
	}
	c := s.Conf().LarkAbee
	profiles, err := larkabee.NewLarkUserProfileLookup(larkabee.LarkChannelConfig{AppID: c.AppID, AppSecret: c.AppSecret, OpenBaseURL: c.OpenBaseURL})
	if err != nil {
		return nil
	}
	scope := fmt.Sprintf("%x", sha256.Sum256([]byte(webhookEnvironment(s)+"\x00"+c.AppID)))[:24]
	return &dailyDirectoryQueue{store: &dailyDirectoryRedisStore{cache: s.Redis, prefix: "abee:daily-query:{" + scope + "}:"}, api: s.LarkAbeeOpenAPIClient, resolver: larkabee.NewUserIdentityResolver(profiles, s.UsersModel), cards: repo.NewAbeeDailyDirectoryReader(s.DefaultDB), env: webhookEnvironment(s), app: c.AppID, now: time.Now, instance: newLarkAbeeHolderID()}
}

// Keep claim tokens process-independent; never use a user session or credential.
func newDailyDirectoryClaim() string { return uuid.NewString() }
