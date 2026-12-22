package vibe

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Observe-only session watchers for Codex CLI and Cursor. Ported in spirit from
// Orbit's CodexCliWatcher / CursorWatcher: Codex/Cursor have no blocking PreToolUse
// hook, so we surface their sessions by tailing their on-disk session files.
//
// Conservative + best-effort: a session file modified within activeWindow is shown
// as an active observe-only session; once idle past activeWindow it moves to recent.
// Missing directories → no-op. We do not parse transcript semantics.
const (
	watchInterval = 10 * time.Second
	activeWindow  = 3 * time.Minute
)

type watchedSource struct {
	tool      Tool
	prefix    string
	roots     []string // candidate dirs
	globs     []string // file globs relative to a root (recursive handled manually)
}

// Watcher scans known AI-tool session dirs and reflects them into the store.
type Watcher struct {
	store   *Store
	sources []watchedSource
	seen    map[string]bool // session ids currently marked active by us
	stop    chan struct{}
}

func NewWatcher(store *Store) *Watcher {
	home := homeDirOr()
	return &Watcher{
		store: store,
		seen:  map[string]bool{},
		stop:  make(chan struct{}),
		sources: []watchedSource{
			{tool: ToolCodex, prefix: "codex", roots: []string{filepath.Join(home, ".codex", "sessions")}, globs: []string{"*.jsonl"}},
			{tool: ToolCursor, prefix: "cursor", roots: []string{filepath.Join(home, ".cursor")}, globs: []string{"agent-transcripts/*", "*.jsonl"}},
		},
	}
}

func (w *Watcher) Start() {
	go func() {
		w.scan()
		t := time.NewTicker(watchInterval)
		defer t.Stop()
		for {
			select {
			case <-w.stop:
				return
			case <-t.C:
				w.scan()
			}
		}
	}()
}

func (w *Watcher) scan() {
	nowT := time.Now()
	fresh := map[string]bool{}

	for _, src := range w.sources {
		for _, root := range src.roots {
			info, err := os.Stat(root)
			if err != nil || !info.IsDir() {
				continue
			}
			w.walk(root, src, nowT, fresh)
		}
	}

	// End sessions we previously marked active but didn't see fresh this round.
	for id := range w.seen {
		if !fresh[id] {
			w.store.ObserveEnd(id)
			delete(w.seen, id)
		}
	}
}

func (w *Watcher) walk(root string, src watchedSource, nowT time.Time, fresh map[string]bool) {
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if !matchAny(path, src.globs) {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		if nowT.Sub(fi.ModTime()) > activeWindow {
			return nil
		}
		id := src.prefix + ":" + path
		title := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		w.store.ObserveActive(id, src.tool, title, filepath.Dir(path), fi.ModTime().UnixMilli())
		fresh[id] = true
		w.seen[id] = true
		return nil
	})
}

func matchAny(path string, globs []string) bool {
	base := filepath.Base(path)
	for _, g := range globs {
		// match against base name and against the tail path segment.
		if ok, _ := filepath.Match(filepath.Base(g), base); ok {
			return true
		}
		if strings.Contains(g, "/") {
			seg := filepath.Base(filepath.Dir(path)) + "/" + base
			if ok, _ := filepath.Match(g, seg); ok {
				return true
			}
		}
	}
	return false
}
