package larkabee

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
)

type erroringResolver struct{ err error }

func (r *erroringResolver) Resolve(context.Context, string) (UserIdentity, error) {
	return UserIdentity{}, r.err
}

// 2026-09-18 本机断网实测：通讯录接口不可达时，用户收到的是「未找到匹配的 Codrive 用户」，
// 等于告诉一个有账号的人「你没账号」。传输故障与查无此人必须分开措辞。
func TestWorkerSeparatesLookupOutageFromUnmappedUser(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
		want string
	}{
		{"transport outage", errors.New(`get Lark user profile: read tcp: can't assign requested address`), "通讯录接口不可用"},
		{"genuinely unmapped", ErrLarkUserNotMapped, "未找到与您的 Lark 邮箱匹配"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			worker := NewWorker(newFakeChannel(), NewService(&stubAsker{reply: "must not run"}, ServiceConfig{}), &erroringResolver{err: tt.err})
			reply, err := worker.replyFor(context.Background(), &channeltypes.NormalizedMessage{
				MessageID: "om_1", ChatID: "oc_1", ChatType: "group", UserID: "ou_x", Content: "hi",
			}, "k", nil)
			if err != nil {
				t.Fatalf("replyFor() error = %v", err)
			}
			if !strings.Contains(reply, tt.want) {
				t.Fatalf("reply = %q, want it to contain %q", reply, tt.want)
			}
		})
	}
}

// 接了委托会话签发方之后，缺会话必须整条失败，而不是安静地拿共享凭证顶上——
// 那会让「谁 @ 就以谁的身份」这条安全属性在接线出错时无声失效。
func TestServerClientRefusesSharedCredentialWhenUserSessionRequired(t *testing.T) {
	var reached bool
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer server.Close()
	client, err := NewServerClient(ServerClientConfig{
		BaseURL: server.URL, AssistantID: "a",
		AccessToken: "shared-credential", RequireUserSession: true,
	}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Ask(context.Background(), AskInput{Prompt: "查我的需求", UserID: "u1"})
	if !errors.Is(err, ErrUserSessionRequired) {
		t.Fatalf("Ask() error = %v, want ErrUserSessionRequired", err)
	}
	if reached {
		t.Fatal("request must not reach limen without a delegated session")
	}
	// 没置位时（本地验证场景）仍允许回退，行为不变。
	client, err = NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "a", AccessToken: "shared-credential"}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Ask(context.Background(), AskInput{Prompt: "q", UserID: "u1"}); errors.Is(err, ErrUserSessionRequired) {
		t.Fatal("fallback must still work when the channel does not require per-user sessions")
	}
}
