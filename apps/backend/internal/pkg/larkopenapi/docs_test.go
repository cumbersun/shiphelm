package larkopenapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestListWikiSpaces_SkipsNonTeam(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/open-apis/wiki/v2/spaces" {
			t.Fatalf("path %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"items":[
			{"space_id":"s-team","name":"团队","space_type":"team"},
			{"space_id":"s-person","name":"个人","space_type":"person"},
			{"space_id":"s-lib","name":"我的文档库","space_type":"my_library"}
		],"has_more":false}}`))
	})
	got, err := c.ListWikiSpaces(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].SpaceID != "s-team" {
		t.Fatalf("%+v", got)
	}
}

func TestListWikiNodes_Paginates(t *testing.T) {
	var pages int
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/open-apis/wiki/v2/spaces/sp1/nodes") {
			t.Fatalf("path %s", r.URL.Path)
		}
		pages++
		if r.URL.Query().Get("page_token") == "" {
			_, _ = w.Write([]byte(`{"code":0,"data":{"items":[{"obj_token":"d1","obj_type":"docx","has_child":true,"node_token":"n1"}],"page_token":"p2","has_more":true}}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"items":[{"obj_token":"d2","obj_type":"sheet","has_child":false}],"has_more":false}}`))
	})
	got, err := c.ListWikiNodes(context.Background(), "sp1", "n0")
	if err != nil {
		t.Fatal(err)
	}
	if pages != 2 || len(got) != 2 || got[0].ObjToken != "d1" || got[1].ObjType != "sheet" {
		t.Fatalf("pages=%d got=%+v", pages, got)
	}
}

func TestSubscribeFile(t *testing.T) {
	var gotPath, gotQuery string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		if r.Method != http.MethodPost {
			t.Fatalf("method %s", r.Method)
		}
		_, _ = w.Write([]byte(`{"code":0,"msg":"success"}`))
	})
	if err := c.SubscribeFile(context.Background(), "docxABC", "docx"); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/open-apis/drive/v1/files/docxABC/subscribe" {
		t.Fatalf("path %s", gotPath)
	}
	if !strings.Contains(gotQuery, "file_type=docx") {
		t.Fatalf("query %s", gotQuery)
	}
}

func TestAdvancePage_StopsOnRepeatedToken(t *testing.T) {
	t.Parallel()
	if next, ok := advancePage("p1", true, "p1"); ok || next != "" {
		t.Fatalf("repeated token next=%q ok=%v", next, ok)
	}
	if next, ok := advancePage("p1", true, "p2"); !ok || next != "p2" {
		t.Fatalf("advance next=%q ok=%v", next, ok)
	}
}

func TestSearchWikiDocs(t *testing.T) {
	var body map[string]any
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/open-apis/search/v2/doc_wiki/search" {
			t.Fatalf("path %s", r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = w.Write([]byte(`{"code":0,"data":{"res_units":[{"result_meta":{"token":"dox_1","doc_types":"DOCX","url":"https://x/wiki/w1"}}],"has_more":false}}`))
	})
	got, err := c.SearchWikiDocs(context.Background(), []string{"sp1"}, time.Unix(100, 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Token != "dox_1" {
		t.Fatalf("%+v", got)
	}
	if body["query"] != "" {
		t.Fatalf("query should be empty for create-time listing, got %#v", body["query"])
	}
	filter, _ := body["wiki_filter"].(map[string]any)
	if filter["space_ids"] == nil {
		t.Fatalf("body %+v", body)
	}
}

func TestGetLarkWikiNode(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/open-apis/wiki/v2/spaces/get_node" {
			t.Fatalf("path %s", r.URL.Path)
		}
		if r.URL.Query().Get("token") != "wik_1" || r.URL.Query().Get("obj_type") != "wiki" {
			t.Fatalf("query %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"node":{"obj_token":"dox_real","obj_type":"docx"}}}`))
	})
	got, err := c.GetLarkWikiNode(context.Background(), "wik_1")
	if err != nil {
		t.Fatal(err)
	}
	if got.ObjToken != "dox_real" || got.ObjType != "docx" {
		t.Fatalf("%+v", got)
	}
}

func TestListDocxBlocks_AndPatch(t *testing.T) {
	var patchPath string
	var patchBody map[string]any
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/blocks"):
			_, _ = w.Write([]byte(`{"code":0,"data":{"items":[{"block_id":"b1","text":{"elements":[{"text_run":{"content":"https://x","text_element_style":{"link":{"url":"https%3A%2F%2Fx"}}}}]}}],"has_more":false}}`))
		case r.Method == http.MethodPatch:
			patchPath = r.URL.Path
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &patchBody)
			_, _ = w.Write([]byte(`{"code":0}`))
		default:
			t.Fatalf("%s %s", r.Method, r.URL.Path)
		}
	})
	blocks, err := c.ListDocxBlocks(context.Background(), "dox_1")
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 1 || blocks[0].BlockID != "b1" || len(blocks[0].Elements) != 1 {
		t.Fatalf("%+v", blocks)
	}
	if err := c.PatchDocxBlock(context.Background(), "dox_1", "b1", blocks[0].Elements); err != nil {
		t.Fatal(err)
	}
	if patchPath != "/open-apis/docx/v1/documents/dox_1/blocks/b1" {
		t.Fatalf("path %s", patchPath)
	}
	if _, ok := patchBody["update_text_elements"]; !ok {
		t.Fatalf("body %+v", patchBody)
	}
}

func TestListDocxDocument_AndBatchUpdate(t *testing.T) {
	var batchPath string
	var batchQuery string
	var batchBody map[string]any
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/blocks"):
			_, _ = w.Write([]byte(`{"code":0,"data":{"items":[{"block_id":"b1","text":{"elements":[{"text_run":{"content":"https://x"}}]}}],"has_more":false,"document_revision_id":9}}`))
		case r.Method == http.MethodPatch && strings.Contains(r.URL.Path, "/batch_update"):
			batchPath = r.URL.Path
			batchQuery = r.URL.RawQuery
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &batchBody)
			_, _ = w.Write([]byte(`{"code":0}`))
		default:
			t.Fatalf("%s %s", r.Method, r.URL.Path)
		}
	})
	blocks, rev, err := c.ListDocxDocument(context.Background(), "dox_1")
	if err != nil {
		t.Fatal(err)
	}
	if rev != 9 || len(blocks) != 1 {
		t.Fatalf("rev=%d blocks=%+v", rev, blocks)
	}
	if err := c.BatchUpdateDocxBlocks(context.Background(), "dox_1", rev, "evt-1", []DocxBlockUpdate{{
		BlockID: "b1", Elements: blocks[0].Elements,
	}}); err != nil {
		t.Fatal(err)
	}
	if batchPath != "/open-apis/docx/v1/documents/dox_1/blocks/batch_update" {
		t.Fatalf("path %s", batchPath)
	}
	if !strings.Contains(batchQuery, "document_revision_id=9") || !strings.Contains(batchQuery, "client_token=evt-1") {
		t.Fatalf("query %s", batchQuery)
	}
	reqs, _ := batchBody["requests"].([]any)
	if len(reqs) != 1 {
		t.Fatalf("body %+v", batchBody)
	}
}
