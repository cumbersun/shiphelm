package logic

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkcallback"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"

	"github.com/zeromicro/go-zero/core/logx"
)

var formattedTitlePrefixes = []string{
	"[需求]", "[BUG]", "[项目]", "[任务]", "[话题]", "[视图]", "[资源日历]", "[迭代]", "[空间]", "[Codrive]",
}

var _ larkDocAPI = (*larkopenapi.Client)(nil)

type larkDocAPI interface {
	ListWikiSpaces(ctx context.Context) ([]larkopenapi.WikiSpace, error)
	ListWikiNodes(ctx context.Context, spaceID, parentNodeToken string) ([]larkopenapi.LarkWikiNode, error)
	SearchWikiDocs(ctx context.Context, spaceIDs []string, createdAfter time.Time) ([]larkopenapi.WikiSearchHit, error)
	GetLarkWikiNode(ctx context.Context, token string) (larkopenapi.LarkWikiNode, error)
	SubscribeFile(ctx context.Context, fileToken, fileType string) error
	ListDocxDocument(ctx context.Context, documentID string) ([]larkopenapi.DocxBlock, int64, error)
	BatchUpdateDocxBlocks(ctx context.Context, documentID string, revisionID int64, clientToken string, updates []larkopenapi.DocxBlockUpdate) error
}

const defaultRewriteTimeout = 30 * time.Second

type larkDocRewriteInbox interface {
	claimDue(ctx context.Context, limit int) ([]LarkDocEditJob, error)
	markDone(ctx context.Context, fileToken string) error
	markRetry(ctx context.Context, fileToken string, err error) error
}

type larkDocRewriteWorker struct {
	ctx      context.Context
	api      larkDocAPI
	titleOf  func(rawURL string) string
	inbox    larkDocRewriteInbox
	debounce time.Duration
	timeout  time.Duration

	mu       sync.Mutex
	timers   map[string]*time.Timer
	inflight map[string]chan struct{}
}

func newLarkDocRewriteWorker(api larkDocAPI, titleOf func(string) string, debounce time.Duration) *larkDocRewriteWorker {
	if debounce <= 0 {
		debounce = 1500 * time.Millisecond
	}
	return &larkDocRewriteWorker{
		ctx:      context.Background(),
		api:      api,
		titleOf:  titleOf,
		debounce: debounce,
		timeout:  defaultRewriteTimeout,
		timers:   map[string]*time.Timer{},
		inflight: map[string]chan struct{}{},
	}
}

func (w *larkDocRewriteWorker) EnqueueDocEdit(job LarkDocEditJob) {
	w.Enqueue(job.FileToken, job.FileType, job.EventID)
}

func (w *larkDocRewriteWorker) Enqueue(fileToken, fileType, eventID string) {
	if w == nil || w.api == nil {
		return
	}
	fileToken = strings.TrimSpace(fileToken)
	if fileToken == "" || strings.ToLower(strings.TrimSpace(fileType)) != "docx" {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if t := w.timers[fileToken]; t != nil {
		t.Stop()
	}
	w.timers[fileToken] = time.AfterFunc(w.debounce, func() {
		w.run(fileToken, eventID)
	})
}

func (w *larkDocRewriteWorker) run(fileToken, eventID string) {
	w.mu.Lock()
	delete(w.timers, fileToken)
	w.mu.Unlock()

	gate := w.lockToken(fileToken)
	defer w.unlockToken(fileToken, gate)

	parent := w.ctx
	if parent == nil {
		parent = context.Background()
	}
	timeout := w.timeout
	if timeout <= 0 {
		timeout = defaultRewriteTimeout
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	blocks, patched, err := w.rewrite(ctx, fileToken, eventID)
	if err != nil {
		logx.Errorf("[larkdoc] rewrite file_token=%s event_id=%s err=%v", fileToken, eventID, err)
		if w.inbox != nil {
			if markErr := w.inbox.markRetry(parent, fileToken, err); markErr != nil {
				logx.Errorf("[larkdoc] inbox retry file_token=%s err=%v", fileToken, markErr)
			}
		}
		return
	}
	if w.inbox != nil {
		if markErr := w.inbox.markDone(parent, fileToken); markErr != nil {
			logx.Errorf("[larkdoc] inbox done file_token=%s err=%v", fileToken, markErr)
		}
	}
	logx.Infof("[larkdoc] rewrite done file_token=%s event_id=%s blocks=%d patched=%d", fileToken, eventID, blocks, patched)
}

func (w *larkDocRewriteWorker) startInboxDrain(ctx context.Context) {
	if w == nil || w.inbox == nil {
		return
	}
	interval := w.debounce
	if interval <= 0 {
		interval = 1500 * time.Millisecond
	}
	go func() {
		tick := time.NewTicker(interval)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				jobs, err := w.inbox.claimDue(ctx, 20)
				if err != nil {
					logx.Errorf("[larkdoc] inbox claim err=%v", err)
					continue
				}
				for _, job := range jobs {
					w.Enqueue(job.FileToken, job.FileType, job.EventID)
				}
			}
		}
	}()
}

func (w *larkDocRewriteWorker) lockToken(fileToken string) chan struct{} {
	for {
		w.mu.Lock()
		if ch, ok := w.inflight[fileToken]; ok {
			w.mu.Unlock()
			<-ch
			continue
		}
		ch := make(chan struct{})
		w.inflight[fileToken] = ch
		w.mu.Unlock()
		return ch
	}
}

