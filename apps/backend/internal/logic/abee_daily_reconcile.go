package logic

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"io"
	"reflect"
	"strconv"
	"strings"
	"time"
)

type abeeDailyReceiptHistory interface {
	ListChatMessages(context.Context, string, time.Time, time.Time) ([]larkopenapi.ChatMessage, error)
}
type dailyReceiptPart struct {
	Tag      string `json:"tag"`
	Text     string `json:"text"`
	Href     string `json:"href,omitempty"`
	UserID   string `json:"user_id,omitempty"`
	UserName string `json:"user_name,omitempty"`
}
type dailyReceiptProjection struct {
	Title    string               `json:"title"`
	Elements [][]dailyReceiptPart `json:"elements"`
}

// ReconcileAbeeDailyUnknown is an explicit, positive-only recovery operation.
// It does not send messages. Only one exact, unedited card from this app and
// chat in the bounded attempted-send interval may confirm the frozen intent.
// Unsupported card syntax, unavailable history and ambiguity stay UNKNOWN.
func ReconcileAbeeDailyUnknown(ctx context.Context, store repo.AbeeDailyUnknownReceiptRepository, reader abeeDailyReceiptHistory, id, env, app, chat string) (string, error) {
	if store == nil || reader == nil || id == "" || env == "" || app == "" || chat == "" {
		return "", fmt.Errorf("daily reconciliation requires exact identity")
	}
	receipt, err := store.LoadUnknown(ctx, id, env, app, chat)
	if err != nil {
		return "", err
	}
	if receipt.JobID != id || receipt.Environment != env || receipt.AppID != app || receipt.ChatID != chat || receipt.AttemptedAt.IsZero() {
		return "", fmt.Errorf("receipt scope mismatch")
	}
	expected, err := dailyFrozenReceiptProjection(receipt.Content)
	if err != nil {
		return "", err
	}
	// The remote request is bounded by the HTTP client's timeout. A larger
	// two-minute search interval permits transit latency, never unbounded scans.
	start := receipt.AttemptedAt.Truncate(time.Second)
	end := start.Add(2 * time.Minute)
	if time.Now().Before(end) {
		return "", fmt.Errorf("receipt settlement interval has not elapsed; keep unknown")
	}
	readCtx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	messages, err := reader.ListChatMessages(readCtx, chat, start, end)
	if err != nil {
		return "", fmt.Errorf("daily reconciliation history unavailable: %w", err)
	}
	matched := ""
	var matchedAt time.Time
	seen := map[string]bool{}
	for _, m := range messages {
		if m.ChatID != chat || m.Sender.SenderType != "app" || m.Sender.ID != app || m.MsgType != "interactive" || m.MessageID == "" {
			continue
		}
		ms, e := strconv.ParseInt(m.CreateTime, 10, 64)
		if e != nil || time.UnixMilli(ms).Before(receipt.AttemptedAt.Truncate(time.Millisecond)) || !time.UnixMilli(ms).Before(end) {
			continue
		}
		var title struct {
			Title string `json:"title"`
		}
		if json.Unmarshal([]byte(m.Body.Content), &title) != nil {
			return "", fmt.Errorf("unreadable candidate card; keep unknown")
		}
		if title.Title != expected.Title {
			continue
		}
		var actual dailyReceiptProjection
		if m.Deleted || m.Updated || strictDailyReceiptJSON(m.Body.Content, &actual) != nil || resolveDailyReceiptMentions(&actual, m.Mentions) != nil || normalizeDailyReceiptProjection(&actual) != nil || !reflect.DeepEqual(actual, expected) {
			return "", fmt.Errorf("changed or unsupported same-title candidate; keep unknown")
		}
		if seen[m.MessageID] {
			continue
		}
		seen[m.MessageID] = true
		if matched != "" {
			return "", fmt.Errorf("multiple exact remote daily cards; keep unknown")
		}
		matched = m.MessageID
		matchedAt = time.UnixMilli(ms)
	}
	if matched == "" {
		return "", fmt.Errorf("no unique verified daily receipt; keep unknown")
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if err = store.ConfirmUnknown(persist, receipt, matched, matchedAt); err != nil {
		return "", err
	}
	return matched, nil
}
func strictDailyReceiptJSON(raw string, out any) error {
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return fmt.Errorf("trailing receipt JSON")
	}
	return nil
}
func normalizeDailyReceiptProjection(p *dailyReceiptProjection) error {
	if p.Title == "" || len(p.Elements) == 0 {
		return fmt.Errorf("empty receipt")
	}
	for i, row := range p.Elements {
		var out []dailyReceiptPart
		for _, v := range row {
			if v.Tag == "text" && v.Href == "" && v.UserID == "" && v.UserName == "" {
				if len(out) > 0 && out[len(out)-1].Tag == "text" {
					out[len(out)-1].Text += v.Text
				} else {
					out = append(out, v)
				}
			} else if v.Tag == "a" && v.Href != "" && v.Text != "" && v.UserID == "" && v.UserName == "" {
				out = append(out, v)
			} else if v.Tag == "at" && dailyReceiptOpenID(v.UserID) && v.UserName == "" && v.Text == "" && v.Href == "" {
				out = append(out, v)
			} else {
				return fmt.Errorf("unsupported remote receipt element")
			}
		}
		p.Elements[i] = out
	}
	return nil
}
func dailyFrozenReceiptProjection(raw string) (dailyReceiptProjection, error) {
	var c abeeDailyCard
	var out dailyReceiptProjection
	if err := strictDailyReceiptJSON(raw, &c); err != nil {
		return out, err
	}
	if c.Header.Title.Tag != "plain_text" {
		return out, fmt.Errorf("unsupported receipt header")
	}
	out.Title = c.Header.Title.Content
	for _, e := range c.Elements {
		if e.Tag != "div" || e.Text.Tag != "lark_md" {
			return out, fmt.Errorf("unsupported frozen card element")
		}
		parts, err := dailyReceiptMarkdown(e.Text.Content)
		if err != nil {
			return out, err
		}
		out.Elements = append(out.Elements, parts)
	}
	links := 0
	for _, row := range out.Elements {
		for _, part := range row {
			if part.Tag == "a" {
				links++
			}
		}
	}
	if links == 0 {
		return out, fmt.Errorf("receipt without source links requires manual review")
	}
	return out, normalizeDailyReceiptProjection(&out)
}

