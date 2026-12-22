// Announcement validation covers publishing, including Unicode and safe excerpts.
package announcements

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNormalizeDraftAndPublication(t *testing.T) {
	now := time.Now()
	for _, kind := range []string{"maintenance", "incident", "product", "release", "other"} {
		got, err := Normalize(Content{Title: " 更新 ", Type: kind, Body: "# 新版本\n\n**支持** [工作台](https://example.com)", AudienceMode: "all"}, true, now)
		if err != nil || got.Title != "更新" || strings.Contains(got.Summary, "https") || !strings.Contains(got.Summary, "支持") {
			t.Fatalf("%s: %#v %v", kind, got, err)
		}
	}
	if _, err := Normalize(Content{Type: "release", AudienceMode: "selected"}, false, now); err != nil {
		t.Fatal(err)
	}
	cases := []Content{{Title: "", Type: "release", Body: "x", AudienceMode: "all"}, {Title: strings.Repeat("中", 101), Type: "release", Body: "x", AudienceMode: "all"}, {Title: "x", Type: "release", Body: "x", AudienceMode: "selected"}, {Title: "x", Type: "bad", Body: "x", AudienceMode: "all"}, {Title: "x", Type: "release", Body: "x", AudienceMode: "all", BannerEnabled: true, BannerText: "x", BannerExpiresAt: &now}}
	for _, c := range cases {
		if _, err := Normalize(c, true, now); err == nil {
			t.Errorf("accepted %#v", c)
		}
	}
	if _, err := Normalize(Content{Title: strings.Repeat("中", 100), Type: "release", Body: "x", AudienceMode: "all"}, true, now); err != nil {
		t.Fatal(err)
	}
}
func TestRecipientCanonicalization(t *testing.T) {
	c := Content{Type: "other", AudienceMode: "selected", RecipientIDs: []string{"00000000-0000-0000-0000-000000000002", "00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000002"}}
	out, err := Normalize(c, false, time.Now())
	if err != nil || len(out.RecipientIDs) != 2 || out.RecipientIDs[0] != c.RecipientIDs[1] {
		t.Fatalf("%+v %v", out, err)
	}
	c.RecipientIDs = []string{"bad"}
	if _, err = Normalize(c, false, time.Now()); err == nil {
		t.Fatal("invalid recipient")
	}
}

func TestPublicationErrorsIdentifyField(t *testing.T) {
	_, err := Normalize(Content{Type: "release", AudienceMode: "all", Body: "body"}, true, time.Now())
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/", nil)
	WriteError(w, r, err)
	var out struct {
		Data struct {
			FieldErrors map[string]string `json:"fieldErrors"`
		} `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != 400 || out.Data.FieldErrors["title"] == "" {
		t.Fatalf("missing title error: %s", w.Body.String())
	}
}

func TestListRejectsInvalidFilters(t *testing.T) {
	for _, f := range []Filters{{Type: "bad", Page: 1, PageSize: 20}, {Status: "bad", Page: 1, PageSize: 20}} {
		_, err := (&Store{}).List(context.Background(), f)
		if err == nil {
			t.Fatal("accepted invalid filter")
		}
	}
}
