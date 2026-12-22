package logic

import (
	"context"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

func TestSubscribeFullWalk_UsesGetNodeObjToken(t *testing.T) {
	api := &fakeDocAPI{
		spaces: []larkopenapi.WikiSpace{{SpaceID: "sp1", SpaceType: "team"}},
		nodes: map[string][]larkopenapi.LarkWikiNode{
			"sp1": {
				{NodeToken: "Y80Hw3duYiEDsbk8faCjWoLupch", ObjToken: "list_wrong", ObjType: "docx", HasChild: true},
				{NodeToken: "n_sheet", ObjToken: "sheet_a", ObjType: "sheet"},
			},
			"Y80Hw3duYiEDsbk8faCjWoLupch": {
				{NodeToken: "n_child", ObjToken: "list_child", ObjType: "docx"},
			},
		},
		wikiNodes: map[string]larkopenapi.LarkWikiNode{
			"Y80Hw3duYiEDsbk8faCjWoLupch": {ObjToken: "Tj7QdI1KIo2rn4xbgxFjK32DoFs", ObjType: "docx"},
			"n_child":                     {ObjToken: "dox_child", ObjType: "docx"},
		},
	}
	s := &larkDocSubscribeSync{api: api, qps: 50}
	stats, err := s.syncFull(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(api.subs) != 2 || api.subs[0] != "Tj7QdI1KIo2rn4xbgxFjK32DoFs" || api.subs[1] != "dox_child" {
		t.Fatalf("subs %+v", api.subs)
	}
	if len(api.getNodes) != 2 || api.getNodes[0] != "Y80Hw3duYiEDsbk8faCjWoLupch" || api.getNodes[1] != "n_child" {
		t.Fatalf("get_node %+v", api.getNodes)
	}
	if len(stats) != 1 || stats[0].Nodes != 3 || stats[0].Docx != 2 || stats[0].Subscribed != 2 || stats[0].Skipped["sheet"] != 1 {
		t.Fatalf("stats %+v", stats)
	}
}

func TestSubscribeIncremental_ResolvesObjToken(t *testing.T) {
	api := &fakeDocAPI{
		spaces: []larkopenapi.WikiSpace{{SpaceID: "sp1"}, {SpaceID: "sp2"}},
		search: []larkopenapi.WikiSearchHit{{Token: "wik_new", DocType: "DOCX"}},
		wikiNodes: map[string]larkopenapi.LarkWikiNode{
			"wik_new": {ObjToken: "dox_real", ObjType: "docx", SpaceID: "sp1"},
		},
	}
	s := &larkDocSubscribeSync{api: api, qps: 50}
	if err := s.syncIncremental(context.Background(), []string{"sp1"}, time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	if len(api.subs) != 1 || api.subs[0] != "dox_real" {
		t.Fatalf("subs %+v", api.subs)
	}
}

func TestSubscribeIncremental_SkipsStoredOK(t *testing.T) {
	api := &fakeDocAPI{
		spaces: []larkopenapi.WikiSpace{{SpaceID: "sp1"}},
		search: []larkopenapi.WikiSearchHit{{Token: "wik_new", DocType: "DOCX"}},
		wikiNodes: map[string]larkopenapi.LarkWikiNode{
			"wik_new": {ObjToken: "dox_real", ObjType: "docx", SpaceID: "sp1"},
		},
	}
	s := &larkDocSubscribeSync{api: api, qps: 50, nodes: newMemLarkDocStore()}
	if err := s.syncIncremental(context.Background(), []string{"sp1"}, time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	if err := s.syncIncremental(context.Background(), []string{"sp1"}, time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	if len(api.subs) != 1 || len(api.getNodes) != 1 {
		t.Fatalf("subs %+v get_node %+v", api.subs, api.getNodes)
	}
}

func TestSubscribeFullWalk_AllowListMissingFromList(t *testing.T) {
	api := &fakeDocAPI{
		spaces: []larkopenapi.WikiSpace{{SpaceID: "other", Name: "其它", SpaceType: "team"}},
		nodes: map[string][]larkopenapi.LarkWikiNode{
			"7696366467926724133": {{NodeToken: "n_test", ObjToken: "list_wrong", ObjType: "docx"}},
		},
		wikiNodes: map[string]larkopenapi.LarkWikiNode{
			"n_test": {ObjToken: "dox_test", ObjType: "docx"},
		},
	}
	s := &larkDocSubscribeSync{api: api, qps: 50}
	stats, err := s.syncFull(context.Background(), []string{"7696366467926724133"})
	if err != nil {
		t.Fatal(err)
	}
	if len(api.subs) != 1 || api.subs[0] != "dox_test" {
		t.Fatalf("subs %+v", api.subs)
	}
	if len(stats) != 1 || stats[0].SpaceID != "7696366467926724133" || stats[0].Nodes != 1 || stats[0].Docx != 1 || stats[0].Subscribed != 1 {
		t.Fatalf("stats %+v", stats)
	}
}

func TestSubscribeFullWalk_SkipsStoredOK(t *testing.T) {
	api := &fakeDocAPI{
		spaces: []larkopenapi.WikiSpace{{SpaceID: "sp1", SpaceType: "team"}},
		nodes: map[string][]larkopenapi.LarkWikiNode{
			"sp1": {{NodeToken: "n_a", ObjToken: "list_wrong", ObjType: "docx"}},
		},
		wikiNodes: map[string]larkopenapi.LarkWikiNode{
			"n_a": {ObjToken: "dox_a", ObjType: "docx", SpaceID: "sp1"},
		},
	}
	store := newMemLarkDocStore()
	s := &larkDocSubscribeSync{api: api, qps: 50, nodes: store}
	if _, err := s.syncFull(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	stats, err := s.syncFull(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(api.subs) != 1 || api.subs[0] != "dox_a" {
		t.Fatalf("subs %+v", api.subs)
	}
	if len(api.getNodes) != 1 || api.getNodes[0] != "n_a" {
		t.Fatalf("get_node %+v", api.getNodes)
	}
	if len(stats) != 1 || stats[0].Docx != 0 || stats[0].Subscribed != 0 {
		t.Fatalf("second pass stats %+v", stats)
	}
}

func TestSubscribeFullWalk_CursorResumesParents(t *testing.T) {
	api := &fakeDocAPI{
		spaces: []larkopenapi.WikiSpace{{SpaceID: "sp1", SpaceType: "team"}},
		nodes: map[string][]larkopenapi.LarkWikiNode{
			"sp1": {
				{NodeToken: "Y80Hw3duYiEDsbk8faCjWoLupch", ObjToken: "list_wrong", ObjType: "docx", HasChild: true},
			},
			"Y80Hw3duYiEDsbk8faCjWoLupch": {
				{NodeToken: "n_child", ObjToken: "list_child", ObjType: "docx"},
			},
		},
		wikiNodes: map[string]larkopenapi.LarkWikiNode{
			"Y80Hw3duYiEDsbk8faCjWoLupch": {ObjToken: "Tj7QdI1KIo2rn4xbgxFjK32DoFs", ObjType: "docx", SpaceID: "sp1"},
			"n_child":                     {ObjToken: "dox_child", ObjType: "docx", SpaceID: "sp1"},
		},
	}
	store := newMemLarkDocStore()
	s := &larkDocSubscribeSync{
		api:             api,
		qps:             50,
		nodes:           store,
		cursors:         store,
		fullStepParents: 1,
	}
	if _, err := s.syncFull(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if len(api.listParents) != 1 || api.listParents[0] != "" {
		t.Fatalf("first list %+v", api.listParents)
	}
	if len(api.subs) != 1 || api.subs[0] != "Tj7QdI1KIo2rn4xbgxFjK32DoFs" {
		t.Fatalf("first subs %+v", api.subs)
	}
	if _, err := s.syncFull(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if len(api.listParents) != 2 || api.listParents[1] != "Y80Hw3duYiEDsbk8faCjWoLupch" {
		t.Fatalf("second list %+v", api.listParents)
	}
	if len(api.subs) != 2 || api.subs[1] != "dox_child" {
		t.Fatalf("second subs %+v", api.subs)
	}
}

func TestSubscribeFullWalk_ListErrorDoesNotVisit(t *testing.T) {
	api := &fakeDocAPI{
		spaces: []larkopenapi.WikiSpace{{SpaceID: "sp1", SpaceType: "team"}},
		nodes: map[string][]larkopenapi.LarkWikiNode{
			"sp1": {{NodeToken: "n_a", ObjType: "docx"}},
		},
		wikiNodes: map[string]larkopenapi.LarkWikiNode{
			"n_a": {ObjToken: "dox_a", ObjType: "docx", SpaceID: "sp1"},
		},
		listFailRemaining: 1,
	}
	store := newMemLarkDocStore()
	s := &larkDocSubscribeSync{
		api:             api,
		qps:             50,
		nodes:           store,
		cursors:         store,
		fullStepParents: 1,
	}
	if _, err := s.syncFull(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if len(api.subs) != 0 {
		t.Fatalf("failed parent subscribed %+v", api.subs)
	}
	cur, _ := store.load(context.Background())
	if len(cur.Visited) != 0 {
		t.Fatalf("failed parent visited %+v", cur.Visited)
	}
	if _, err := s.syncFull(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if len(api.subs) != 1 || api.subs[0] != "dox_a" {
		t.Fatalf("retry subs %+v", api.subs)
	}
}

func TestSubscribeIncremental_ResumesFromWatermark(t *testing.T) {
	api := &fakeDocAPI{
		spaces: []larkopenapi.WikiSpace{{SpaceID: "sp1"}},
		search: []larkopenapi.WikiSearchHit{{Token: "wik_new", DocType: "DOCX"}},
		wikiNodes: map[string]larkopenapi.LarkWikiNode{
			"wik_new": {ObjToken: "dox_real", ObjType: "docx", SpaceID: "sp1"},
		},
	}
	store := newMemLarkDocStore()
	s := &larkDocSubscribeSync{api: api, qps: 50, nodes: store, cursors: store}
	lookback := time.Now().Add(-incrementalLookback)
	if err := s.syncIncremental(context.Background(), nil, lookback); err != nil {
		t.Fatal(err)
	}
	stale := time.Now().Add(-10 * time.Minute)
	store.mu.Lock()
	store.incWM = stale
	store.mu.Unlock()
	if err := s.syncIncremental(context.Background(), nil, time.Now().Add(-incrementalLookback)); err != nil {
		t.Fatal(err)
	}
	if len(api.searchAfter) < 2 {
		t.Fatalf("searches %d", len(api.searchAfter))
	}
	want := stale.Add(-incrementalOverlap)
	if api.searchAfter[1].After(want.Add(time.Second)) {
		t.Fatalf("search start %v want around %v", api.searchAfter[1], want)
	}
}

func TestSubscribeNode_RefreshesStaleObjToken(t *testing.T) {
	api := &fakeDocAPI{
		spaces: []larkopenapi.WikiSpace{{SpaceID: "sp1", SpaceType: "team"}},
		nodes: map[string][]larkopenapi.LarkWikiNode{
			"sp1": {{NodeToken: "n_a", ObjType: "docx"}},
		},
		wikiNodes: map[string]larkopenapi.LarkWikiNode{
			"n_a": {ObjToken: "dox_old", ObjType: "docx", SpaceID: "sp1"},
		},
	}
	store := newMemLarkDocStore()
	s := &larkDocSubscribeSync{api: api, qps: 50, nodes: store, objRefreshAfter: time.Millisecond}
	if _, err := s.syncFull(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	store.mu.Lock()
	rec := store.byNode["n_a"]
	rec.subscribedAt = time.Now().Add(-time.Hour)
	store.byNode["n_a"] = rec
	store.mu.Unlock()
	api.wikiNodes["n_a"] = larkopenapi.LarkWikiNode{ObjToken: "dox_new", ObjType: "docx", SpaceID: "sp1"}
	if _, err := s.syncFull(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if len(api.subs) != 2 || api.subs[1] != "dox_new" {
		t.Fatalf("subs %+v", api.subs)
	}
}

func TestSubscribeFullWalk_SkipsEmptyNodeToken(t *testing.T) {
	api := &fakeDocAPI{
		spaces: []larkopenapi.WikiSpace{{SpaceID: "sp1", SpaceType: "team"}},
		nodes: map[string][]larkopenapi.LarkWikiNode{
			"sp1": {{ObjToken: "list_only", ObjType: "docx"}},
		},
	}
	s := &larkDocSubscribeSync{api: api, qps: 50}
	stats, err := s.syncFull(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(api.subs) != 0 || len(api.getNodes) != 0 {
		t.Fatalf("subs %+v get_node %+v", api.subs, api.getNodes)
	}
	if len(stats) != 1 || stats[0].Nodes != 1 || stats[0].Docx != 0 || stats[0].Skipped["docx"] != 1 {
		t.Fatalf("stats %+v", stats)
	}
}
