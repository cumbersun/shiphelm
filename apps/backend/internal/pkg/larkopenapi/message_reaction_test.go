package larkopenapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestMessageReactionReadsAllActorsAndPages(t *testing.T) {
	calls := 0
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "GET" || r.URL.Path != "/open-apis/im/v1/messages/om_original/reactions" || r.URL.Query().Get("user_id_type") != "open_id" || r.URL.Query().Get("page_size") != "50" {
			t.Errorf("wrong reaction request: %s", r.URL)
		}
		if calls == 1 {
			fmt.Fprint(w, `{"code":0,"data":{"items":[{"reaction_id":"r1","operator":{"operator_id":"ou_B","operator_type":"user"},"action_time":"1792567325446","reaction_type":{"emoji_type":"OK"}}],"has_more":true,"page_token":"next"}}`)
			return
		}
		if r.URL.Query().Get("page_token") != "next" {
			t.Error("missing cursor")
		}
		fmt.Fprint(w, `{"code":0,"data":{"items":[{"reaction_id":"r2","operator":{"operator_id":"ou_C","operator_type":"user"},"action_time":"1792567393490","reaction_type":{"emoji_type":"UNKNOWN_CUSTOM"}}],"has_more":false}}`)
	})
	items, err := c.ListMessageReactions(context.Background(), "om_original", 100)
	if err != nil || len(items) != 2 || calls != 2 {
		t.Fatalf("items=%+v calls=%d err=%v", items, calls, err)
	}
	if items[0].Operator.OperatorID != "ou_B" || items[0].ActionTime != "1792567325446" || items[0].ReactionType.EmojiType != "OK" || items[1].ReactionType.EmojiType != "UNKNOWN_CUSTOM" {
		t.Fatalf("lost reaction evidence: %+v", items)
	}
}

func TestMessageReactionNeverTreatsPartialOrFailedReadAsEmpty(t *testing.T) {
	for name, reply := range map[string]string{
		"access_denied":    `{"code":99991672,"msg":"denied"}`,
		"missing_data":     `{"code":0}`,
		"missing_cursor":   `{"code":0,"data":{"items":[],"has_more":true}}`,
		"repeated_cursor":  `{"code":0,"data":{"items":[],"has_more":true,"page_token":"same"}}`,
		"duplicate_record": `{"code":0,"data":{"items":[{"reaction_id":"r1"},{"reaction_id":"r1"}],"has_more":false}}`,
		"over_budget":      `{"code":0,"data":{"items":[{"reaction_id":"r1"},{"reaction_id":"r2"}],"has_more":false}}`,
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { calls++; fmt.Fprint(w, reply) })
			items, err := c.ListMessageReactions(context.Background(), "om_original", 1)
			if err == nil || items != nil || calls > 3 {
				t.Fatalf("partial read accepted: items=%+v err=%v calls=%d", items, err, calls)
			}
		})
	}
}

func TestMessageReactionEmptySuccessAndLaterPageFailure(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"code":0,"data":{"items":[],"has_more":false}}`)
		})
		items, err := c.ListMessageReactions(context.Background(), "om_original", 50)
		if err != nil || len(items) != 0 {
			t.Fatalf("items=%+v err=%v", items, err)
		}
	})
	t.Run("later_page_failed", func(t *testing.T) {
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("page_token") != "" {
				fmt.Fprint(w, `{"code":99991672,"msg":"denied"}`)
				return
			}
			fmt.Fprint(w, `{"code":0,"data":{"items":[{"reaction_id":"r1"}],"has_more":true,"page_token":"next"}}`)
		})
		items, err := c.ListMessageReactions(context.Background(), "om_original", 100)
		if err == nil || !strings.Contains(err.Error(), "99991672") || items != nil {
			t.Fatalf("partial returned: %+v %v", items, err)
		}
	})
}

func TestMessageReactionRejectsInvalidInputBeforeNetwork(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { t.Error("invalid input sent to Lark") })
	for _, x := range []struct {
		id  string
		max int
	}{{"", 10}, {"om_1", 0}, {"om_1", 1001}} {
		if _, err := c.ListMessageReactions(context.Background(), x.id, x.max); err == nil {
			t.Error("invalid input accepted")
		}
	}
}

func TestMessageReactionBoundsEmptyPagesAndHonorsCancellation(t *testing.T) {
	t.Run("endless_empty_pages", func(t *testing.T) {
		calls := 0
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			calls++
			fmt.Fprintf(w, `{"code":0,"data":{"items":[],"has_more":true,"page_token":"page%d"}}`, calls)
		})
		items, err := c.ListMessageReactions(context.Background(), "om_original", 50)
		if err == nil || items != nil || calls != 2 {
			t.Fatalf("unbounded pagination: calls=%d items=%+v err=%v", calls, items, err)
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { t.Error("cancelled request reached Lark") })
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := c.ListMessageReactions(ctx, "om_original", 50); err != context.Canceled {
			t.Fatalf("cancellation lost: %v", err)
		}
	})
}
