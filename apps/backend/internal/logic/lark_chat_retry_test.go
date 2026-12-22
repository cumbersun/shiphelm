package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func setLarkChatMockDB(t *testing.T, l *LarkChatLogic) sqlmock.Sqlmock {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	l.svcCtx.DefaultDB, err = gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	return mock
}

func TestLarkChatCreateRetry(t *testing.T) {
	for _, tc := range []struct {
		name, bad, second string
		wantCalls         int
		wantOwner         string
		wantMembers       []string
		wantErr           bool
	}{
		{"普通成功", "", "", 1, "Joe", []string{"Joe", "good", "actor"}, false},
		{"群主受限改为发起人", "joe", "", 2, "actor", []string{"good", "actor"}, false},
		{"发起人受限仍保留PD", "actor", "", 2, "Joe", []string{"Joe", "good"}, false},
		{"PD和发起人受限选择剩余成员", "joe ACTOR", "", 2, "good", []string{"good"}, false},
		{"全部受限不建空群", "Joe good actor", "", 1, "", nil, true},
		{"二次失败剔除新名单后继续", "Joe", `{"code":232043,"msg":"bot is invisible to user ids: [good]"}`, 3, "actor", []string{"actor"}, false},
		{"重复名单不再重试", "Joe", `{"code":232043,"msg":"bot is invisible to user ids: [Joe]"}`, 2, "", nil, true},
		{"离职账号无效同样剔除", "", `{"code":232043,"msg":"Your request contains unavailable ids, ext=invalid user ids: [good]"}`, 2, "Joe", []string{"Joe", "actor"}, false},
		{"无对应名单不重试", "other", "", 1, "", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requests []struct {
				Owner string   `json:"owner_id"`
				IDs   []string `json:"user_id_list"`
			}
			l := newLarkChatInfoLogic(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/open-apis/im/v1/messages" {
					fmt.Fprint(w, `{"code":0}`)
					return
				}
				var body struct {
					Owner string   `json:"owner_id"`
					IDs   []string `json:"user_id_list"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					return
				}
				requests = append(requests, body)
				if len(requests) == 1 && tc.bad != "" {
					w.WriteHeader(400)
					_ = json.NewEncoder(w).Encode(map[string]any{"code": 232043, "msg": "bot is invisible to user ids: [" + tc.bad + "]"})
					return
				}
				if tc.second != "" && len(requests) == 1+btoi(tc.bad != "") {
					w.WriteHeader(400)
					fmt.Fprint(w, tc.second)
					return
				}
				fmt.Fprint(w, `{"code":0,"data":{"chat_id":"oc_new"}}`)
			})
			mock := setLarkChatMockDB(t, l)
			l.ctx = context.WithValue(context.Background(), ctxkey.UserIDKey, "33333333-3333-4333-8333-333333333333")
			mock.ExpectQuery("SELECT chat_id.*FROM lark_chat_bindings").WithArgs("requirement", "req-id").WillReturnRows(sqlmock.NewRows([]string{"chat_id"}))
			mock.ExpectQuery("SELECT r.title.*FROM requirements").WithArgs("req-id").WillReturnRows(sqlmock.NewRows([]string{"title", "code"}).AddRow("需求", "REQ-5912"))
			mock.ExpectQuery("SELECT id AS user_id.*FROM users").WithArgs("33333333-3333-4333-8333-333333333333").WillReturnRows(sqlmock.NewRows([]string{"user_id", "username", "user_key"}).AddRow("33333333-3333-4333-8333-333333333333", "发起人", "actor"))
			mock.ExpectQuery("SELECT rp.user_id.*FROM requirement_participants").WithArgs("req-id").WillReturnRows(sqlmock.NewRows([]string{"user_id", "username", "user_key", "role_key"}).AddRow("11111111-1111-4111-8111-111111111111", "CY-CS-CH", "Joe", "PD").AddRow("22222222-2222-4222-8222-222222222222", "成员", "good", "DEV"))
			if !tc.wantErr {
				ownerID := map[string]string{"Joe": "11111111-1111-4111-8111-111111111111", "actor": "33333333-3333-4333-8333-333333333333", "good": "22222222-2222-4222-8222-222222222222"}[tc.wantOwner]
				mock.ExpectExec("INSERT INTO lark_chat_bindings").WithArgs("requirement", "req-id", "oc_new", "需求 - 需求群【REQ-5912】", ownerID, false, "auto", "33333333-3333-4333-8333-333333333333").WillReturnResult(sqlmock.NewResult(0, 1))
				// 使用完整业务成员指纹，不能因权限跳过而触发下一轮补人。
				mock.ExpectExec("UPDATE lark_chat_bindings SET member_sync_digest").WithArgs(larkChatMemberDigest([]string{"11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"}), "requirement", "req-id").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectExec("UPDATE lark_chat_bindings SET abee_joined").WithArgs(false, false, "requirement", "req-id").WillReturnResult(sqlmock.NewResult(0, 1))
			}
			got, err := l.Create(types.CreateLarkChatReq{ObjectType: "requirement", ObjectID: "req-id"})
			if (err != nil) != tc.wantErr {
				t.Fatalf("resp=%+v err=%v", got, err)
			}
			if len(requests) != tc.wantCalls {
				t.Fatalf("calls=%d want=%d", len(requests), tc.wantCalls)
			}
			if !tc.wantErr {
				last := requests[len(requests)-1]
				if last.Owner != tc.wantOwner || !reflect.DeepEqual(last.IDs, tc.wantMembers) {
					t.Errorf("last request=%+v", last)
				}
				if got.ChatID != "oc_new" || got.MemberCount != len(tc.wantMembers) || len(got.Skipped) != 0 {
					t.Errorf("success response=%+v", got)
				}
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestLarkChatReconcileVisibilityRetry(t *testing.T) {
	for _, tc := range []struct {
		name, body            string
		wantCalls             int
		updateDigest, wantErr bool
	}{
		{"无名单逐人同步写完整指纹", `{"code":232024,"msg":"Users do not have the visibility of the app"}`, 3, true, false},
		{"权限跳过后写完整指纹", `{"code":232043,"msg":"bot is invisible to user ids: [joe]"}`, 2, true, false},
		{"全部受限也完成本轮", `{"code":232043,"msg":"bot is invisible to user ids: [Joe good]"}`, 1, true, false},
		{"网络类错误保留旧指纹", `{"code":232019,"msg":"rate limited"}`, 1, false, true},
		{"无效账号继续下轮重试", `{"code":0,"data":{"invalid_id_list":["Joe"]}}`, 1, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			l := newLarkChatInfoLogic(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				if calls == 1 {
					fmt.Fprint(w, tc.body)
				} else {
					fmt.Fprint(w, `{"code":0,"data":{}}`)
				}
			})
			mock := setLarkChatMockDB(t, l)
			mock.ExpectQuery("SELECT DISTINCT ON .*FROM lark_chat_bindings").WithArgs("oc_shared").WillReturnRows(sqlmock.NewRows([]string{"user_id", "username", "user_key"}).AddRow("11111111-1111-4111-8111-111111111111", "CY-CS-CH", "Joe").AddRow("22222222-2222-4222-8222-222222222222", "成员", "good"))
			digest := larkChatMemberDigest([]string{"11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"})
			if tc.updateDigest {
				mock.ExpectExec("UPDATE lark_chat_bindings SET member_sync_digest").WithArgs(digest, "oc_shared").WillReturnResult(sqlmock.NewResult(0, 2))
			} else {
				mock.ExpectExec("UPDATE lark_chat_bindings SET member_synced_at").WithArgs("oc_shared").WillReturnResult(sqlmock.NewResult(0, 2))
			}
			err := syncOneLarkChat(l.ctx, l.svcCtx, larkChatSyncTarget{ChatID: "oc_shared", Digest: "old"})
			if (err != nil) != tc.wantErr || calls != tc.wantCalls {
				t.Errorf("calls=%d err=%v", calls, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
			if tc.updateDigest {
				mock.ExpectQuery("SELECT DISTINCT ON .*FROM lark_chat_bindings").WithArgs("oc_shared").WillReturnRows(sqlmock.NewRows([]string{"user_id", "username", "user_key"}).AddRow("11111111-1111-4111-8111-111111111111", "CY-CS-CH", "Joe").AddRow("22222222-2222-4222-8222-222222222222", "成员", "good"))
				mock.ExpectExec("UPDATE lark_chat_bindings SET member_synced_at").WithArgs("oc_shared").WillReturnResult(sqlmock.NewResult(0, 2))
				if err := syncOneLarkChat(l.ctx, l.svcCtx, larkChatSyncTarget{ChatID: "oc_shared", Digest: digest}); err != nil {
					t.Fatal(err)
				}
				if calls != tc.wantCalls {
					t.Error("成员未变化时不应重复请求飞书")
				}
				if err := mock.ExpectationsWereMet(); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestLarkChatManualSyncVisibilityRetry(t *testing.T) {
	for _, targeted := range []bool{false, true} {
		t.Run(fmt.Sprintf("按人补齐=%v", targeted), func(t *testing.T) {
			calls := 0
			l := newLarkChatInfoLogic(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				if calls == 1 {
					w.WriteHeader(400)
					fmt.Fprint(w, `{"code":232043,"msg":"bot is invisible to user ids: [joe]"}`)
				} else {
					var body struct {
						IDs []string `json:"id_list"`
					}
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Error(err)
						return
					}
					if !reflect.DeepEqual(body.IDs, []string{"good"}) {
						t.Errorf("重试名单=%v", body.IDs)
					}
					fmt.Fprint(w, `{"code":0,"data":{}}`)
				}
			})
			mock := setLarkChatMockDB(t, l)
			mock.ExpectQuery("SELECT rp.user_id.*FROM requirement_participants").WithArgs("req-id").WillReturnRows(sqlmock.NewRows([]string{"user_id", "username", "user_key"}).AddRow("joe-id", "CY-CS-CH", "Joe").AddRow("good-id", "成员", "good"))
			var userIDs []string
			if targeted {
				userIDs = []string{"joe-id", "good-id"}
			} else {
				mock.ExpectExec("UPDATE lark_chat_bindings SET member_sync_digest").WithArgs(larkChatMemberDigest([]string{"joe-id", "good-id"}), "requirement", "req-id").WillReturnResult(sqlmock.NewResult(0, 1))
			}
			count, skipped, err := l.syncMembers("requirement", "req-id", "oc_1", userIDs)
			if err != nil || count != 1 || len(skipped) != 0 || calls != 2 {
				t.Errorf("count=%d skipped=%v calls=%d err=%v", count, skipped, calls, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Abee 的 AppID 不属于当前租户时先去掉机器人建群，再剔除离职等无效成员；Abee 记为未入群，可走 /repair 补。
func TestLarkChatCreateSkipsUnavailableBotThenInvalidMember(t *testing.T) {
	type createBody struct {
		Owner string   `json:"owner_id"`
		IDs   []string `json:"user_id_list"`
		Bots  []string `json:"bot_id_list"`
	}
	var requests []createBody
	l := newLarkChatInfoLogic(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/open-apis/im/v1/messages" {
			fmt.Fprint(w, `{"code":0}`)
			return
		}
		var body createBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		requests = append(requests, body)
		switch len(requests) {
		case 1:
			w.WriteHeader(400)
			fmt.Fprint(w, `{"code":232043,"msg":"Your request contains unavailable ids, ext=unavailable ids: [cli_abee]"}`)
		case 2:
			w.WriteHeader(400)
			fmt.Fprint(w, `{"code":232043,"msg":"Your request contains unavailable ids, ext=invalid user ids: [good]"}`)
		default:
			fmt.Fprint(w, `{"code":0,"data":{"chat_id":"oc_new"}}`)
		}
	})
	l.svcCtx.Config.LarkChat.AbeeAppID = "cli_abee"
	mock := setLarkChatMockDB(t, l)
	l.ctx = context.WithValue(context.Background(), ctxkey.UserIDKey, "33333333-3333-4333-8333-333333333333")
	mock.ExpectQuery("SELECT chat_id.*FROM lark_chat_bindings").WithArgs("requirement", "req-id").WillReturnRows(sqlmock.NewRows([]string{"chat_id"}))
	mock.ExpectQuery("SELECT r.title.*FROM requirements").WithArgs("req-id").WillReturnRows(sqlmock.NewRows([]string{"title", "code"}).AddRow("需求", "REQ-5912"))
	mock.ExpectQuery("SELECT id AS user_id.*FROM users").WithArgs("33333333-3333-4333-8333-333333333333").WillReturnRows(sqlmock.NewRows([]string{"user_id", "username", "user_key"}).AddRow("33333333-3333-4333-8333-333333333333", "发起人", "actor"))
	mock.ExpectQuery("SELECT rp.user_id.*FROM requirement_participants").WithArgs("req-id").WillReturnRows(sqlmock.NewRows([]string{"user_id", "username", "user_key", "role_key"}).AddRow("11111111-1111-4111-8111-111111111111", "CY-CS-CH", "Joe", "PD").AddRow("22222222-2222-4222-8222-222222222222", "离职成员", "good", "DEV"))
	mock.ExpectExec("INSERT INTO lark_chat_bindings").WithArgs("requirement", "req-id", "oc_new", "需求 - 需求群【REQ-5912】", "11111111-1111-4111-8111-111111111111", false, "auto", "33333333-3333-4333-8333-333333333333").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE lark_chat_bindings SET member_sync_digest").WithArgs(larkChatMemberDigest([]string{"11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"}), "requirement", "req-id").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE lark_chat_bindings SET abee_joined").WithArgs(false, false, "requirement", "req-id").WillReturnResult(sqlmock.NewResult(0, 1))

	got, err := l.Create(types.CreateLarkChatReq{ObjectType: "requirement", ObjectID: "req-id"})
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}
	if len(requests) != 3 {
		t.Fatalf("calls=%d want=3", len(requests))
	}
	if !reflect.DeepEqual(requests[0].Bots, []string{"cli_abee"}) || len(requests[1].Bots) != 0 || len(requests[2].Bots) != 0 {
		t.Fatalf("bots per call=%v/%v/%v", requests[0].Bots, requests[1].Bots, requests[2].Bots)
	}
	if last := requests[2]; last.Owner != "Joe" || !reflect.DeepEqual(last.IDs, []string{"Joe", "actor"}) {
		t.Fatalf("last request=%+v", last)
	}
	if got.AbeeJoined || len(got.BotIDs) != 0 || got.MemberCount != 2 {
		t.Fatalf("resp=%+v", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
