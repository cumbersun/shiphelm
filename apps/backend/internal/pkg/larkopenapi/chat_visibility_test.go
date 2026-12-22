package larkopenapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"testing"
)

func TestExcludeInvisibleUsersFromCreateError(t *testing.T) {
	for _, tc := range []struct {
		name         string
		status, code int
		msg          string
		want         []string
	}{
		{"截图错误", 400, 232043, "Your request contains unavailable ids, ext=bot is invisible to user ids: [Joe]", []string{"Joe"}},
		{"业务错误", 200, 232043, "bot is invisible to user ids: [Joe, Bob]", []string{"Joe", "Bob"}},
		{"加人错误码", 400, 232024, "bot is invisible to user ids: [Joe Bob]", []string{"Joe", "Bob"}},
		{"未知错误码", 400, 999, "bot is invisible to user ids: [Joe]", nil},
		{"服务异常不重试", 500, 232043, "bot is invisible to user ids: [Joe]", nil},
		{"缺少名单", 400, 232043, "Users do not have the visibility of the app", nil},
		{"其他无效ID", 400, 232043, "invalid user ids: [Joe]", nil},
		{"名单为空", 400, 232043, "bot is invisible to user ids: []", nil},
		{"名单不属于本次邀请", 400, 232043, "bot is invisible to user ids: [other]", nil},
		{"去重和带引号", 400, 232043, `bot is invisible to user ids: ["Joe", 'Joe']`, []string{"Joe"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": tc.code, "msg": tc.msg})
			})
			_, err := c.CreateChat(context.Background(), CreateChatRequest{Name: "群", UserIDList: []string{"Joe", "Bob", "good"}})
			kept, excluded := ExcludeInvisibleUsers(err, []string{"Joe", "Bob", "good"})
			if !reflect.DeepEqual(excluded, tc.want) {
				t.Fatalf("excluded=%v want=%v err=%v", excluded, tc.want, err)
			}
			if len(kept)+len(excluded) != 3 {
				t.Fatalf("kept=%v excluded=%v", kept, excluded)
			}
		})
	}
}

func TestAddChatMembersVisibilityRetryBatches(t *testing.T) {
	ids := make([]string, 52)
	for i := range ids {
		ids[i] = fmt.Sprintf("u%d", i)
		if i == 1 {
			ids[i] = "Javen"
		}
	}
	var calls [][]string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			IDs []string `json:"id_list"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		calls = append(calls, body.IDs)
		if len(calls) == 1 {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"code":232043,"msg":"bot is invisible to user ids: [javen]"}`)
			return
		}
		fmt.Fprint(w, `{"code":0,"data":{}}`)
	})
	got, err := c.AddChatMembersWithVisibilityRetry(context.Background(), "oc_1", "user_id", ids)
	if err != nil {
		t.Fatal(err)
	}
	wantRetry := append(append([]string{}, ids[:1]...), ids[2:50]...)
	if !reflect.DeepEqual(calls, [][]string{ids[:50], wantRetry, ids[50:]}) {
		t.Fatalf("calls=%v", calls)
	}
	if !reflect.DeepEqual(got.ExcludedIDs, []string{"Javen"}) || len(got.RejectedIDs) != 0 {
		t.Fatalf("result=%+v", got)
	}
}

func TestAddChatMembersVisibilityRetryStops(t *testing.T) {
	for _, tc := range []struct {
		name, body   string
		wantCalls    int
		wantErr      bool
		wantExcluded int
	}{
		{"重试仍失败", `{"code":232043,"msg":"bot is invisible to user ids: [Joe Bob]"}`, 1, false, 2},
		{"重试最多一次", `{"code":232043,"msg":"bot is invisible to user ids: [Joe]"}`, 2, true, 1},
		{"普通失败不重试", `{"code":232019,"msg":"rate limited"}`, 1, true, 0},
		{"未知232024不拆分", `{"code":232024,"msg":"unknown error"}`, 1, true, 0},
		{"无名单逐人确认后跳过", `{"code":232024,"msg":"Users do not have the visibility of the app"}`, 3, false, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(400); fmt.Fprint(w, tc.body) })
			got, err := c.AddChatMembersWithVisibilityRetry(context.Background(), "oc_1", "user_id", []string{"Joe", "Bob"})
			if calls != tc.wantCalls || (err != nil) != tc.wantErr || len(got.ExcludedIDs) != tc.wantExcluded {
				t.Fatalf("calls=%d result=%+v err=%v", calls, got, err)
			}
		})
	}
}