func (w *larkDocRewriteWorker) unlockToken(fileToken string, ch chan struct{}) {
	w.mu.Lock()
	delete(w.inflight, fileToken)
	close(ch)
	w.mu.Unlock()
}

func (w *larkDocRewriteWorker) rewrite(ctx context.Context, fileToken, eventID string) (int, int, error) {
	blocks, revisionID, err := w.api.ListDocxDocument(ctx, fileToken)
	if err != nil {
		return 0, 0, err
	}
	titleOf := cachedTitleOf(w.titleOf)
	var updates []larkopenapi.DocxBlockUpdate
	for _, block := range blocks {
		changed, next := rewriteDocxElements(block.Elements, titleOf)
		if !changed {
			continue
		}
		updates = append(updates, larkopenapi.DocxBlockUpdate{BlockID: block.BlockID, Elements: next})
	}
	if len(updates) == 0 {
		return len(blocks), 0, nil
	}
	if err := w.api.BatchUpdateDocxBlocks(ctx, fileToken, revisionID, eventID, updates); err != nil {
		return len(blocks), 0, err
	}
	return len(blocks), len(updates), nil
}

func cachedTitleOf(titleOf func(string) string) func(string) string {
	if titleOf == nil {
		return nil
	}
	cache := map[string]string{}
	return func(rawURL string) string {
		key := unescapeLink(rawURL)
		if key == "" {
			key = strings.TrimSpace(rawURL)
		}
		if got, ok := cache[key]; ok {
			return got
		}
		got := titleOf(rawURL)
		cache[key] = got
		return got
	}
}

func rewriteDocxElements(elements []larkopenapi.DocxTextElement, titleOf func(string) string) (bool, []larkopenapi.DocxTextElement) {
	if titleOf == nil {
		return false, elements
	}
	changed := false
	out := make([]larkopenapi.DocxTextElement, len(elements))
	copy(out, elements)
	for i := range out {
		run := out[i].TextRun
		if run == nil {
			continue
		}
		content := normalizeVisibleText(run.Content)
		link := ""
		decoded := ""
		if run.Style != nil && run.Style.Link != nil {
			link = strings.TrimSpace(run.Style.Link.URL)
		}
		if link != "" {
			decoded = unescapeLink(link)
			if _, ok := larkcallback.ParseShareURL(decoded); !ok {
				if _, ok = larkcallback.ParseShareURL(link); !ok {
					continue
				}
				decoded = link
			}
		} else if _, ok := larkcallback.ParseShareURL(content); ok {
			decoded = content
			link = content
		} else {
			continue
		}
		if !shouldRewriteLinkText(run.Content, link) {
			continue
		}
		title := strings.TrimSpace(titleOf(decoded))
		if title == "" || title == content {
			continue
		}
		cloned := *run
		cloned.Content = title
		if run.Style != nil {
			style := *run.Style
			cloned.Style = &style
		}
		if cloned.Style == nil {
			cloned.Style = &larkopenapi.DocxTextStyle{}
		}
		if cloned.Style.Link == nil || strings.TrimSpace(cloned.Style.Link.URL) == "" {
			cloned.Style.Link = &larkopenapi.DocxLink{URL: url.QueryEscape(decoded)}
		}
		out[i].TextRun = &cloned
		changed = true
	}
	return changed, out
}

func normalizeVisibleText(s string) string {
	s = strings.Map(func(r rune) rune {
		switch r {
		case '\u200b', '\u200c', '\u200d', '\ufeff', '\u2060':
			return -1
		default:
			return r
		}
	}, s)
	return strings.TrimSpace(s)
}

func unescapeLink(raw string) string {
	cur := strings.TrimSpace(raw)
	for i := 0; i < 2; i++ {
		next, err := url.QueryUnescape(cur)
		if err != nil || strings.TrimSpace(next) == "" || next == cur {
			break
		}
		cur = next
	}
	return strings.TrimSpace(cur)
}

func shouldRewriteLinkText(content, linkURL string) bool {
	content = normalizeVisibleText(content)
	if content == "" {
		return true
	}
	for _, prefix := range formattedTitlePrefixes {
		if strings.HasPrefix(content, prefix) {
			rest := strings.TrimSpace(strings.TrimPrefix(content, prefix))
			if rest != "" {
				return false
			}
			return true
		}
	}
	decoded := unescapeLink(linkURL)
	if content == strings.TrimSpace(linkURL) || content == decoded {
		return true
	}
	return stripURLQuery(content) == stripURLQuery(decoded)
}

func stripURLQuery(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		if i := strings.Index(raw, "?"); i >= 0 {
			return raw[:i]
		}
		return raw
	}
	u.RawQuery = ""
	u.Fragment = ""
	return strings.TrimRight(u.String(), "/")
}

func titleForShareURL(rawURL string, lookup *LarkCallbackLogic) string {
	target, ok := larkcallback.ParseShareURL(rawURL)
	if !ok {
		return ""
	}
	if target.ListLabel != "" {
		return larkcallback.FormatListTitle(target.ListLabel)
	}
	if lookup == nil {
		return ""
	}
	if target.Kind == larkcallback.KindDrawerPreview {
		kind, name := lookup.lookupDrawerPreviewTitle(target.ID)
		if strings.TrimSpace(name) == "" {
			return ""
		}
		return larkcallback.FormatTitle(kind, name)
	}
	name := strings.TrimSpace(lookup.lookupTitle(target))
	if name == "" {
		logx.Infof("[larkdoc] title miss kind=%s id=%s", target.Kind, target.ID)
	}
	return larkcallback.FormatTitle(target.Kind, name)
}
