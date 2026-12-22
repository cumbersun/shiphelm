package queryengine

import (
	"context"
	"testing"
)

type stubDictResolver struct {
	typ    DictResolverType
	labels map[string]string
}

func (s stubDictResolver) Type() DictResolverType { return s.typ }

func (s stubDictResolver) Resolve(_ context.Context, values []string, _ ResolveArgs) (map[string]string, error) {
	out := make(map[string]string, len(values))
	for _, v := range values {
		if label, ok := s.labels[v]; ok {
			out[v] = label
		}
	}
	return out, nil
}

func TestBuildColumnDicts_LeadBusiness(t *testing.T) {
	fields := []*Field{
		{
			Key: "lead_business",
			Capability: FieldCapability{
				Columnable: true,
			},
			ColumnDisplay: &ColumnDisplay{
				JsonPath: "$.businessId",
				Resolver: &DictResolverRef{Type: DictResolverTypeBusinessLine},
				DictKey:  "lead_business",
			},
		},
		{
			Key: "title",
			Capability: FieldCapability{
				Columnable: true,
			},
			ColumnDisplay: &ColumnDisplay{
				JsonPath: "$.title",
			},
		},
	}
	items := []map[string]interface{}{
		{"id": "r1", "businessId": "b1", "title": "需求A"},
		{"id": "r2", "businessId": "b2", "title": "需求B"},
		{"id": "r3", "businessId": "b1", "title": "需求C"},
	}
	resolvers := map[DictResolverType]DictResolver{
		DictResolverTypeBusinessLine: stubDictResolver{
			typ: DictResolverTypeBusinessLine,
			labels: map[string]string{
				"b1": "支付",
				"b2": "理财",
			},
		},
	}

	dicts, err := BuildColumnDicts(context.Background(), "requirement", items, fields, resolvers, nil)
	if err != nil {
		t.Fatalf("BuildColumnDicts: %v", err)
	}
	got := dicts["lead_business"]
	if got == nil {
		t.Fatalf("expected lead_business dict")
	}
	if got["b1"] != "支付" || got["b2"] != "理财" {
		t.Fatalf("unexpected dict: %#v", got)
	}
	if _, ok := dicts["title"]; ok {
		t.Fatalf("title should not appear in dicts without resolver")
	}
}

func TestJSONPathStrings(t *testing.T) {
	item := map[string]interface{}{
		"businessId": "b1",
		"nested": map[string]interface{}{
			"id": "x",
		},
		"members": []interface{}{
			map[string]interface{}{
				"roleKey": "PD",
				"users": []interface{}{
					map[string]interface{}{"userId": "u1", "username": "张三"},
					map[string]interface{}{"userId": "u2", "username": "李四"},
				},
			},
			map[string]interface{}{
				"roleKey": "PM",
				"users": []interface{}{
					map[string]interface{}{"userId": "u3", "username": "王五"},
				},
			},
		},
	}
	if got := jsonPathStrings(item, "$.businessId"); len(got) != 1 || got[0] != "b1" {
		t.Fatalf("businessId path: %#v", got)
	}
	if got := jsonPathStrings(item, "$.nested.id"); len(got) != 1 || got[0] != "x" {
		t.Fatalf("nested path: %#v", got)
	}
	got := jsonPathStrings(item, "$.members[roleKey=PD].users[*].userId")
	if len(got) != 2 || got[0] != "u1" || got[1] != "u2" {
		t.Fatalf("pd userIds: %#v", got)
	}
	got = jsonPathStrings(item, "$.members[roleKey=PMO|PM].users[*].userId")
	if len(got) != 1 || got[0] != "u3" {
		t.Fatalf("pmo/pm userIds: %#v", got)
	}
}

func TestBuildColumnDicts_MissionFilteredFields(t *testing.T) {
	fields := []*Field{
		{Key: "lead_business", Capability: FieldCapability{Columnable: true}, ColumnDisplay: &ColumnDisplay{JsonPath: "$.businesses[businessType=LEAD].businessId", Resolver: &DictResolverRef{Type: DictResolverTypeBusinessLine}, DictKey: "lead_business"}},
		{Key: "assignee_user", Capability: FieldCapability{Columnable: true}, ColumnDisplay: &ColumnDisplay{JsonPath: "$.members[memberType=OWNER].userId", Resolver: &DictResolverRef{Type: DictResolverTypeUser}, DictKey: "assignee_user"}},
	}
	items := []map[string]interface{}{{
		"businesses": []any{map[string]interface{}{"businessType": "COLLABORATION", "businessId": "other"}, map[string]interface{}{"businessType": "LEAD", "businessId": "lead"}},
		"members":    []any{map[string]interface{}{"memberType": "WATCHER", "userId": "watcher"}, map[string]interface{}{"memberType": "OWNER", "userId": "owner"}},
	}, {"businesses": []any{}, "members": nil}}
	resolvers := map[DictResolverType]DictResolver{
		DictResolverTypeBusinessLine: stubDictResolver{typ: DictResolverTypeBusinessLine, labels: map[string]string{"lead": "主导业务线", "other": "协作业务线"}},
		DictResolverTypeUser:         stubDictResolver{typ: DictResolverTypeUser, labels: map[string]string{"owner": "经办人", "watcher": "关注人"}},
	}
	dicts, err := BuildColumnDicts(context.Background(), "mission", items, fields, resolvers, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(dicts["lead_business"]) != 1 || dicts["lead_business"]["lead"] != "主导业务线" {
		t.Fatalf("lead business dictionary: %#v", dicts["lead_business"])
	}
	if len(dicts["assignee_user"]) != 1 || dicts["assignee_user"]["owner"] != "经办人" {
		t.Fatalf("owner dictionary: %#v", dicts["assignee_user"])
	}
}
