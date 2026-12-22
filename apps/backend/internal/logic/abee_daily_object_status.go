package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/middleware/permission"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/core/logx"
)

type dailyObjectSources interface {
	GetMessageContents(context.Context, string) ([]larkopenapi.ChatMessage, error)
	ListChatMemberOpenIDs(context.Context, string) ([]string, error)
}
type dailyObjectReader func(context.Context, larkabee.UserIdentity, repo.AbeeDailyObjectReference) (string, error)
type abeeDailyObjectSupport struct {
	history     repo.AbeeDailyObjectHistoryReader
	sources     dailyObjectSources
	resolver    larkabee.UserIdentityResolver
	read        dailyObjectReader
	days, limit int
	campaign    string
	appLinkHost string
}

func validateDailyObjectConfig(c config.LarkAbeeConf) error {
	if c.DailySummarySourceCheckMaxSeconds != 0 && (c.DailySummarySourceCheckMaxSeconds < 6 || c.DailySummarySourceCheckMaxSeconds > 30) {
		return fmt.Errorf("daily source check cap must be 0 (default) or 6..30 seconds")
	}
	if c.DailySummarySourceMaxMessages < 0 || c.DailySummarySourceMaxMessages > 1000 {
		return fmt.Errorf("daily source limit must be 0 (default) or 1..1000")
	}
	if c.DailySummaryObjectStatusEnabled && (!c.DailySummaryTodoStatusEnabled || c.DailySummaryObjectTrackDays < 1 || c.DailySummaryObjectTrackDays > 90 || c.DailySummaryObjectMaxReferences < 1 || c.DailySummaryObjectMaxReferences > 20) {
		return fmt.Errorf("object status requires two-phase delivery and explicit 1..90 days / 1..20 references")
	}
	return nil
}
func validateDailyObjectRuntime(env string, c config.LarkAbeeConf) error {
	if err := validateDailyObjectConfig(c); err != nil {
		return err
	}
	if c.DailySummaryObjectDebugCampaignID != "" && (env != "test" || !c.DailySummaryDebugEnabled || strings.TrimSpace(c.DailySummaryObjectDebugCampaignID) != c.DailySummaryObjectDebugCampaignID || len(c.DailySummaryObjectDebugCampaignID) > 128) {
		return fmt.Errorf("object debug campaign requires active test debug scope")
	}
	return nil
}
func newAbeeDailyObjectSupport(s *svc.ServiceContext, resolver larkabee.UserIdentityResolver) *abeeDailyObjectSupport {
	if s == nil || !s.Config.LarkAbee.DailySummaryObjectStatusEnabled {
		return nil
	}
	c := s.Config.LarkAbee
	if c.DailySummaryObjectDebugCampaignID != "" && (webhookEnvironment(s) != "test" || !c.DailySummaryDebugEnabled || strings.TrimSpace(c.DailySummaryObjectDebugCampaignID) != c.DailySummaryObjectDebugCampaignID || len(c.DailySummaryObjectDebugCampaignID) > 128) {
		logx.Errorf("[abee-daily-object] invalid debug campaign")
		return nil
	}
	if err := validateDailyObjectConfig(c); err != nil {
		logx.Errorf("[abee-daily-object] disabled: %v", err)
		return nil
	}
	return &abeeDailyObjectSupport{history: repo.NewAbeeDailyObjectStateRepository(s.DefaultDB, c.DailySummaryObjectDebugCampaignID), sources: s.LarkAbeeOpenAPIClient, resolver: resolver, read: dailyFormalObjectReader(s), appLinkHost: c.TodoTaskAppLinkHost, campaign: c.DailySummaryObjectDebugCampaignID, days: c.DailySummaryObjectTrackDays, limit: c.DailySummaryObjectMaxReferences}
}
func (s *abeeDailyObjectSupport) references(ctx context.Context, j repo.AbeeDailySummaryJob, fresh []repo.AbeeDailyObjectReference) ([]repo.AbeeDailyObjectReference, error) {
	h, err := s.history.LoadPublishedObjects(ctx, j, s.days)
	if err != nil {
		return nil, err
	}
	m := map[string]repo.AbeeDailyObjectReference{}
	for _, r := range append(h.References, fresh...) {
		if r.SeenAt.After(time.Now().Add(-time.Duration(s.days) * 24 * time.Hour)) {
			m[repo.DailyObjectKey(r)] = r
		}
	}
	out := make([]repo.AbeeDailyObjectReference, 0, len(m))
	for _, r := range m {
		out = append(out, r)
	}
	sort.Slice(out, func(i, k int) bool { return repo.DailyObjectKey(out[i]) < repo.DailyObjectKey(out[k]) })
	if len(out) > s.limit {
		return nil, fmt.Errorf("daily object reference budget exceeded (%d>%d)", len(out), s.limit)
	}
	return out, repo.ValidateDailyObjectReferences(out)
}
func (s *abeeDailyObjectSupport) prepare(ctx context.Context, j repo.AbeeDailySummaryJob, refs []repo.AbeeDailyObjectReference) ([]byte, []repo.AbeeDailyObjectFact, error) {
	if len(refs) > s.limit || repo.ValidateDailyObjectReferences(refs) != nil {
		return nil, nil, fmt.Errorf("invalid frozen daily object scope")
	}
	h, err := s.history.LoadPublishedObjects(ctx, j, s.days)
	if err != nil {
		return nil, nil, err
	}
	if len(refs) == 0 {
		return []byte("[]"), nil, nil
	}
	memberCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	var members []string
	if s.sources != nil {
		members, err = s.sources.ListChatMemberOpenIDs(memberCtx, j.ChatID)
	} else {
		err = fmt.Errorf("source client unavailable")
	}
	cancel()
	joined := map[string]bool{}
	for _, id := range members {
		joined[id] = true
	}
	facts := make([]repo.AbeeDailyObjectFact, len(refs))
	gate := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for n, r := range refs {
		wg.Add(1)
		go func(n int, r repo.AbeeDailyObjectReference) {
			defer wg.Done()
			gate <- struct{}{}
			defer func() { <-gate }()
			f := repo.AbeeDailyObjectFact{AbeeDailyObjectReference: r, Outcome: "unverified", CheckedAt: time.Now().UTC()}
			defer func() {
				if recover() != nil {
					f.Outcome, f.Status = "unverified", ""
				}
				f.CheckedAt = time.Now().UTC()
				facts[n] = f
			}()
			if err != nil || s.sources == nil || s.resolver == nil || s.read == nil {
				return
			}
			if !joined[r.AuthorOpenID] || !r.SeenAt.After(time.Now().Add(-time.Duration(s.days)*24*time.Hour)) {
				f.Outcome = "source_invalid"
				return
			}
			checkCtx, stop := context.WithTimeout(ctx, 2*time.Second)
			defer stop()
			rows, e := s.sources.GetMessageContents(checkCtx, r.SourceMessageID)
			if e != nil {
				return
			}
			var source *larkopenapi.ChatMessage
			for i := range rows {
				if rows[i].MessageID == r.SourceMessageID {
					if source != nil {
						return
					}
					source = &rows[i]
				}
			}
			if source == nil || source.Deleted || source.ChatID != j.ChatID || source.Sender.SenderType != "user" || source.Sender.ID != r.AuthorOpenID {
				f.Outcome = "source_invalid"
				return
			}
			version, e := abeeTodoMessageVersion(*source)
			if e != nil {
				return
			}
			if version != r.SourceVersion {
				f.Outcome = "source_invalid"
				return
			}
			f.SourceURL, _ = larkopenapi.TodoMessageSourceURL(*source, j.ChatID, s.appLinkHost)
			id, e := s.resolver.Resolve(checkCtx, r.AuthorOpenID)
			if e != nil || id.UserID == "" || id.UserKey == "" {
				return
			}
			state, e := s.read(checkCtx, id, r)
			if e != nil || state == "" {
				return
			}
			f.Outcome, f.Status = "verified", state
		}(n, r)
	}
	wg.Wait()
	baseline := map[string]repo.AbeeDailyObjectFact{}
	for _, f := range h.Facts {
		baseline[repo.DailyObjectKey(f.AbeeDailyObjectReference)] = f
	}
	changed := []repo.AbeeDailyObjectFact{}
	for i := range facts {
		f := facts[i]
		old, ok := baseline[repo.DailyObjectKey(f.AbeeDailyObjectReference)]
		f.BusinessStateChanged = ok && old.Outcome == "verified" && f.Outcome == "verified" && old.Status != f.Status
		facts[i] = f
		if !ok || old.Outcome != f.Outcome || old.Status != f.Status || old.SourceVersion != f.SourceVersion {
			changed = append(changed, f)
		}
	}
	raw, e := json.Marshal(facts)
	if e != nil {
		return nil, nil, e
	}
	if e = repo.ValidateDailyObjectFacts(raw); e != nil {
		return nil, nil, e
	}
	return raw, changed, nil
}