// Parse only the card protocol subset verified against actual Lark GET output.
// This is not natural-language interpretation. Rich media/mentions and unknown
// Markdown constructs require operator review instead of approximate matching.
func dailyReceiptMarkdown(s string) ([]dailyReceiptPart, error) {
	var out []dailyReceiptPart
	var text strings.Builder
	var emphasis []string
	flush := func() {
		if text.Len() > 0 {
			out = append(out, dailyReceiptPart{Tag: "text", Text: text.String()})
			text.Reset()
		}
	}
	for i := 0; i < len(s); {
		switch s[i] {
		case '*':
			mark := "*"
			if strings.HasPrefix(s[i:], "**") {
				mark = "**"
			}
			i += len(mark)
			if len(emphasis) > 0 && emphasis[len(emphasis)-1] == mark {
				emphasis = emphasis[:len(emphasis)-1]
			} else {
				emphasis = append(emphasis, mark)
			}
		case '[':
			j := strings.Index(s[i+1:], "](")
			if j < 0 {
				return nil, fmt.Errorf("unsupported receipt link")
			}
			j += i + 1
			k := strings.IndexByte(s[j+2:], ')')
			if k < 0 {
				return nil, fmt.Errorf("unterminated receipt link")
			}
			k += j + 2
			label, href := s[i+1:j], s[j+2:k]
			if label == "" || href == "" || strings.ContainsAny(label, "[]*<>`\\") || strings.ContainsAny(href, "()\n\r\t ") || !(strings.HasPrefix(href, "https://") || strings.HasPrefix(href, "http://")) {
				return nil, fmt.Errorf("unsupported receipt link content")
			}
			flush()
			out = append(out, dailyReceiptPart{Tag: "a", Text: label, Href: href})
			i = k + 1
		case '<':
			end := strings.Index(s[i:], "</at>")
			if end < 0 {
				return nil, fmt.Errorf("unsupported receipt mention")
			}
			end += i + len("</at>")
			id, err := dailyReceiptFrozenMention(s[i:end])
			if err != nil {
				return nil, err
			}
			flush()
			out = append(out, dailyReceiptPart{Tag: "at", UserID: id})
			i = end
		case '>', '`', '\\', '!', '~', '_', '#', ']':
			return nil, fmt.Errorf("unsupported receipt markdown construct")
		default:
			text.WriteByte(s[i])
			i++
		}
	}
	if len(emphasis) != 0 {
		return nil, fmt.Errorf("unbalanced receipt emphasis")
	}
	flush()
	return out, nil
}

