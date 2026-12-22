package larkabee

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// 会话状态只在内存里时，换实例接管 / 发版重启 / 30 分钟 TTL / 1024 条 LRU 这四件事
// 都会把一段对话整段抹掉，用户看到的就是「失忆」和「确认了却没写进去」。
// 落库之后，谁接到消息都能接上同一段对话——这组用例钉的就是这件事。

type fakeConversationRepo struct {
	mu       sync.Mutex
	thread   string
	pending  *PendingInterrupt
	loadErr  error
	saveErr  error
	loads    int
	saves    int
	lastKey  [3]string
	lastSave struct {
		thread  string
		pending *PendingInterrupt
	}
}

func (f *fakeConversationRepo) Load(_ context.Context, chatID, larkUserID, userID string) (string, *PendingInterrupt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loads++
	f.lastKey = [3]string{chatID, larkUserID, userID}
	if f.loadErr != nil {
		return "", nil, f.loadErr
	}
	return f.thread, f.pending, nil
}

func (f *fakeConversationRepo) Save(_ context.Context, chatID, larkUserID, userID, threadID string, pending *PendingInterrupt) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saves++
	f.lastKey = [3]string{chatID, larkUserID, userID}
	f.lastSave.thread, f.lastSave.pending = threadID, pending
	f.thread, f.pending = threadID, pending
	return f.saveErr
}

// 起一个假 limen：记录每次 run 打到哪个线程，用来判断有没有复用库里那条。
func newLimenStubRecordingThreads(threads *[]string, mu *sync.Mutex) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == limenAPIPrefix+"/threads" {
			fmt.Fprint(w, `{"thread_id":"brand-new-thread"}`)
			return
		}
		mu.Lock()
		*threads = append(*threads, r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"human\",\"content\":\"q\"},{\"type\":\"ai\",\"content\":\"ok\"}]}\n\n")
	}))
}

func newClientWithRepo(t *testing.T, server *httptest.Server, repo ConversationRepository) *ServerClient {
	t.Helper()
	client, err := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "abee"}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	client.conversations.repo = repo
	return client
}

func TestConversationResumesThreadSavedByAnotherInstance(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	server := newLimenStubRecordingThreads(&paths, &mu)
	defer server.Close()
	repo := &fakeConversationRepo{thread: "thread-from-other-instance"}
	client := newClientWithRepo(t, server, repo)

	if _, err := client.Ask(context.Background(), AskInput{ConversationID: "oc_1\x00ou_9", UserID: "u-1", Prompt: "q"}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(paths) != 1 || !strings.Contains(paths[0], "thread-from-other-instance") {
		t.Fatalf("应当接着库里那条线程说下去，实际打到 %v", paths)
	}
	if repo.loads != 1 {
		t.Fatalf("只该回填一次，实际 %d 次", repo.loads)
	}
}

func TestConversationKeyIsSplitForStorage(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	server := newLimenStubRecordingThreads(&paths, &mu)
	defer server.Close()
	repo := &fakeConversationRepo{}
	client := newClientWithRepo(t, server, repo)

	if _, err := client.Ask(context.Background(), AskInput{ConversationID: "oc_abc\x00ou_xyz", UserID: "u-7", Prompt: "q"}); err != nil {
		t.Fatal(err)
	}
	// Postgres 的 text 存不了 0x00，键必须拆成三段落库。
	if repo.lastKey != [3]string{"oc_abc", "ou_xyz", "u-7"} {
		t.Fatalf("键没有正确拆分: %v", repo.lastKey)
	}
	for _, part := range repo.lastKey {
		if strings.ContainsRune(part, 0) {
			t.Fatalf("落库的字段里不许出现 0x00: %q", part)
		}
	}
}

func TestConversationPersistsThreadAndPendingAfterEachTurn(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	server := newLimenStubRecordingThreads(&paths, &mu)
	defer server.Close()
	repo := &fakeConversationRepo{}
	client := newClientWithRepo(t, server, repo)

	if _, err := client.Ask(context.Background(), AskInput{ConversationID: "oc_1\x00ou_9", UserID: "u-1", Prompt: "q"}); err != nil {
		t.Fatal(err)
	}
	if repo.saves == 0 {
		t.Fatal("每轮结束都要落库，否则换实例接管就丢")
	}
	if repo.lastSave.thread != "brand-new-thread" {
		t.Fatalf("新建的线程要落库，实际 %q", repo.lastSave.thread)
	}
}

func TestNewConversationClearsPersistedState(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	server := newLimenStubRecordingThreads(&paths, &mu)
	defer server.Close()
	repo := &fakeConversationRepo{thread: "old-thread"}
	client := newClientWithRepo(t, server, repo)

	if _, err := client.Ask(context.Background(), AskInput{ConversationID: "oc_1\x00ou_9", UserID: "u-1", Reset: true}); err != nil {
		t.Fatal(err)
	}
	if repo.lastSave.thread != "" {
		t.Fatalf("「新对话」要把库里的线程也清掉，否则换实例后旧上下文又回来了：%q", repo.lastSave.thread)
	}
}

func TestConversationStillAnswersWhenRepositoryIsDown(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	server := newLimenStubRecordingThreads(&paths, &mu)
	defer server.Close()
	repo := &fakeConversationRepo{loadErr: errors.New("db down"), saveErr: errors.New("db down")}
	client := newClientWithRepo(t, server, repo)

	// 库挂了宁可当作新会话，也不能让用户完全收不到回复。
	reply, err := client.Ask(context.Background(), AskInput{ConversationID: "oc_1\x00ou_9", UserID: "u-1", Prompt: "q"})
	if err != nil {
		t.Fatalf("库不可用不应当让这一轮失败: %v", err)
	}
	if strings.TrimSpace(reply) == "" {
		t.Fatal("库不可用时仍要给出答复")
	}
}

func TestConversationWorksWithoutRepository(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	server := newLimenStubRecordingThreads(&paths, &mu)
	defer server.Close()
	// repo 为 nil 是合法配置（本地联调、单测），行为与从前完全一致。
	client, err := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "abee"}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Ask(context.Background(), AskInput{ConversationID: "oc_1\x00ou_9", UserID: "u-1", Prompt: "q"}); err != nil {
		t.Fatal(err)
	}
}