// A complete check snapshot supports current discussion facts, while only a
// verified business transition can independently create a published row.
func dailyObjectPublicationFacts(snapshot []byte, delta []repo.AbeeDailyObjectFact, discussion bool) ([]repo.AbeeDailyObjectFact, error) {
	if !discussion {
		return dailyObjectBusinessChanges(delta), nil
	}
	var facts []repo.AbeeDailyObjectFact
	if err := json.Unmarshal(snapshot, &facts); err != nil {
		return nil, err
	}
	changed := map[string]bool{}
	for _, f := range delta {
		changed[repo.DailyObjectKey(f.AbeeDailyObjectReference)] = f.BusinessStateChanged
	}
	for i := range facts {
		facts[i].BusinessStateChanged = changed[repo.DailyObjectKey(facts[i].AbeeDailyObjectReference)]
	}
	return facts, nil
}

func dailyObjectBusinessChanges(facts []repo.AbeeDailyObjectFact) []repo.AbeeDailyObjectFact {
	var out []repo.AbeeDailyObjectFact
	for _, f := range facts {
		if f.BusinessStateChanged && f.Outcome == "verified" && !dailyFactsObjectTerminal(f) {
			out = append(out, f)
		}
	}
	return out
}

// Invoke the same permission validators and typed read logic as Agent MCP.
// The Lark source author is freshly resolved. No creator identity, raw business
// SQL, model call, shared admin session or cached authorization is used here.
func dailyFormalObjectReader(s *svc.ServiceContext) dailyObjectReader {
	return func(ctx context.Context, id larkabee.UserIdentity, r repo.AbeeDailyObjectReference) (string, error) {
		path := "/api/agent/requirements/" + r.ObjectID + "/context"
		if r.ObjectType == "work_item" {
			path = "/api/agent/work-items/" + r.ObjectID
		}
		ctx = context.WithValue(ctx, ctxkey.UserIDKey, id.UserID)
		ctx = context.WithValue(ctx, ctxkey.SsoUsernameKey, id.UserKey)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
		if err != nil {
			return "", err
		}
		vc := &permission.ValidatorContext{Data: map[string]interface{}{}}
		validators := []permission.PermissionValidator{permission.NewIdentityValidator(s), permission.NewRoleValidator(s), permission.NewAPIPermissionValidator(s), permission.NewBusinessIsolationValidator(s), permission.NewResourceAccessValidator(s)}
		for _, v := range validators {
			if vc.SkipAllSubsequent || v.ShouldSkip(ctx, req, vc) {
				continue
			}
			ok, e := v.Validate(ctx, req, id.UserID, vc)
			if e != nil {
				return "", e
			}
			if !ok {
				return "", fmt.Errorf("original author access denied")
			}
		}
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, vc.Data)
		l := NewAgentMCPLogic(ctx, s)
		switch r.ObjectType {
		case "requirement":
			v, e := l.GetRequirementContext(r.ObjectID, nil)
			if e != nil {
				return "", e
			}
			if v == nil || v.Requirement.ID != r.ObjectID {
				return "", fmt.Errorf("object identity mismatch")
			}
			return v.Requirement.Status, nil
		case "work_item":
			v, e := l.GetWorkItemDetail(r.ObjectID)
			if e != nil {
				return "", e
			}
			if v == nil || v.WorkItemID != r.ObjectID {
				return "", fmt.Errorf("object identity mismatch")
			}
			return v.Status, nil
		}
		return "", fmt.Errorf("unsupported daily formal object type")
	}
}
func appendAbeeDailyObjectStatusCard(raw []byte, j repo.AbeeDailySummaryJob, facts []repo.AbeeDailyObjectFact) ([]byte, error) {
	if len(facts) == 0 || len(facts) > 20 {
		return nil, fmt.Errorf("invalid object card capacity")
	}
	var c abeeDailyCard
	if len(raw) > 0 {
		if json.Unmarshal(raw, &c) != nil || len(c.Elements) < 1 {
			return nil, fmt.Errorf("invalid base daily card")
		}
	} else {
		c.Config.WideScreenMode = true
		c.Header.Title.Tag = "plain_text"
		c.Header.Title.Content = "讨论总结 · " + j.LocalDate.In(abeeDailyZone).Format("01-02") + " · Codrive状态"
		c.Header.Template = "blue"
		var footer abeeDailyCardElement
		footer.Tag = "div"
		footer.Text.Tag = "lark_md"
		footer.Text.Content = "*群内说法、Lark TODO与Codrive正式状态分别核实；工作项完成不代表需求完成。*"
		c.Elements = []abeeDailyCardElement{footer}
	}
	body := "**Codrive 当前状态（以发送前核实为准）**\n"
	for _, f := range facts {
		label := "未核实（不可推断当前状态）"
		if f.Outcome == "verified" {
			stateLabel := agentRequirementStatusLabel(f.Status)
			if f.ObjectType == "work_item" {
				stateLabel = agentWorkItemStatusLabel(f.Status)
			}
			if stateLabel == "" {
				stateLabel = f.Status
			}
			label = safeAbeeDailyTodoStatusTitle(stateLabel) + "（Codrive 已核实）"
		} else if f.Outcome == "source_invalid" {
			label = "来源已失效，停止以此来源核实"
		}
		typ := "需求"
		if f.ObjectType == "work_item" {
			typ = "工作项"
		}
		if link := safeAbeeDailyTodoSourceLink(f.SourceURL); link != "" {
			label += " · [原消息](" + link + ")"
		}
		body += "- " + typ + "「" + safeAbeeDailyTodoStatusTitle(f.Reference) + "」：" + label + "（截至 " + f.CheckedAt.In(abeeDailyZone).Format("01-02 15:04:05") + "）\n"
	}
	var e abeeDailyCardElement
	e.Tag = "div"
	e.Text.Tag = "lark_md"
	if len(raw) > 0 {
		body += "\n*正文中的窗口内讨论属于讨论回顾；涉及当前 Codrive 状态时，以本节核实时刻与结果为准。*"
	}
	e.Text.Content = body
	c.Elements = append([]abeeDailyCardElement{e}, c.Elements...)
	return json.Marshal(c)
}