// Lark replaces frozen mention labels with current directory names and emits
// placeholders. Resolve only its explicit open_id metadata; never compare names
// approximately or use names to infer an identity.
func resolveDailyReceiptMentions(p *dailyReceiptProjection, raw []json.RawMessage) error {
	needed := false
	for _, row := range p.Elements {
		for _, v := range row {
			needed = needed || v.Tag == "at"
		}
	}
	if !needed {
		return nil
	}
	type mention struct {
		ID        string `json:"id"`
		IDType    string `json:"id_type"`
		Key       string `json:"key"`
		Name      string `json:"name"`
		TenantKey string `json:"tenant_key"`
	}
	indexed := map[string]mention{}
	for _, r := range raw {
		var m mention
		if strictDailyReceiptJSON(string(r), &m) != nil || m.IDType != "open_id" || !dailyReceiptOpenID(m.ID) || !strings.HasPrefix(m.Key, "@_user_") || m.Name == "" {
			return fmt.Errorf("unsupported receipt mention metadata")
		}
		if _, exists := indexed[m.Key]; exists {
			return fmt.Errorf("ambiguous receipt mention metadata")
		}
		indexed[m.Key] = m
	}
	for i, row := range p.Elements {
		for j, v := range row {
			if v.Tag == "at" {
				m, ok := indexed[v.UserID]
				if !ok || v.UserName != m.Name || v.Text != "" || v.Href != "" {
					return fmt.Errorf("unverified receipt mention")
				}
				p.Elements[i][j] = dailyReceiptPart{Tag: "at", UserID: m.ID}
			}
		}
	}
	return nil
}
func dailyReceiptOpenID(s string) bool {
	if !strings.HasPrefix(s, "ou_") || len(s) <= 3 {
		return false
	}
	for _, r := range s[3:] {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}
func dailyReceiptFrozenMention(raw string) (string, error) {
	d := xml.NewDecoder(strings.NewReader(raw))
	token, err := d.Token()
	if err != nil {
		return "", fmt.Errorf("invalid frozen mention")
	}
	start, ok := token.(xml.StartElement)
	if !ok || start.Name.Local != "at" || start.Name.Space != "" || len(start.Attr) != 1 || start.Attr[0].Name.Local != "id" || start.Attr[0].Name.Space != "" || !dailyReceiptOpenID(start.Attr[0].Value) {
		return "", fmt.Errorf("unsupported frozen mention")
	}
	var label strings.Builder
	for {
		token, err = d.Token()
		if err != nil {
			return "", fmt.Errorf("invalid frozen mention")
		}
		switch v := token.(type) {
		case xml.CharData:
			label.Write(v)
		case xml.EndElement:
			if v.Name != start.Name {
				return "", fmt.Errorf("invalid frozen mention")
			}
			if _, err = d.Token(); err != io.EOF {
				return "", fmt.Errorf("trailing frozen mention")
			}
			return start.Attr[0].Value, nil
		default:
			return "", fmt.Errorf("unsupported frozen mention content")
		}
	}
}
