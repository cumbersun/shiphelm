package larkopenapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
)

// newTestClient 返回一个指向 httptest server、且已持有有效 token 的 client。
func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c := NewClient(Config{Enabled: true, BaseURL: srv.URL, AppID: "cli_app", AppSecret: "secret"})
	c.token = "t-test"
	c.tokenExpire = time.Now().Add(time.Hour)
	return c
}

func TestCreateChat(t *testing.T) {
	var gotPath, gotQuery string
	var gotBody map[string]any
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok","data":{"chat_id":"oc_123","name":"需求群","invalid_user_id_list":["ghost"]}}`))
	})

	got, err := c.CreateChat(context.Background(), CreateChatRequest{
		Name: "需求群", OwnerID: "vivienne-pm", UserIDType: "user_id",
		UserIDList: []string{"vivienne-pm", "wick-fe"}, BotIDList: []string{"cli_abee"},
	})
	if err != nil {
		t.Fatalf("CreateChat error: %v", err)
	}
	if got.ChatID != "oc_123" {
		t.Fatalf("chat id = %q", got.ChatID)
	}
	if len(got.InvalidUserIDList) != 1 || got.InvalidUserIDList[0] != "ghost" {
		t.Fatalf("invalid list = %v", got.InvalidUserIDList)
	}
	if gotPath != "/open-apis/im/v1/chats" {
		t.Fatalf("path = %q", gotPath)
	}
	if !strings.Contains(gotQuery, "user_id_type=user_id") {
		t.Fatalf("query = %q", gotQuery)
	}
	if gotBody["owner_id"] != "vivienne-pm" || gotBody["chat_mode"] != "group" {
		t.Fatalf("body = %+v", gotBody)
	}
	if _, ok := gotBody["bot_id_list"]; !ok {
		t.Fatalf("bot_id_list missing: %+v", gotBody)
	}
}

func TestCreateChatOmitsEmptyBotList(t *testing.T) {
	var gotBody map[string]any
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		_, _ = w.Write([]byte(`{"code":0,"data":{"chat_id":"oc_1"}}`))
	})
	if _, err := c.CreateChat(context.Background(), CreateChatRequest{Name: "g", UserIDList: []string{"a"}}); err != nil {
		t.Fatalf("CreateChat error: %v", err)
	}
	if _, ok := gotBody["bot_id_list"]; ok {
		t.Fatalf("bot_id_list should be omitted: %+v", gotBody)
	}
}

func TestCreateChatBusinessError(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":99991672,"msg":"no permission"}`))
	})
	if _, err := c.CreateChat(context.Background(), CreateChatRequest{Name: "g", UserIDList: []string{"a"}}); err == nil {
		t.Fatal("expected error on non-zero code")
	}
}

func TestCreateChatTabSkipsExistingURL(t *testing.T) {
	var created int
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			// 拉取走 /chat_tabs/list_tabs，写错路径飞书返回 404
			if !strings.HasSuffix(r.URL.Path, "/chat_tabs/list_tabs") {
				t.Errorf("list path = %q", r.URL.Path)
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"chat_tabs":[{"tab_name":"需求","tab_type":"url","tab_content":{"url":"https://codrive/req/1"}}]}}`))
			return
		}
		created++
		_, _ = w.Write([]byte(`{"code":0,"data":{}}`))
	})

	added, err := c.EnsureChatURLTab(context.Background(), "oc_1", "需求", "https://codrive/req/1")
	if err != nil {
		t.Fatalf("EnsureChatURLTab error: %v", err)
	}
	if added {
		t.Fatal("should skip when the same url tab exists")
	}
	if created != 0 {
		t.Fatalf("create called %d times", created)
	}
}

func TestCreateChatTabCreatesWhenMissing(t *testing.T) {
	var created int
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"code":0,"data":{"chat_tabs":[]}}`))
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/chat_tabs") {
			t.Errorf("create path = %q", r.URL.Path)
		}
		created++
		_, _ = w.Write([]byte(`{"code":0,"data":{}}`))
	})

	added, err := c.EnsureChatURLTab(context.Background(), "oc_1", "需求", "https://codrive/req/1")
	if err != nil {
		t.Fatalf("EnsureChatURLTab error: %v", err)
	}
	if !added || created != 1 {
		t.Fatalf("added=%v created=%d", added, created)
	}
}

func TestAddChatMembersBatches(t *testing.T) {
	var batches [][]string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			IDList []string `json:"id_list"`
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		batches = append(batches, body.IDList)
		if !strings.Contains(r.URL.RawQuery, "member_id_type=user_id") {
			t.Errorf("query = %q", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"invalid_id_list":[],"not_existed_id_list":[]}}`))
	})

	ids := make([]string, 0, 120)
	for i := 0; i < 120; i++ {
		ids = append(ids, string(rune('a'+i%26))+string(rune('0'+i%10))+string(rune('A'+i%26)))
	}
	failed, err := c.AddChatMembers(context.Background(), "oc_1", "", ids)
	if err != nil {
		t.Fatalf("AddChatMembers error: %v", err)
	}
	if len(failed) != 0 {
		t.Fatalf("failed = %v", failed)
	}
	if len(batches) != 3 || len(batches[0]) != 50 || len(batches[1]) != 50 || len(batches[2]) != 20 {
		t.Fatalf("batch sizes = %v", func() []int {
			out := make([]int, 0, len(batches))
			for _, b := range batches {
				out = append(out, len(b))
			}
			return out
		}())
	}
}

func TestAddChatMembersCollectsFailures(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"data":{"invalid_id_list":["bad-key"],"not_existed_id_list":["ghost"]}}`))
	})
	failed, err := c.AddChatMembers(context.Background(), "oc_1", "user_id", []string{"ok", "bad-key", "ghost"})
	if err != nil {
		t.Fatalf("AddChatMembers error: %v", err)
	}
	if len(failed) != 2 {
		t.Fatalf("failed = %v, want invalid + not_existed merged", failed)
	}
}

