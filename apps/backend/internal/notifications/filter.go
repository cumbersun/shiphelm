package notifications

import (
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Filters apply to the latest eligible message in each authorized conversation.
// Date boundaries are Unix milliseconds, inclusive start and exclusive end.
type Filters struct {
	Category, Scope, Query                                string
	ProjectIDs, AuthorIDs, ObjectTypes, AnnouncementTypes []string
	Unread, IncludeArchived                               bool
	StartAt, EndAt                                        int64
}

func ParseFilters(values url.Values) (Filters, error) {
	f := Filters{Category: values.Get("category"), Scope: values.Get("scope"), Query: strings.TrimSpace(values.Get("q")), ProjectIDs: filterIDs(values, "projectIds", "projectId"), AuthorIDs: filterIDs(values, "authorIds", "authorId"), ObjectTypes: filterIDs(values, "objectTypes", "objectType"), Unread: values.Get("unread") == "true", IncludeArchived: values.Get("includeArchived") == "true"}
	f.AnnouncementTypes = filterIDs(values, "announcementTypes", "announcementType")
	for _, t := range f.AnnouncementTypes {
		if !slices.Contains([]string{"maintenance", "incident", "product", "release", "other"}, t) {
			return f, errors.New("公告类型无效")
		}
	}
	if len([]rune(f.Query)) > 200 {
		return f, errors.New("搜索内容过长")
	}
	switch f.Category {
	case "", "all", "collaboration", "abee", "system":
	default:
		return f, errors.New("消息分类无效")
	}
	switch f.Scope {
	case "", "inbox", "archived":
	default:
		return f, errors.New("消息范围无效")
	}
	for _, objectType := range f.ObjectTypes {
		switch objectType {
		case "", "requirement", "task", "bug", "project", "mission", "feedback":
		default:
			return f, errors.New("事项类型无效")
		}
	}
	for key, target := range map[string]*int64{"startAt": &f.StartAt, "endAt": &f.EndAt} {
		if raw := values.Get(key); raw != "" {
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || n <= 0 {
				return f, errors.New("消息时间范围无效")
			}
			*target = n
		}
	}
	if f.StartAt > 0 && f.EndAt > 0 && f.StartAt >= f.EndAt {
		return f, errors.New("结束时间必须晚于开始时间")
	}
	return f, nil
}

func (f Filters) Apply(groups []Group, matches map[string]bool) ([]Group, map[string]int) {
	counts := map[string]int{"all": 0, "collaboration": 0, "abee": 0, "system": 0}
	filtered := []Group{}
	for _, g := range groups {
		if len(f.AnnouncementTypes) > 0 && !slices.Contains(f.AnnouncementTypes, g.AnnouncementType) {
			continue
		}
		if f.Scope == "archived" && !g.Archived || f.Scope != "archived" && g.Archived && !f.IncludeArchived {
			continue
		}
		if f.Unread && !g.Unread || len(f.ProjectIDs) > 0 && !slices.Contains(f.ProjectIDs, g.ProjectID) {
			continue
		}
		if len(f.AuthorIDs) > 0 && !slices.Contains(f.AuthorIDs, g.AuthorID) || len(f.ObjectTypes) > 0 && !slices.Contains(f.ObjectTypes, g.ObjectType) {
			continue
		}
		if f.StartAt > 0 && g.At < f.StartAt || f.EndAt > 0 && g.At >= f.EndAt {
			continue
		}
		if f.Query != "" && !matches[g.ID] && !g.MatchesSearchText(f.Query) {
			continue
		}
		counts["all"]++
		counts[g.Category]++
		if f.Category == "" || f.Category == "all" || f.Category == g.Category {
			filtered = append(filtered, g)
		}
	}
	return filtered, counts
}

func filterIDs(values url.Values, plural, legacy string) []string {
	raw := values.Get(plural)
	if raw == "" {
		raw = values.Get(legacy)
	}
	ids := []string{}
	for _, value := range strings.Split(raw, ",") {
		if id := strings.TrimSpace(value); id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// MatchesSearchText is shared by filtering and the body-search fast path. Keep the
// exact fields, separators and case folding identical to existing list search.
func (g Group) MatchesSearchText(q string) bool {
	text := strings.ToLower(g.ObjectTitle + " " + g.ObjectNo + " " + g.Preview + " " + g.Author)
	return strings.Contains(text, strings.ToLower(q))
}
