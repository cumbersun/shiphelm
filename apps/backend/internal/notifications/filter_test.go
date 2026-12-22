package notifications

import (
	"net/url"
	"testing"
)

func TestNotificationMultiFiltersUseUnionWithinFieldAndIntersectionAcrossFields(t *testing.T) {
	f, err := ParseFilters(url.Values{"projectIds": {"p1,p2"}, "authorIds": {"a,b"}, "objectTypes": {"bug,requirement"}})
	if err != nil {
		t.Fatal(err)
	}
	got, counts := f.Apply([]Group{
		{ID: "one", ProjectID: "p1", AuthorID: "a", ObjectType: "bug"},
		{ID: "two", ProjectID: "p2", AuthorID: "b", ObjectType: "requirement"},
		{ID: "wrong-project", ProjectID: "p3", AuthorID: "a", ObjectType: "bug"},
		{ID: "wrong-author", ProjectID: "p1", AuthorID: "c", ObjectType: "bug"},
		{ID: "wrong-type", ProjectID: "p1", AuthorID: "a", ObjectType: "task"},
	}, nil)
	if len(got) != 2 || counts["all"] != 2 {
		t.Fatal(got, counts)
	}
}

func TestFilterLatestMessageBeforePagination(t *testing.T) {
	f, err := ParseFilters(url.Values{"authorId": {"one"}, "startAt": {"100"}, "endAt": {"200"}, "objectType": {"requirement"}, "projectId": {"project"}})
	if err != nil {
		t.Fatal(err)
	}
	base := Group{ID: "match", Category: "collaboration", AuthorID: "one", Author: "同名", At: 100, ObjectType: "requirement", ProjectID: "project"}
	groups := []Group{base}
	for _, change := range []func(*Group){
		func(g *Group) { g.AuthorID = "two" },
		func(g *Group) { g.At = 99 },
		func(g *Group) { g.At = 200 },
		func(g *Group) { g.ObjectType = "bug" },
		func(g *Group) { g.ProjectID = "other" },
		func(g *Group) { g.Archived = true },
	} {
		g := base
		change(&g)
		groups = append(groups, g)
	}
	got, counts := f.Apply(groups, nil)
	if len(got) != 1 || got[0].ID != "match" || counts["all"] != 1 {
		t.Fatal(got, counts)
	}
	f.Category = "abee"
	got, counts = f.Apply(groups, nil)
	if len(got) != 0 || counts["collaboration"] != 1 {
		t.Fatal(got, counts)
	}
}

func TestNotificationFilterValidationAndUnboundedDates(t *testing.T) {
	for _, values := range []url.Values{
		{"startAt": {"bad"}}, {"endAt": {"-1"}}, {"startAt": {"200"}, "endAt": {"100"}},
		{"startAt": {"100"}, "endAt": {"100"}}, {"objectType": {"unknown"}}, {"category": {"unknown"}}, {"scope": {"unknown"}},
	} {
		if _, err := ParseFilters(values); err == nil {
			t.Fatalf("accepted invalid filter: %v", values)
		}
	}
	f, err := ParseFilters(url.Values{"endAt": {"200"}, "includeArchived": {"true"}, "unread": {"true"}, "q": {"older text"}})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := f.Apply([]Group{{ID: "history", At: 1, Archived: true, Unread: true}, {ID: "read", At: 1}}, map[string]bool{"history": true})
	if len(got) != 1 || got[0].ID != "history" {
		t.Fatal(got)
	}
}