func TestAddChatMembersNoopOnEmpty(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("should not call lark for an empty id list")
	})
	if _, err := c.AddChatMembers(context.Background(), "oc_1", "user_id", nil); err != nil {
		t.Fatalf("AddChatMembers error: %v", err)
	}
}

func TestSearchChats(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.RawQuery, "query=%E9%9C%80%E6%B1%82") {
			t.Errorf("query = %q", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"items":[{"chat_id":"oc_1","name":"需求群"}]}}`))
	})
	items, err := c.SearchChats(context.Background(), "需求", 0)
	if err != nil {
		t.Fatalf("SearchChats error: %v", err)
	}
	if len(items) != 1 || items[0].ChatID != "oc_1" {
		t.Fatalf("items = %+v", items)
	}
}

func TestGetChat(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/open-apis/im/v1/chats/oc_1" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"name":"需求群"}}`))
	})
	chat, err := c.GetChat(context.Background(), "oc_1")
	if err != nil {
		t.Fatalf("GetChat error: %v", err)
	}
	// 飞书不回 chat_id 时用入参兜底，绑定流程后面要靠它写库
	if chat.ChatID != "oc_1" || chat.Name != "需求群" {
		t.Fatalf("chat = %+v", chat)
	}
}

func TestGetChatNotFound(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":232001,"msg":"chat not found"}`))
	})
	if _, err := c.GetChat(context.Background(), "oc_missing"); err == nil {
		t.Fatal("expected error for missing chat")
	}
}

func TestListChatsReadsEveryPageAsCaller(t *testing.T) {
	var tokens []string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/open-apis/im/v1/chats" || r.URL.Query().Get("page_size") != "100" {
			t.Errorf("request = %s %s", r.Method, r.URL.String())
		}
		tokens = append(tokens, r.URL.Query().Get("page_token"))
		if len(tokens) == 1 {
			_, _ = w.Write([]byte(`{"code":0,"data":{"items":[{"chat_id":"oc_1"}],"has_more":true,"page_token":"next"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"items":[{"chat_id":"oc_2"}],"has_more":false}}`))
	})

	items, err := c.ListChats(context.Background())
	if err != nil || len(items) != 2 || items[0].ChatID != "oc_1" || items[1].ChatID != "oc_2" {
		t.Fatalf("items=%+v err=%v", items, err)
	}
	if len(tokens) != 2 || tokens[0] != "" || tokens[1] != "next" {
		t.Fatalf("page tokens = %v", tokens)
	}
}

func TestListChatsRejectsRepeatedPageTokenWithoutPartialResults(t *testing.T) {
	calls := 0
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"code":0,"data":{"items":[{"chat_id":"oc_1"}],"has_more":true,"page_token":"same"}}`))
	})
	items, err := c.ListChats(context.Background())
	if err == nil || items != nil || calls != 2 {
		t.Fatalf("items=%+v err=%v calls=%d", items, err, calls)
	}
}

func TestListChatsDiscardsPartialPageOnRequestFailure(t *testing.T) {
	calls := 0
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Query().Get("page_token") == "next" {
			http.Error(w, "temporary failure", http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"items":[{"chat_id":"oc_1"}],"has_more":true,"page_token":"next"}}`))
	})
	items, err := c.ListChats(context.Background())
	if err == nil || items != nil || calls != 2 {
		t.Fatalf("items=%+v err=%v calls=%d", items, err, calls)
	}
}

// 建群失败需要把飞书原始 msg 带给调用方和日志，否则只剩错误码无法定位是谁、为何被拒；
// 同时保持结构化错误，剔除不可见成员的重试仍要靠它解析名单。
func TestCreateChatFailureExposesUpstreamMessage(t *testing.T) {
	const upstream = "bot is invisible to user ids: [Otis-QC]"
	var logs bytes.Buffer
	logx.SetWriter(logx.NewWriter(&logs))
	t.Cleanup(func() { logx.SetWriter(logx.NewWriter(os.Stderr)) })
	for name, status := range map[string]int{"http-400": http.StatusBadRequest, "api-code": http.StatusOK} {
		t.Run(name, func(t *testing.T) {
			logs.Reset()
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"code":232043,"msg":"` + upstream + `"}`))
			})
			_, err := c.CreateChat(context.Background(), CreateChatRequest{Name: "g", UserIDList: []string{"Otis-QC"}, BotIDList: []string{"cli_abee"}})
			if err == nil {
				t.Fatal("failure disappeared")
			}
			if !strings.Contains(err.Error(), "code=232043") || !strings.Contains(err.Error(), upstream) {
				t.Fatalf("error lacks upstream code/msg: %v", err)
			}
			if _, excluded := ExcludeInvisibleUsers(err, []string{"Otis-QC", "wick-fe"}); len(excluded) != 1 || excluded[0] != "Otis-QC" {
				t.Fatalf("structured error lost, excluded=%v", excluded)
			}
			if !strings.Contains(logs.String(), upstream) {
				t.Fatalf("upstream msg not logged: %s", logs.String())
			}
		})
	}
}