func TestExcludeInvisibleUsersCaseMatching(t *testing.T) {
	for _, tc := range []struct {
		name, bad string
		ids, want []string
	}{
		{"实际错误同时剔除两人", "javen Joe", []string{"Javen", "Joe", "wick-fe"}, []string{"Javen", "Joe"}},
		{"整个ID忽略大小写", "JAVEN", []string{"Javen", "wick-fe"}, []string{"Javen"}},
		{"精确匹配优先", "Javen", []string{"Javen", "javen", "wick-fe"}, []string{"Javen"}},
		{"大小写重名不猜测", "JAVEN", []string{"Javen", "javen", "wick-fe"}, nil},
		{"重复请求ID不算歧义", "javen", []string{"Javen", "Javen", "wick-fe"}, []string{"Javen"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := &chatAPIError{Code: 232043, Msg: "bot is invisible to user ids: [" + tc.bad + "]"}
			kept, excluded := ExcludeInvisibleUsers(err, tc.ids)
			if !reflect.DeepEqual(excluded, tc.want) {
				t.Fatalf("kept=%v excluded=%v want=%v", kept, excluded, tc.want)
			}
			for _, id := range kept {
				for _, removed := range excluded {
					if id == removed {
						t.Fatalf("removed ID still kept: %s", id)
					}
				}
			}
		})
	}
}

func TestAddChatMembersIndividualFallback(t *testing.T) {
	for _, tc := range []struct {
		name, memberType, failure string
		wantErr                   bool
		wantCalls                 int
	}{
		{"逐人权限失败继续邀请", "user_id", "permission", false, 5},
		{"限流停止不误跳过", "user_id", "rate", true, 3},
		{"机器人不拆分", "app_id", "permission", true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls [][]string
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					IDs []string `json:"id_list"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				calls = append(calls, body.IDs)
				if len(body.IDs) > 1 || body.IDs[0] == "Joe" {
					w.WriteHeader(400)
					if tc.failure == "rate" && len(body.IDs) == 1 {
						fmt.Fprint(w, `{"code":232019,"msg":"rate limited"}`)
					} else {
						fmt.Fprint(w, `{"code":232024,"msg":"Users do not have the visibility of the app, or the operator does not have collaboration permissions with the target users."}`)
					}
					return
				}
				if body.IDs[0] == "missing" {
					fmt.Fprint(w, `{"code":0,"data":{"not_existed_id_list":["missing"]}}`)
					return
				}
				fmt.Fprint(w, `{"code":0,"data":{}}`)
			})
			ids := []string{"vivienne-pm", "Joe", "dorothy", "missing"}
			got, err := c.AddChatMembersWithVisibilityRetry(context.Background(), "oc_1", tc.memberType, ids)
			if (err != nil) != tc.wantErr || len(calls) != tc.wantCalls {
				t.Fatalf("calls=%v result=%+v err=%v", calls, got, err)
			}
			if !tc.wantErr {
				if !reflect.DeepEqual(calls, [][]string{ids, {"vivienne-pm"}, {"Joe"}, {"dorothy"}, {"missing"}}) || !reflect.DeepEqual(got.ExcludedIDs, []string{"Joe"}) || !reflect.DeepEqual(got.RejectedIDs, []string{"missing"}) {
					t.Fatalf("calls=%v result=%+v", calls, got)
				}
			}
		})
	}
}

// 建群接口会用不同格式点名被拒对象：不可见成员、无效成员（如离职账号）、不可用机器人。
func TestExcludeCreateChatRejectedIDs(t *testing.T) {
	apiErr := func(msg string) error {
		return fmt.Errorf("lark create chat: %w", &chatAPIError{Code: 232043, Msg: msg, statusCode: 400})
	}
	users := []string{"Joe", "ratna-pm", "wick-fe"}
	for _, tc := range []struct {
		name, msg string
		users     []string
		bots      []string
	}{
		{"离职成员无效", "Your request contains unavailable ids, ext=invalid user ids: [ratna-pm]", []string{"ratna-pm"}, nil},
		{"成员不可见", "bot is invisible to user ids: [joe]", []string{"Joe"}, nil},
		{"机器人不可用", "Your request contains unavailable ids, ext=unavailable ids: [cli_abee]", nil, []string{"cli_abee"}},
		{"名单外的 ID 不猜测", "Your request contains unavailable ids, ext=invalid user ids: [someone]", nil, nil},
		{"没有名单不处理", "Your request contains unavailable ids", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, gotUsers := ExcludeCreateChatUsers(apiErr(tc.msg), users)
			_, gotBots := ExcludeCreateChatBots(apiErr(tc.msg), []string{"cli_abee"})
			if !reflect.DeepEqual(gotUsers, tc.users) || !reflect.DeepEqual(gotBots, tc.bots) {
				t.Fatalf("users=%v bots=%v", gotUsers, gotBots)
			}
		})
	}
	if _, bots := ExcludeCreateChatBots(&chatAPIError{Code: 99991401, Msg: "unavailable ids: [cli_abee]"}, []string{"cli_abee"}); bots != nil {
		t.Fatalf("other codes must not be guessed: %v", bots)
	}
}
