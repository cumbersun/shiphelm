package logic

import (
	"context"
	"errors"
	"net/url"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larkcallback"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

func TestShouldRewriteLinkText(t *testing.T) {
	t.Parallel()
	raw := "https://gate-codrive.example/project-space/requirements/req-1"
	encoded := url.QueryEscape(raw)
	cases := []struct {
		name    string
		content string
		want    bool
	}{
		{"empty", "", true},
		{"raw url", raw, true},
		{"encoded url", encoded, true},
		{"already titled", "[需求] 看板", false},
		{"user edited", "看这个需求", false},
		{"bug prefix", "[BUG] x", false},
		{"zero width", raw + "\u200b", true},
		{"bare prefix", "[需求]", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldRewriteLinkText(tc.content, encoded); got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

func TestRewriteDocxElements_OnlyNakedCodriveLink(t *testing.T) {
	t.Parallel()
	raw := "https://gate-codrive.example/project-space/requirements/req-1"
	encoded := url.QueryEscape(raw)
	elements := []larkopenapi.DocxTextElement{
		{TextRun: &larkopenapi.DocxTextRun{Content: "前缀", Style: &larkopenapi.DocxTextStyle{}}},
		{TextRun: &larkopenapi.DocxTextRun{
			Content: raw,
			Style:   &larkopenapi.DocxTextStyle{Link: &larkopenapi.DocxLink{URL: encoded}},
		}},
		{TextRun: &larkopenapi.DocxTextRun{
			Content: "手改过",
			Style:   &larkopenapi.DocxTextStyle{Link: &larkopenapi.DocxLink{URL: encoded}},
		}},
	}
	changed, out := rewriteDocxElements(elements, func(link string) string {
		if _, ok := larkcallback.ParseShareURL(link); !ok {
			t.Fatalf("unexpected link %s", link)
		}
		return "[需求] 管理驾驶仓"
	})
	if !changed {
		t.Fatal("expected change")
	}
	if out[0].TextRun.Content != "前缀" {
		t.Fatalf("plain text %q", out[0].TextRun.Content)
	}
	if out[1].TextRun.Content != "[需求] 管理驾驶仓" {
		t.Fatalf("rewritten %q", out[1].TextRun.Content)
	}
	if out[1].TextRun.Style.Link.URL != encoded {
		t.Fatalf("link url changed %q", out[1].TextRun.Style.Link.URL)
	}
	if out[2].TextRun.Content != "手改过" {
		t.Fatalf("user text overwritten %q", out[2].TextRun.Content)
	}
}

type fakeDocAPI struct {
	mu                sync.Mutex
	blocks            []larkopenapi.DocxBlock
	revisionID        int64
	patched           []larkopenapi.DocxTextElement
	batchN            int
	batchRevision     int64
	batchToken        string
	batchUpdates      []larkopenapi.DocxBlockUpdate
	batchErr          error
	spaces            []larkopenapi.WikiSpace
	nodes             map[string][]larkopenapi.LarkWikiNode
	wikiNodes         map[string]larkopenapi.LarkWikiNode
	search            []larkopenapi.WikiSearchHit
	searchAfter       []time.Time
	getNodes          []string
	subs              []string
	listParents       []string
	listFailRemaining int
	listHold          <-chan struct{}
	searchNotify      chan struct{}
}

func (f *fakeDocAPI) ListWikiSpaces(context.Context) ([]larkopenapi.WikiSpace, error) {
	return f.spaces, nil
}
func (f *fakeDocAPI) ListWikiNodes(_ context.Context, spaceID, parent string) ([]larkopenapi.LarkWikiNode, error) {
	f.mu.Lock()
	f.listParents = append(f.listParents, parent)
	if f.listFailRemaining > 0 {
		f.listFailRemaining--
		f.mu.Unlock()
		return nil, errors.New("list fail")
	}
	hold := f.listHold
	f.mu.Unlock()
	if hold != nil {
		<-hold
	}
	if parent != "" {
		return f.nodes[parent], nil
	}
	return f.nodes[spaceID], nil
}
func (f *fakeDocAPI) SearchWikiDocs(_ context.Context, _ []string, createdAfter time.Time) ([]larkopenapi.WikiSearchHit, error) {
	f.mu.Lock()
	f.searchAfter = append(f.searchAfter, createdAfter)
	notify := f.searchNotify
	f.mu.Unlock()
	if notify != nil {
		select {
		case notify <- struct{}{}:
		default:
		}
	}
	return f.search, nil
}
func (f *fakeDocAPI) GetLarkWikiNode(_ context.Context, token string) (larkopenapi.LarkWikiNode, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.getNodes = append(f.getNodes, token)
	if n, ok := f.wikiNodes[token]; ok {
		return n, nil
	}
	return larkopenapi.LarkWikiNode{}, nil
}
func (f *fakeDocAPI) SubscribeFile(_ context.Context, fileToken, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subs = append(f.subs, fileToken)
	return nil
}
func (f *fakeDocAPI) ListDocxDocument(context.Context, string) ([]larkopenapi.DocxBlock, int64, error) {
	return f.blocks, f.revisionID, nil
}
func (f *fakeDocAPI) BatchUpdateDocxBlocks(_ context.Context, _ string, revisionID int64, clientToken string, updates []larkopenapi.DocxBlockUpdate) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.batchErr != nil {
		return f.batchErr
	}
	f.batchN++
	f.batchRevision = revisionID
	f.batchToken = clientToken
	f.batchUpdates = append([]larkopenapi.DocxBlockUpdate(nil), updates...)
	if len(updates) > 0 {
		f.patched = append([]larkopenapi.DocxTextElement(nil), updates[len(updates)-1].Elements...)
	}
	return nil
}

func TestRewriteDoc_PatchesNakedLinkAndSkipsSecondPass(t *testing.T) {
	raw := "https://gate-codrive.example/project-space/requirements/req-1"
	encoded := url.QueryEscape(raw)
	api := &fakeDocAPI{blocks: []larkopenapi.DocxBlock{{
		BlockID: "b1",
		Elements: []larkopenapi.DocxTextElement{{
			TextRun: &larkopenapi.DocxTextRun{
				Content: raw,
				Style:   &larkopenapi.DocxTextStyle{Link: &larkopenapi.DocxLink{URL: encoded}},
			},
		}},
	}}}
	w := &larkDocRewriteWorker{
		api:      api,
		titleOf:  func(string) string { return "[需求] 看板" },
		debounce: time.Millisecond,
	}
	if _, _, err := w.rewrite(context.Background(), "dox_1", "evt-1"); err != nil {
		t.Fatal(err)
	}
	if api.batchN != 1 || api.patched[0].TextRun.Content != "[需求] 看板" {
		t.Fatalf("first pass %+v n=%d", api.patched, api.batchN)
	}
	api.blocks[0].Elements[0].TextRun.Content = "[需求] 看板"
	if _, _, err := w.rewrite(context.Background(), "dox_1", "evt-1"); err != nil {
		t.Fatal(err)
	}
	if api.batchN != 1 {
		t.Fatalf("second pass patched %d", api.batchN)
	}
}

func TestTitleForShareURL_EmptyLookupDoesNotPersistPrefix(t *testing.T) {
	t.Parallel()
	raw := "https://gate-codrive.example/project-space/requirements/req-1"
	if got := titleForShareURL(raw, nil); got != "" {
		t.Fatalf("nil lookup %q", got)
	}
	if got := titleForShareURL(raw, &LarkCallbackLogic{}); got != "[需求]" {
		t.Fatalf("empty stores %q", got)
	}
	if got := titleForShareURL("https://gate-codrive.example/project-space/requirements", nil); got != "Codrive 需求列表" {
		t.Fatalf("list %q", got)
	}
}

type missReqStore struct{}

func (missReqStore) FindOne(context.Context, string) (*model.Requirements, error) {
	return nil, errors.New("missing")
}

func (missReqStore) FindOneByRequirementNo(context.Context, string) (*model.Requirements, error) {
	return nil, errors.New("missing")
}

func TestTitleForShareURL_EmptyNameUsesKindLabel(t *testing.T) {
	t.Parallel()
	raw := "https://gate-codrive.example/project-space/requirements/req-1"
	lookup := &LarkCallbackLogic{ctx: context.Background(), req: missReqStore{}}
	if got := titleForShareURL(raw, lookup); got != "[需求]" {
		t.Fatalf("got %q", got)
	}
}

func TestRewriteDocxElements_PlainURLWithoutLinkStyle(t *testing.T) {
	t.Parallel()
	raw := "https://gate-codrive.example/project-space/requirements/req-1"
	elements := []larkopenapi.DocxTextElement{{
		TextRun: &larkopenapi.DocxTextRun{Content: raw + "\u200b"},
	}}
	changed, out := rewriteDocxElements(elements, func(string) string { return "[需求] 看板" })
	if !changed {
		t.Fatal("expected change")
	}
	if out[0].TextRun.Content != "[需求] 看板" {
		t.Fatalf("content %q", out[0].TextRun.Content)
	}
	if out[0].TextRun.Style == nil || out[0].TextRun.Style.Link == nil || out[0].TextRun.Style.Link.URL == "" {
		t.Fatal("plain url should keep a link")
	}
}

func TestRewriteDocxElements_EmptyTitleLeavesNakedLink(t *testing.T) {
	t.Parallel()
	raw := "https://gate-codrive.example/project-space/requirements/req-1"
	encoded := url.QueryEscape(raw)
	elements := []larkopenapi.DocxTextElement{{
		TextRun: &larkopenapi.DocxTextRun{
			Content: raw,
			Style:   &larkopenapi.DocxTextStyle{Link: &larkopenapi.DocxLink{URL: encoded}},
		},
	}}
	changed, out := rewriteDocxElements(elements, func(string) string { return "" })
	if changed {
		t.Fatal("empty title should not patch")
	}
	if out[0].TextRun.Content != raw {
		t.Fatalf("content %q", out[0].TextRun.Content)
	}
	changed, out = rewriteDocxElements(out, func(string) string { return "[需求] 看板" })
	if !changed || out[0].TextRun.Content != "[需求] 看板" {
		t.Fatalf("later title should still rewrite content=%q changed=%v", out[0].TextRun.Content, changed)
	}
}

func TestRewriteWorker_DebouncesSameToken(t *testing.T) {
	raw := "https://gate-codrive.example/project-space/requirements/req-1"
	encoded := url.QueryEscape(raw)
	api := &fakeDocAPI{blocks: []larkopenapi.DocxBlock{{
		BlockID: "b1",
		Elements: []larkopenapi.DocxTextElement{{
			TextRun: &larkopenapi.DocxTextRun{
				Content: raw,
				Style:   &larkopenapi.DocxTextStyle{Link: &larkopenapi.DocxLink{URL: encoded}},
			},
		}},
	}}}
	w := newLarkDocRewriteWorker(api, func(string) string { return "[需求] 看板" }, 40*time.Millisecond)
	w.EnqueueDocEdit(LarkDocEditJob{FileToken: "dox_1", FileType: "docx"})
	w.EnqueueDocEdit(LarkDocEditJob{FileToken: "dox_1", FileType: "docx"})
	deadline := time.Now().Add(400 * time.Millisecond)
	for time.Now().Before(deadline) {
		api.mu.Lock()
		n := api.batchN
		api.mu.Unlock()
		if n >= 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(80 * time.Millisecond)
	api.mu.Lock()
	defer api.mu.Unlock()
	if api.batchN != 1 {
		t.Fatalf("expected one coalesced patch, n=%d", api.batchN)
	}
}

func TestRewriteDoc_BatchesBlocksAndCachesTitle(t *testing.T) {
	raw := "https://gate-codrive.example/project-space/requirements/req-1"
	encoded := url.QueryEscape(raw)
	run := func() larkopenapi.DocxTextElement {
		return larkopenapi.DocxTextElement{TextRun: &larkopenapi.DocxTextRun{
			Content: raw,
			Style:   &larkopenapi.DocxTextStyle{Link: &larkopenapi.DocxLink{URL: encoded}},
		}}
	}
	api := &fakeDocAPI{
		revisionID: 7,
		blocks: []larkopenapi.DocxBlock{
			{BlockID: "b1", Elements: []larkopenapi.DocxTextElement{run()}},
			{BlockID: "b2", Elements: []larkopenapi.DocxTextElement{run()}},
		},
	}
	lookups := 0
	w := &larkDocRewriteWorker{
		api:     api,
		titleOf: func(string) string { lookups++; return "[需求] 看板" },
	}
	if _, patched, err := w.rewrite(context.Background(), "dox_1", "evt-batch"); err != nil {
		t.Fatal(err)
	} else if patched != 2 {
		t.Fatalf("patched %d", patched)
	}
	if lookups != 1 {
		t.Fatalf("title lookups %d", lookups)
	}
	if api.batchN != 1 || api.batchRevision != 7 || api.batchToken != "evt-batch" || len(api.batchUpdates) != 2 {
		t.Fatalf("batch n=%d rev=%d token=%s updates=%d", api.batchN, api.batchRevision, api.batchToken, len(api.batchUpdates))
	}
}

func TestRewriteDoc_NoCodriveLinkSkipsWrite(t *testing.T) {
	api := &fakeDocAPI{blocks: []larkopenapi.DocxBlock{{
		BlockID:  "b1",
		Elements: []larkopenapi.DocxTextElement{{TextRun: &larkopenapi.DocxTextRun{Content: "普通文字"}}},
	}}}
	w := &larkDocRewriteWorker{api: api, titleOf: func(string) string { return "[需求] 看板" }}
	if _, patched, err := w.rewrite(context.Background(), "dox_1", "evt-1"); err != nil {
		t.Fatal(err)
	} else if patched != 0 || api.batchN != 0 {
		t.Fatalf("patched=%d batchN=%d", patched, api.batchN)
	}
}

type memRewriteInbox struct {
	mu      sync.Mutex
	due     []LarkDocEditJob
	done    []string
	retries []string
}

func (m *memRewriteInbox) claimDue(context.Context, int) ([]LarkDocEditJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.due
	m.due = nil
	return out, nil
}
func (m *memRewriteInbox) markDone(_ context.Context, fileToken string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.done = append(m.done, fileToken)
	return nil
}
func (m *memRewriteInbox) markRetry(_ context.Context, fileToken string, _ error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.retries = append(m.retries, fileToken)
	return nil
}

func TestRewriteWorker_RetriesFailedRewrite(t *testing.T) {
	raw := "https://gate-codrive.example/project-space/requirements/req-1"
	encoded := url.QueryEscape(raw)
	api := &fakeDocAPI{
		batchErr: errors.New("429"),
		blocks: []larkopenapi.DocxBlock{{
			BlockID: "b1",
			Elements: []larkopenapi.DocxTextElement{{TextRun: &larkopenapi.DocxTextRun{
				Content: raw,
				Style:   &larkopenapi.DocxTextStyle{Link: &larkopenapi.DocxLink{URL: encoded}},
			}}},
		}},
	}
	inbox := &memRewriteInbox{}
	w := newLarkDocRewriteWorker(api, func(string) string { return "[需求] 看板" }, time.Millisecond)
	w.inbox = inbox
	w.EnqueueDocEdit(LarkDocEditJob{FileToken: "dox_1", FileType: "docx", EventID: "evt-fail"})
	deadline := time.Now().Add(400 * time.Millisecond)
	for time.Now().Before(deadline) {
		inbox.mu.Lock()
		n := len(inbox.retries)
		inbox.mu.Unlock()
		if n >= 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("expected inbox retry")
}