// 2026-09-22 群里实测的那个「出卡下一轮回确认，被告知『当前没有待确认的操作』」：
// 票确实落了库，但 Service 是在拿 gate **之前**读 pending 的，而把库回填进内存的 hydrate
// 跑在 ask() 里、拿到 gate **之后**——差了一步。只要本实例内存里没有这条会话
// （换实例、重启、TTL、LRU 都会造成），这一轮就读到 nil。
// 这个用例把「内存空 + 库里有票」摆好，钉住回落必须生效。
func TestPendingConfirmationSurvivesEmptyMemory(t *testing.T) {
	var mu sync.Mutex
	var prompts []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == limenAPIPrefix+"/threads" {
			fmt.Fprint(w, `{"thread_id":"brand-new-thread"}`)
			return
		}
		var body map[string]any
		decodeJSON(t, r, &body)
		in, _ := body["input"].(map[string]any)
		list, _ := in["messages"].([]any)
		first, _ := list[0].(map[string]any)
		prompt, _ := first["content"].(string)
		mu.Lock()
		prompts = append(prompts, prompt)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"ai\",\"content\":\"\u5df2\u6267\u884c\"}]}\n\n")
	}))
	defer server.Close()

	repo := &fakeConversationRepo{
		thread: "thread-from-db",
		pending: &PendingInterrupt{
			Kind: PendingConfirmation,
			Confirmations: []ConfirmationTicket{{
				Tool:         "codrive.bug.batch_grant",
				ConfirmToken: "tok-from-db",
				Summary:      "批量建 10 条 Bug",
			}},
		},
	}
	// 全新 client：内存里一条会话都没有，模拟换实例接管 / 发版重启之后的那一轮。
	client := newClientWithRepo(t, server, repo)

	if got := client.PendingInterruptFor(context.Background(), "chat\x00user", "u1"); got == nil {
		t.Fatal("内存为空时没有回落查库，用户的票就这么丢了")
	} else if len(got.Confirmations) != 1 || got.Confirmations[0].ConfirmToken != "tok-from-db" {
		t.Fatalf("回落取到的票不对: %+v", got.Confirmations)
	}

	service := NewService(client, ServiceConfig{})
	if _, err := service.ReplyFor(context.Background(), Message{
		ConversationID: "chat\x00user", Content: "确认", UserID: "u1",
	}); err != nil {
		t.Fatalf("reply error = %v", err)
	}
	if len(prompts) == 0 || !strings.Contains(prompts[0], "tok-from-db") {
		t.Fatalf("「确认」没有被翻译成带 confirm_token 的重调: %q", prompts)
	}
	if !strings.Contains(prompts[0], "codrive.bug.batch_grant") {
		t.Fatalf("重调没有点名原工具: %q", prompts[0])
	}
}

// 库不可用时不能整轮报错——宁可让用户重说一次。
func TestPendingLookupToleratesRepoFailure(t *testing.T) {
	var mu sync.Mutex
	var threads []string
	server := newLimenStubRecordingThreads(&threads, &mu)
	defer server.Close()

	client := newClientWithRepo(t, server, &fakeConversationRepo{loadErr: errors.New("db down")})
	if got := client.PendingInterruptFor(context.Background(), "chat\x00user", "u1"); got != nil {
		t.Fatalf("库报错时应当当作没有待确认，实际 = %+v", got)
	}
}
